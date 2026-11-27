# Bab 21 — Operasional

Di bab ini Anda akan belajar merawat server TrackCore yang sudah berjalan: menjadwalkan cadangan dan berlatih memulihkannya, memperbarui (upgrade) dan mengembalikan (rollback) versi, memantau kesehatan server lewat `/healthz`, `/readyz`, metrik Prometheus dan log, mengatur retensi data, menjalankan TrackCore tanpa internet, serta memahami batas kapasitas berdasarkan hasil uji beban. Bab ini ditujukan untuk administrator sistem; tampilan menu **Admin** yang disebut di sini dijelaskan rinci di [Bab 19](19-administrasi-server.md).

> **Hak akses:** Pekerjaan di bab ini memerlukan akses *shell* ke server (Docker) dan/atau akun **Administrator server** untuk menu **Admin**.

## Cadangan terjadwal

### Apa yang perlu dicadangkan

| Data | Lokasi | Cara mencadangkan |
|---|---|---|
| Basis data (semua tenant, posisi, peristiwa, pengaturan, log audit) | volume `db-data` | Cadangan terenkripsi TrackCore (di bawah) |
| Berkas media | volume `trackcore-media` (`media.path`) atau *bucket* S3 | Salinan volume/berkas atau replikasi *bucket* |
| Berkas laporan yang dihasilkan | `trackcore-data/reports` | Tidak perlu (dapat dibuat ulang; terhapus otomatis setelah `reports.fileRetention`) |
| Konfigurasi | `config.yaml`, `.env` | Simpan di penyimpanan rahasia; `.env` berisi frasa sandi cadangan |

### Cara kerja cadangan basis data

TrackCore menjalankan `pg_dump` sebagai peran pemilik skema, lalu mengenkripsi hasilnya dengan AES-256-GCM. Kuncinya diturunkan dari frasa sandi cadangan (`backup.passphrase`) dengan Argon2id dan *salt* acak. Format berkas mendeteksi perubahan isi, berkas terpotong, urutan yang diacak, maupun frasa sandi yang salah.

- Nama berkas: `trackcore-YYYYMMDDTHHMMSSZ.tcbk` (waktu UTC), hak akses 0600, disertai berkas `.sha256` berisi *checksum* berkas terenkripsi.
- Lokasi di container: `/var/lib/trackcore/backups` (volume `trackcore-backups`).
- Berkas ditulis dulu ke berkas sementara dan baru diganti namanya setelah `pg_dump` selesai; cadangan yang gagal tidak meninggalkan berkas setengah jadi.
- Cadangan **ditolak** selama frasa sandi kosong.
- Hanya satu cadangan atau pemulihan yang dapat berjalan pada satu waktu.

### Langkah-langkah: mengaktifkan cadangan terjadwal

1. Di `config.yaml`, isi:

   ```yaml
   backup:
     path: /var/lib/trackcore/backups
     passphrase:
       env: TRACKCORE_BACKUP_PASSPHRASE
     schedule: 24h     # 0s = tidak terjadwal
     keep: 7           # simpan 7 cadangan terbaru; 0 = simpan semua
   ```

   Konfigurasi hasil wizard penyiapan sudah berisi nilai ini.
2. Jalankan ulang TrackCore: `docker compose restart trackcore`.
3. Buka **Admin → Tugas & outbox**. Tugas `admin.backup` kini tampil di tab **Tugas terjadwal** dengan jadwal setiap 24 jam (lihat [Bab 19](19-administrasi-server.md#tugas--outbox)).

Setelah setiap cadangan terjadwal, hanya `backup.keep` berkas terbaru yang disimpan, dan berkas sementara yang berumur lebih dari 24 jam dibersihkan.

> **Catatan:** Tugas `admin.backup` hanya terdaftar bila `backup.schedule` lebih dari 0 **dan** frasa sandi diatur. Cadangan manual tetap dapat dibuat kapan saja dari **Admin → Cadangan → Buat cadangan**.

### Langkah-langkah: menyalin cadangan ke luar server

Cadangan yang hanya ada di server yang sama tidak melindungi dari kerusakan disk atau server hilang. Salin secara rutin (misalnya setiap hari dengan *cron*):

1. Salin folder cadangan dari container:

   ```sh
   docker compose cp trackcore:/var/lib/trackcore/backups ./offsite/
   ```

2. Verifikasi salinan:

   ```sh
   sha256sum -c ./offsite/backups/*.sha256
   ```

3. Kirim ke lokasi lain (penyimpanan objek, kantor cabang). Berkas sudah terenkripsi, sehingga aman disimpan di pihak ketiga.
4. Simpan **frasa sandi** di tempat terpisah dari berkas cadangan.

Alternatifnya, unduh satu per satu dari **Admin → Cadangan → Unduh** (berkas tetap terenkripsi).

> **Perhatian:** Frasa sandi yang hilang membuat **semua** cadangan tidak dapat dipulihkan. Bila Anda mengganti frasa sandi, cadangan lama tetap memerlukan frasa sandi lama — simpan keduanya.

### Langkah-langkah: mencadangkan media

Untuk penyimpanan lokal, cadangkan volume media saat server berjalan (berkas media ditulis secara atomik, sehingga salinan tidak pernah berisi berkas setengah jadi):

```sh
docker run --rm -v trackcore_trackcore-media:/m:ro -v "$PWD":/out debian:trixie-slim \
  tar -C /m -czf /out/media-$(date -u +%Y%m%dT%H%M%SZ).tar.gz .
```

Pulihkan media bersama cadangan basis data yang waktunya paling dekat. Media yang datanya ada di basis data tetapi berkasnya hilang akan menjawab 404 saat dibuka.

### Target pemulihan (RPO/RTO)

- **RPO** (data maksimum yang bisa hilang) = interval `backup.schedule`, misalnya 24 jam. Untuk RPO yang lebih kecil, gunakan cadangan fisik PostgreSQL/pengarsipan WAL (misalnya pgBackRest atau WAL-G) pada container `db`; ini didukung tetapi di luar kendali bawaan TrackCore.
- **RTO** (lama pemulihan) ≈ waktu instalasi + waktu pemulihan. Latih secara rutin agar angkanya diketahui.

## Pemulihan dan latihan pemulihan

### Langkah-langkah: memulihkan cadangan di server yang sama

Pemulihan **mengganti seluruh basis data** dan memerlukan waktu henti.

1. Umumkan jadwal pemeliharaan. Bila perlu, blokir port alat di firewall; alat GPS umumnya menyimpan data dan mengirim ulang setelah server kembali.
2. Buat cadangan baru dari kondisi saat ini, agar pemulihan dapat dibatalkan bila perlu.
3. Buka **Admin → Cadangan**, pilih **Pulihkan** pada cadangan yang diinginkan, lalu ketik frasa konfirmasi `RESTORE <nama berkas>` (detail di [Bab 19](19-administrasi-server.md#cadangan)).
4. Server mendekripsi dan memverifikasi **seluruh** berkas sebelum menyentuh basis data. Pemulihan dijalankan dalam satu transaksi: berhasil seluruhnya atau tidak berubah sama sekali.
5. Setelah selesai, jalankan ulang TrackCore:

   ```sh
   docker compose restart trackcore
   ```

   Saat start, migrasi membawa cadangan dari versi lama ke skema terbaru.
6. Verifikasi: masuk, bandingkan jumlah perangkat dan pesan di **Admin → Statistik & kesehatan**, periksa `/readyz`, dan pastikan **Log audit** berisi entri `backup.restore`.

Waktu henti ≈ waktu dekripsi + pemulihan (beberapa menit untuk basis data beberapa GB). Data yang ditulis setelah cadangan dibuat akan hilang.

### Langkah-langkah: memulihkan di server baru (pemulihan bencana)

1. Pasang TrackCore seperti di [Bab 01](01-instalasi.md) dengan **frasa sandi cadangan yang sama** di `.env` (rahasia lain boleh baru).
2. Jalankan `docker compose up -d` dan tunggu sampai *healthy*.
3. Salin berkas cadangan ke volume:

   ```sh
   docker compose cp ./trackcore-20261126T020000Z.tcbk trackcore:/var/lib/trackcore/backups/
   ```

4. Selesaikan penyiapan administrator pertama dengan akun sementara, lalu pulihkan cadangan seperti di atas dan jalankan ulang. Pengguna dari cadangan menggantikan akun sementara.
5. Pulihkan media dan arahkan DNS ke server baru.

### Latihan pemulihan (lakukan secara rutin)

Pulihkan cadangan terbaru ke **instansi terpisah**: nama proyek compose yang berbeda, tanpa port alat yang diterbitkan, dan tanpa akses keluar. Bandingkan jumlah perangkat, posisi hari terakhir dan pengguna dengan server produksi. Catat tanggal dan durasi latihan sebagai bukti RTO.

> **Tips:** Latihan pemulihan sekaligus menguji bahwa frasa sandi yang tersimpan di brankas memang benar.

## Upgrade dan rollback

TrackCore adalah satu image. Skema basis data dimigrasikan maju otomatis saat start (`database.autoMigrate: true`). Migrasi di produksi hanya bergerak **maju**; tidak ada "migrasi mundur" untuk data.

### Sebelum setiap upgrade

1. Baca catatan rilis: migrasi skema, perubahan konfigurasi (kunci yang dihapus harus dihapus juga dari `config.yaml`, karena kunci tak dikenal ditolak), perubahan API, dan status "rollback-safe".
2. Periksa kesehatan: `/readyz` menjawab 200, tidak ada pesan gagal di outbox (**Admin → Tugas & outbox**, kolom **Mati** = 0), dan ruang disk cukup untuk satu cadangan ditambah ruang migrasi (minimal 2 kali tabel terbesar).
3. Buat cadangan (**Admin → Cadangan → Buat cadangan**), salin ke luar server, dan cadangkan `config.yaml` serta `.env`.
4. Uji dulu: pulihkan cadangan itu ke instansi *staging* yang menjalankan versi **baru**, pastikan migrasi berhasil, durasinya dapat diterima, dan UI berfungsi.

### Langkah-langkah: upgrade (Docker Compose)

1. Ambil versi baru:

   ```sh
   git fetch --tags && git checkout vX.Y.Z      # atau set TRACKCORE_IMAGE=registry/trackcore:X.Y.Z
   docker compose build trackcore               # lewati bila memakai image yang sudah jadi
   ```

2. Jalankan versi baru (container lama dihentikan dengan rapi):

   ```sh
   docker compose up -d trackcore
   ```

3. Ikuti log sampai migrasi selesai dan server siap:

   ```sh
   docker compose logs -f trackcore
   ```

4. Verifikasi: `/readyz` 200, **Admin → Statistik & kesehatan** (basis data, jeda outbox kembali mendekati 0, tugas berjalan), peta langsung bergerak, dan satu laporan berhasil dibuat.

Saat berhenti, listener berhenti menerima koneksi, pekerjaan yang sedang berjalan diselesaikan (`server.shutdownTimeout`, batas 30 detik di compose), lalu antrean outbox dan tugas terjadwal dilanjutkan setelah start. Alat GPS menyambung ulang sendiri dan mengirim posisi yang tertahan. Waktu henti biasanya hanya beberapa detik ditambah waktu migrasi.

### Rollback

Pilih cara berdasarkan apakah rilis tersebut mengubah skema secara tidak kompatibel (lihat catatan rilis).

**A. Tanpa perubahan skema, atau hanya perubahan tambahan yang kompatibel**

```sh
git checkout vSEBELUMNYA      # atau TRACKCORE_IMAGE=registry/trackcore:SEBELUMNYA
docker compose up -d --build trackcore
```

Cara ini hanya aman untuk migrasi tambahan (tabel baru, kolom opsional, indeks baru) yang diabaikan versi lama. Uji dulu di *staging* sebelum mengandalkannya.

**B. Skema berubah tidak kompatibel → pulihkan cadangan sebelum upgrade**

1. Selagi versi **baru** masih berjalan, pulihkan cadangan yang dibuat sebelum upgrade (**Admin → Cadangan → Pulihkan**). Pemulihan mengembalikan seluruh skema ke kondisi sebelum upgrade.
2. **Segera** hentikan container agar basis data tidak dimigrasikan maju lagi: `docker compose stop trackcore`.
3. Pindah ke image/tag versi sebelumnya, lalu jalankan: `docker compose up -d trackcore`.
4. Bila versi baru tidak dapat berjalan sama sekali, pulihkan ke basis data baru dengan versi sebelumnya (pemulihan bencana di atas).

> **Perhatian:** Dengan cara B, semua data yang ditulis antara cadangan sebelum upgrade dan saat rollback (posisi, peristiwa, perubahan pengguna) **hilang**. Bila data itu penting, ekspor dulu riwayat posisinya (lihat [Bab 06](06-riwayat-putar-ulang.md)) atau buat laporan latar belakang sebelum memulihkan.

### Rollback konfigurasi

Simpan `config.yaml` di sistem kontrol versi (berkas ini tidak berisi rahasia) dan kembalikan bersama versi programnya. Konfigurasi yang tidak valid menghentikan program saat start dengan daftar masalah yang jelas, tidak pernah berjalan setengah-setengah.

### Daftar periksa upgrade

- [ ] Catatan rilis dibaca, kunci konfigurasi disesuaikan.
- [ ] Cadangan dibuat, diverifikasi (`sha256sum -c`) dan disalin ke luar server.
- [ ] Sudah diuji pada salinan di *staging*.
- [ ] Jadwal pemeliharaan diumumkan.
- [ ] Upgrade selesai, `/readyz` hijau, jeda outbox normal, log audit tanpa galat.
- [ ] Keputusan rollback (A atau B) dan jendela kehilangan datanya dicatat.

## Pemantauan

### Titik pemeriksaan (endpoint)

| Alamat | Fungsi | Catatan |
|---|---|---|
| `GET /healthz` | *Liveness*: proses hidup | Dipakai pemeriksaan kesehatan container. |
| `GET /readyz` | *Readiness*: siap melayani | Memeriksa koneksi basis data, migrasi dan listener. Menjawab 503 saat start atau berhenti. |
| `GET /metrics` | Metrik format Prometheus | Hanya untuk jaringan pemantauan. |
| **Admin → Statistik & kesehatan** | Kesehatan rinci untuk Administrator server | Basis data, outbox, tugas, modul, disk ([Bab 19](19-administrasi-server.md#statistik--kesehatan)). |

### Melindungi /metrics

Tanpa pengaturan, `/metrics` **terbuka** untuk siapa saja yang dapat menjangkau port web (tidak memerlukan login). Contoh konfigurasi Caddy dan nginx menyembunyikannya dari internet (menjawab 404), tetapi bila port 8082 dapat dijangkau langsung, lindungi dengan salah satu atau kedua pengaturan berikut:

```yaml
metrics:
  token:
    env: TRACKCORE_METRICS_TOKEN     # atau file: /run/secrets/metrics_token
  allowedCidrs: ["10.0.0.0/8", "127.0.0.1"]
```

- `token` — Prometheus harus mengirim header `Authorization: Bearer <token>`; tanpa token yang benar jawabannya 401.
- `allowedCidrs` — hanya alamat/rentang ini yang boleh mengambil metrik; lainnya mendapat 403. Alamat klien mengikuti `server.trustedProxies`, jadi di belakang *reverse proxy* daftarkan proksinya di `trustedProxies` dan alamat Prometheus di sini.
- Bila keduanya diisi, keduanya wajib terpenuhi.

**Langkah-langkah:**

1. Buat token acak, misalnya `openssl rand -base64 32`, dan isi `TRACKCORE_METRICS_TOKEN=<token>` di `.env` (`compose.yaml` meneruskannya ke container). Ini sudah cukup untuk token: `metrics.token` secara bawaan membaca variabel ini, jadi `config.yaml` tidak perlu diubah.
2. Bila ingin membatasi alamat, tambahkan `metrics.allowedCidrs` (blok di atas) ke `config.yaml`. Tulis `token:` di blok itu hanya bila token diambil dari sumber lain, misalnya `file:`; blok yang ditulis menggantikan rujukan bawaan.
3. Jalankan ulang: `docker compose up -d`.
4. Simpan token yang sama di server Prometheus (lihat contoh di bawah).

### Metrik penting

Semua nama metrik diawali `trackcore_`. Labelnya sengaja sederhana (protokol, konsumen, tugas, volume, penyedia) dan tidak pernah berisi ID perangkat, pengguna atau tenant.

| Metrik | Arti |
|---|---|
| `trackcore_gateway_connections` | Koneksi alat yang terbuka per protokol dan transport |
| `trackcore_positions_total{outcome}` | Posisi yang diterima/duplikat/tersaring |
| `trackcore_ingest_duration_seconds` | Waktu dari dekode sampai tersimpan |
| `trackcore_ws_clients` | Jumlah peramban yang terhubung ke peta langsung |
| `trackcore_notifications_total{channel,status}` | Pengiriman notifikasi |
| `trackcore_outbox_rows{consumer,status}` | Isi antrean outbox (tertunda/sedang diproses/mati) |
| `trackcore_outbox_lag_seconds{consumer}` | Umur pesan tertua yang belum diproses |
| `trackcore_job_last_success{job}` | 1 = tugas terakhir berhasil, 0 = gagal |
| `trackcore_job_last_run_timestamp_seconds{job}` | Waktu tugas terakhir dijalankan |
| `trackcore_db_pool_connections{state}` | Pemakaian *pool* koneksi basis data |
| `trackcore_disk_free_bytes{volume}` / `trackcore_disk_total_bytes{volume}` | Ruang disk volume `data`, `media`, `backups`, `reports` |
| `trackcore_external_provider_up{provider}` | Hasil uji koneksi terakhir ke layanan eksternal (setiap 5 menit) |
| `trackcore_build_info{version}` | Versi yang sedang berjalan |

Contoh konfigurasi pengambilan metrik di Prometheus:

```yaml
scrape_configs:
- job_name: trackcore
  metrics_path: /metrics
  static_configs: [{targets: ["trackcore:8082"]}]
  # bila metrics.token diatur:
  authorization: {type: Bearer, credentials_file: /etc/prometheus/trackcore-metrics-token}
```

### Peringatan (alert) yang disarankan

| Nama | Kondisi (PromQL) | Artinya |
|---|---|---|
| TrackCoreDown | `up{job="trackcore"} == 0` selama 2 menit | Server tidak dapat dihubungi |
| TrackCoreOutboxLag | `max(trackcore_outbox_lag_seconds) > 300` selama 10 menit | Pemrosesan latar belakang tertinggal lebih dari 5 menit |
| TrackCoreOutboxDeadLetters | `sum(trackcore_outbox_rows{status="dead"}) > 0` selama 15 menit | Ada pesan yang gagal permanen |
| TrackCoreDiskLow | `trackcore_disk_free_bytes / trackcore_disk_total_bytes < 0.15` selama 15 menit | Sisa disk di bawah 15 % |
| TrackCoreJobFailing | `trackcore_job_last_success == 0` selama 1 jam | Ada tugas terjadwal yang gagal |
| TrackCoreBackupStale | `time() - trackcore_job_last_run_timestamp_seconds{job="admin.backup"} > 2 * 86400` | Tidak ada cadangan terjadwal selama 2 hari |
| TrackCoreDBPoolSaturated | `acquired / max > 0.9` selama 10 menit | *Pool* koneksi basis data hampir penuh |
| TrackCoreHTTP5xx | rasio respons 5xx > 2 % selama 10 menit | Banyak galat server |
| TrackCoreProviderDown | `trackcore_external_provider_up == 0` selama 30 menit | Layanan eksternal (geocoder, SMTP, dll.) tidak terjangkau |
| TrackCoreNoPositions | tidak ada posisi diterima selama 30 menit | Tidak ada data alat masuk sama sekali |

Pantau juga container basis data: jumlah koneksi dibanding `max_connections`, volume WAL, umur cadangan, dan pemakaian volume `db-data`.

### Log

- Log ditulis ke *stdout* sebagai satu objek JSON per baris (`logging.format: json`), atau teks (`text`). Tingkat log diatur dengan `logging.level` atau variabel `TRACKCORE_LOG_LEVEL`.
- Kunci standar: `time` (UTC), `level`, `msg`, `service`, `version`; ditambah misalnya `module`, `job`, `protocol`. Log permintaan HTTP berisi `method`, `path`, `status`, `durationMs`, `ip` dan `requestId`.
- Setiap respons membawa header `X-Request-ID`, yang juga muncul di pesan galat di layar (**ID permintaan**) dan di log. **Sertakan ID ini saat melaporkan masalah.**
- Nilai rahasia (kata sandi, token, frasa sandi, kunci API, alamat koneksi basis data, dan sejenisnya) otomatis diganti `[REDACTED]`. Isi permintaan dan data mentah alat (di luar inspeksi paket yang terbatas) tidak pernah dicatat.
- Arti tingkat log: `error` = perlu tindakan (tugas gagal, pesan gagal permanen, galat 5xx); `warn` = layanan menurun (penyedia tidak terjangkau, pengiriman diulang); `info` = siklus hidup (start, migrasi, status modul); `debug` = per permintaan.

Melihat log:

```sh
docker compose logs -f --since 1h trackcore
```

Atur rotasi log Docker agar disk tidak penuh, misalnya di `/etc/docker/daemon.json`:

```json
{"log-driver":"json-file","log-opts":{"max-size":"50m","max-file":"5"}}
```

## Retensi data

Data lama dihapus oleh tugas terjadwal. Status setiap tugas (terakhir dijalankan, status, galat, durasi) terlihat di **Admin → Tugas & outbox**, dan tugas dapat dijalankan segera dengan **Jalankan sekarang**. Untuk tugas yang menghapus data, dialog konfirmasi meminta Anda mengetik nama teknis tugas terlebih dahulu.

| Data | Pengaturan | Tugas | Perilaku |
|---|---|---|---|
| Posisi | `tracking.retentionDays` (30; 0 = selamanya) | `positions.partitions` (6 jam) | Menghapus partisi waktu yang lebih tua dari jendela retensi; sekaligus menyiapkan partisi mendatang |
| Outbox (yang selesai) | `outbox.retention` (72 jam) | `platform.outbox-purge` (1 jam) | Menghapus baris yang sudah selesai; yang tertunda/mati tetap disimpan |
| Berkas laporan | `reports.fileRetention` (7 hari) | `reports.retention` (1 jam) | Menghapus berkas laporan kedaluwarsa |
| Media | `media.retentionDays` (90; 0 = selamanya) | `media.retention` (1 jam) | Menghapus data dan berkas media secara bertahap, dicatat di audit per tenant |
| Log pengiriman penerusan data | pengaturan modul | `forwarding.deliveries.purge` (1 jam) | Menghapus log pengiriman lama |
| Statistik admin | tetap (730 hari) | `admin.stats-retention` (24 jam) | Memangkas statistik harian |
| Sesi dan token | `security.*` | `identity.cleanup` (10 menit) | Menghapus sesi/token kedaluwarsa |
| Tautan berbagi | `sharing.maxTtl` | `sharing.purge` (24 jam) | Menghapus tautan kedaluwarsa |
| *Cache* alamat | `geocoder.cacheTtl` | `location.geocodeCachePurge` (24 jam) | Menghapus alamat tersimpan yang kedaluwarsa |
| Inspeksi paket | `gateway.captureRetention`, `captureMaxBytes` | `gateway.capture-retention` (1 jam) | Menghapus paket tertangkap yang lebih tua dari 24 jam dan perangkat tak dikenal yang tidak terlihat 30 hari |
| Cadangan | `backup.keep` | `admin.backup` (`backup.schedule`) | Menyimpan N cadangan terbaru |
| Log audit | – | tidak ada | **Disimpan selamanya**; arsipkan manual bila kebijakan perusahaan mengharuskan |

### Langkah-langkah: mengubah retensi

1. Ubah `config.yaml`, misalnya `tracking.retentionDays: 90`.
2. Jalankan ulang: `docker compose restart trackcore`.

> **Perhatian:** Memperpendek retensi menghapus data pada jalannya tugas berikutnya. Buat cadangan dulu bila data itu mungkin masih dibutuhkan. Memperpanjang retensi hanya berlaku untuk data yang belum terhapus.

### Perencanaan disk

Posisi adalah data terbesar: ±350 byte per posisi sebelum indeks (1.000 perangkat tiap 30 detik ≈ 1 GB/hari). Siapkan volume `db-data` sebesar `retentionDays` × volume harian × ±2 (indeks, WAL, *bloat*), dan pasang peringatan `TrackCoreDiskLow`. Contoh: 1.000 perangkat dengan retensi 30 hari ≈ 30 × 1 GB × 2 = ±60 GB. Media dibatasi per tenant oleh `media.tenantQuotaBytes`.

## Operasi offline dan tanpa internet

TrackCore **hanya membutuhkan PostgreSQL/PostGIS** untuk melacak alat. Semua layanan eksternal bersifat opsional; bila salah satunya gagal, hanya satu fitur yang menurun, sedangkan penerimaan data, peta langsung, riwayat, laporan dan peringatan tetap berjalan.

### Perilaku saat layanan eksternal gagal

| Layanan | Dipanggil dari | Bila gagal | Alternatif offline |
|---|---|---|---|
| Geocoder (alamat) | server | Posisi tersimpan tanpa alamat; tidak pernah menghambat penerimaan data | `geocoder.enabled: false` atau Nominatim sendiri |
| Geolokasi (LBS/Wi-Fi) | server | Posisi yang hanya berbasis BTS tetap tanpa koordinat | `geolocation.enabled: false` |
| Pencocokan peta (OSRM) | server | Riwayat menampilkan titik mentah | Matikan atau OSRM lokal |
| SMTP (email) | server | Email notifikasi, atur ulang kata sandi dan laporan terjadwal dicoba ulang lalu gagal; notifikasi web tidak terpengaruh | Relay email internal |
| Telegram, SMS | server | Pengiriman dicoba ulang lalu gagal; perintah lewat SMS ditolak | *Gateway* SMS lokal |
| Web Push | layanan peramban | Push gagal; notifikasi di aplikasi tidak terpengaruh | Tidak tersedia offline |
| OIDC (SSO) | server | Masuk dengan SSO gagal; masuk dengan kata sandi tetap bisa kecuali `oidc.force` | IdP sendiri; sediakan satu admin lokal |
| S3 | server | Unggahan media gagal, posisi tidak terpengaruh | `media.storage: local` atau MinIO |
| Ubin/gaya peta | peramban | Latar peta kosong; penanda, riwayat dan laporan tetap berfungsi; pengguna dapat berpindah ke peta dasar lain | Server ubin lokal |
| Penerusan data/webhook | server | Antrean persisten terbatas dengan percobaan ulang; data tertua dibuang bila melewati batas | Tujuan internal lewat `egress.allowHosts` |

Saat start, server mencatat baris log `external providers enabled=... offlineReady=...` serta satu baris `offline readiness` untuk setiap layanan yang membutuhkan alamat di luar jaringan lokal. Layanan sisi server diuji koneksinya setiap 5 menit (hanya koneksi TCP, tanpa mengirim data atau kredensial) oleh tugas `operations.provider-probe`; perubahan status dicatat sebagai `external provider unreachable` (WARN) dan `reachable again` (INFO), serta tersedia sebagai metrik `trackcore_external_provider_up`.

### Langkah-langkah: instalasi tanpa internet (air-gapped)

1. Siapkan image di dalam jaringan: bangun sendiri (`make docker`) atau pindahkan image (`docker save trackcore:X | ssh host docker load`), dan sediakan juga image `postgis/postgis:17-3.5`. Antarmuka web sudah tertanam di program dan font disajikan sendiri, sehingga tidak butuh CDN.
2. Atur konfigurasi agar tidak memanggil layanan luar:

   ```yaml
   geocoder: {enabled: false}
   geolocation: {enabled: false}
   mapMatching: {enabled: false}
   map:
     tileUrl: http://tiles.lan/{z}/{x}/{y}.png   # server ubin lokal
     attribution: "© OpenStreetMap contributors"
     defaultBasemap: lokal
     basemaps:
       - {id: lokal, name: Peta Kantor, type: raster, url: "http://tiles.lan/{z}/{x}/{y}.png", attribution: "© OpenStreetMap contributors", maxZoom: 19}
   notifications:
     smtp: {host: mail.lan, port: 25, startTls: false}
   ```

   Katalog peta dasar bawaan memuat ubin dari internet; ganti dengan entri lokal seperti di atas, atau tandai entri bawaan dengan `disabled: true` (lihat [Lampiran D](lampiran-d-konfigurasi.md#map--peta)).
3. Jalankan, lalu pastikan log berisi `offlineReady=true`. Pengaturan peta di **Admin → Pengaturan server** (`map.*`) juga dapat mengganti alamat ubin saat berjalan.
4. Sinkronkan jam server dengan NTP internal. Alat mengirim waktu sendiri, dan posisi yang terlalu jauh di masa depan ditolak (`filter.future`).

### Gangguan jaringan

- **Basis data tidak tersedia:** `/readyz` menjawab 503, data alat tidak diakui (ACK tidak dikirim, sehingga alat yang mendukungnya mengirim ulang), dan HTTP menjawab 503. Semuanya pulih sendiri saat basis data kembali; outbox menjamin tidak ada peristiwa tersimpan yang hilang.
- **Internet putus, jaringan lokal hidup:** pelacakan tetap berjalan; layanan eksternal menurun seperti tabel di atas dan pulih sendiri.

## Kapasitas dan hasil uji beban

Hasil berikut dicatat pada 26 November 2026 di **host laboratorium pengembangan**, bukan jaminan kapasitas:

- Host: WSL2 di Windows 11, 16 vCPU, 15 GiB RAM. PostgreSQL berjalan di Docker **pada host yang sama dengan konfigurasi bawaan** (tidak disetel), berbagi mesin dengan simulator dan pengujian lain.
- Beban: alat virtual mengirim tiap 30 detik, campuran GT06 TCP, Teltonika TCP/UDP dan OsmAnd HTTP, termasuk "badai sambung ulang" (semua alat terputus dan tersambung kembali bersamaan).
- Target: posisi tampil di peramban dalam waktu kurang dari 1 detik untuk 95 % data (P95 < 1 detik).

| Jumlah perangkat | Hasil |
|---|---|
| 100 | **Target tercapai** |
| 1.000 | **Target tercapai** — P95 ke layar ±253 ms, termasuk badai sambung ulang |
| 5.000 | **Target tercapai** — P95 ke layar ±478 ms; waktu balasan (ACK) ke alat sempat naik ke ±1,2 detik sesaat setelah badai sambung ulang, lalu normal kembali; antrean terkuras penuh |
| 10.000 | **Target tidak tercapai** di host ini — target terpenuhi ±90 detik pertama, lalu antrean pemrosesan latar belakang (geofence, perawatan, peristiwa) menumpuk dan latensi memburuk |

Catatan penting:

- Di semua pengujian, program TrackCore hanya memakai 0,7–2,4 inti CPU dari 16. Batasnya ada pada PostgreSQL yang berbagi host dan belum disetel, bukan pada program TrackCore.
- **Uji ketahanan 72 jam belum dilakukan.** Yang sudah dilakukan hanya uji 30 menit dengan 1.000 perangkat: latensi stabil (P95 ke layar ±255 ms), memori server datar di ±93 MiB, dan antrean kosong di akhir. Pada uji itu tercatat 0,26 % ACK yang terlambat (*timeout*) dan penyebabnya belum dipastikan.
- Rekomendasi: dengan bukti yang ada, instalasi **sampai ±5.000 perangkat** didukung. Untuk armada yang lebih besar diperlukan PostgreSQL di server terpisah yang disetel khusus (misalnya `shared_buffers`, `max_wal_size`, pengaturan *checkpoint*), dan sebaiknya diuji dulu dengan beban yang mendekati kondisi Anda.

## Rutinitas operasional yang disarankan

| Frekuensi | Pekerjaan |
|---|---|
| Harian | Periksa **Admin → Statistik & kesehatan** (**Status keseluruhan**, **Masalah**, sisa disk); pastikan cadangan terjadwal berhasil dan salinan luar server diperbarui. |
| Mingguan | Periksa **Tugas & outbox** (tidak ada **Galat terakhir**, kolom **Mati** = 0); tinjau **Perangkat tak dikenal** dan **Log audit**. |
| Bulanan | Latihan pemulihan ke instansi terpisah; tinjau pertumbuhan disk terhadap retensi; periksa rilis baru. |
| Setiap perubahan besar | Cadangan dulu, uji di *staging*, catat keputusan rollback. |

## Ringkasan

- Aktifkan `backup.schedule`, salin cadangan ke luar server setiap hari, dan simpan frasa sandi terpisah. Media dan konfigurasi dicadangkan tersendiri.
- Pemulihan mengganti seluruh basis data, memerlukan konfirmasi `RESTORE <nama>` dan start ulang; latih secara rutin.
- Upgrade = cadangan, uji di *staging*, `docker compose up -d`. Rollback memakai cara A (tanpa perubahan skema) atau B (pulihkan cadangan sebelum upgrade).
- Pantau `/healthz`, `/readyz`, `/metrics` dan log JSON; pasang peringatan untuk outbox, disk, tugas dan cadangan.
- TrackCore tetap melacak tanpa internet; layanan eksternal hanya menurunkan fitur masing-masing.
- Kapasitas terbukti sampai 5.000 perangkat di host laboratorium; 10.000 perangkat dan uji 72 jam belum terbukti.

## Lihat juga

- [Bab 01 — Instalasi & setup awal](01-instalasi.md)
- [Bab 19 — Administrasi server](19-administrasi-server.md)
- [Bab 24 — Pemecahan masalah](24-pemecahan-masalah.md)
- [Lampiran D — Referensi singkat konfigurasi](lampiran-d-konfigurasi.md)
