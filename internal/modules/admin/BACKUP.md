# Encrypted backup format and restore procedure (TC-26-007)

## What is backed up

`pg_dump --format=custom` of the whole TrackCore database, taken with the owner
DSN (`database.migrateDsn`, falling back to `database.dsn`). Media files
(`media.path` / S3) and the configuration file are **not** inside the dump —
back them up separately (see `docs/runbooks/backup-restore.md`).

Files: `<backup.path>/trackcore-YYYYMMDDTHHMMSSZ[-N].tcbk` (mode 0600, directory
0700) plus `<name>.sha256` in `sha256sum` format (checksum of the encrypted file,
for verifying off-host copies). A backup is written to `.tmp-backup-*` and renamed
only after pg_dump succeeded and the file was fsynced; failed backups leave nothing.

## Container format (`.tcbk`, version 1)

```
offset size  field
0      4     magic "TCBK"
4      1     format version = 1
5      1     KDF id = 1 (Argon2id)
6      4     Argon2 time (iterations), uint32 big-endian      default 3
10     4     Argon2 memory in KiB, uint32 big-endian         default 65536 (64 MiB)
14     1     Argon2 threads                                  default 4
15     16    random salt
31     4     plaintext chunk size, uint32 big-endian         1 MiB
35     7     random nonce prefix
42     ...   chunks
```

* Key: `Argon2id(passphrase, salt, time, memory, threads) → 32 bytes`, AES-256-GCM.
* Every chunk is `GCM.Seal(plaintext[≤chunk], nonce, aad=header[0:42])`; all
  chunks except the last carry exactly `chunk` plaintext bytes (+16-byte tag).
* Nonce (12 bytes) = `prefix(7) ‖ counter(uint32 BE, from 0) ‖ final(1 byte: 1 on the last chunk, else 0)`
  — the STREAM construction. Consequences: header tampering, wrong passphrase,
  any bit flip, chunk reordering, truncation (also exactly at a chunk boundary)
  and appended data all fail authentication.
* Readers reject headers with out-of-range parameters (time 1–16, memory
  8 KiB–1 GiB, threads 1–64, chunk 1 KiB–16 MiB) before deriving a key, so a
  crafted file cannot exhaust memory.

Offline decryption is possible with any implementation of the above; the Go
reference is `admin.NewDecryptReader` / `admin.VerifyBackup` in `crypto.go`.

The passphrase comes from `backup.passphrase` (`value`, `env` or `file`). Losing it
makes every backup unrecoverable; rotate by setting a new passphrase (old backups
keep needing the old one).

## Restore procedure

Restore is destructive and requires downtime:

1. Announce maintenance; optionally stop device traffic at the firewall/proxy.
2. Take a fresh backup of the current state (`POST /api/v1/admin/backups`) so the
   restore itself can be undone.
3. `POST /api/v1/admin/backups/{name}/restore` with `{"confirm":"RESTORE <name>"}`
   (server administrator). Only one backup/restore runs at a time (409 otherwise).
4. The server decrypts the file into a 0600 temp file next to the backups and
   authenticates **every** chunk before anything touches the database
   (failure → 422, database untouched, temp file removed).
5. `pg_restore --no-owner --no-comments --file=-` renders the archive as SQL,
   which `psql --set=ON_ERROR_STOP=1` executes in **one transaction** after a
   prelude that drops every non-extension table, view, sequence, routine and type
   of schema `public` (PostGIS / pgcrypto stay installed). `COMMIT` is only sent
   when pg_restore exited successfully; any error rolls back and leaves the
   database unchanged. (`pg_restore --clean` is deliberately not used: it fails on
   partitioned tables and on extension objects owned by another role.)
6. After success the settings cache is dropped and the connection pool is reset;
   the response says `restartRequired: true` — **restart TrackCore** so every
   module reloads state from the restored database and migrations run (a backup
   from an older schema version is migrated forward on start).
7. Audit: `backup.restore.start` (written before the restore, therefore replaced
   by the restored data) and `backup.restore` (written after, persists) are
   server-level entries; the restore is also logged at WARN level.

Downtime ≈ decrypt time + restore time (roughly proportional to database size;
minutes for a few GB). GPS devices reconnect and resend buffered positions
after the restart.

## Scheduled backups and retention

`backup.schedule` (> 0, e.g. `24h`) registers the `admin.backup` job (advisory
locked, one instance at a time). After every scheduled backup the newest
`backup.keep` files are kept (`0` = keep all) and temp files older than 24 h are
removed. Copy backups off-host (they are already encrypted).
