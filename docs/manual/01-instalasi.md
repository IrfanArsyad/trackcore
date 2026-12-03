# Bab 01 — Instalasi & setup awal

Di bab ini Anda akan belajar memasang TrackCore di server Linux sendiri dengan Docker Compose: menyiapkan kebutuhan sistem, membuat berkas konfigurasi dan rahasia dengan *wizard* penyiapan, menjalankan kedua container, membuat akun administrator pertama, memasang HTTPS di depan TrackCore, membuka port untuk alat GPS, membuat cadangan pertama, dan memeriksa bahwa semuanya siap dipakai. Bab ini ditujukan untuk administrator sistem yang terbiasa dengan terminal Linux.

> **Hak akses:** Semua langkah di bab ini dilakukan oleh administrator sistem yang memiliki akses *shell* (SSH) ke server dan hak menjalankan Docker. Akun yang dibuat di halaman penyiapan otomatis menjadi **Administrator server**.

## Gambaran instalasi

Instalasi standar TrackCore terdiri dari **tepat dua container** (lihat juga [Bab 00](00-pendahuluan.md)):

| Container | Isi | Keterangan |
|---|---|---|
| `trackcore` | Program TrackCore (Go) beserta antarmuka web yang sudah tertanam | Berjalan sebagai pengguna non-root dengan sistem berkas *read-only*. Menerbitkan port web (bawaan 8082) dan port alat GPS. |
| `db` | PostgreSQL 17 + PostGIS 3.5 | Hanya terhubung ke jaringan internal Docker (`backend`). Port basis data 5432 **tidak pernah** diterbitkan ke luar. |

Data disimpan di *volume* Docker berikut, sehingga tetap aman saat container diperbarui atau dibuat ulang:

| Volume | Isi |
|---|---|
| `db-data` | Seluruh basis data (semua tenant, posisi, peristiwa, pengaturan, log audit) |
| `trackcore-data` | Berkas kerja server, misalnya hasil laporan dan berkas token penyiapan |
| `trackcore-media` | Berkas media (foto/video dari alat) bila memakai penyimpanan lokal |
| `trackcore-backups` | Berkas cadangan terenkripsi |

Basis data dibuat dengan dua peran (*role*) terpisah: `trackcore_owner` (pemilik skema, dipakai untuk migrasi dan cadangan) dan `trackcore_app` (dipakai aplikasi sehari-hari, dengan pemisahan data antar-tenant yang dipaksakan oleh basis data). Keduanya dibuat otomatis saat container `db` pertama kali dijalankan; Anda tidak perlu membuatnya sendiri.

## Kebutuhan sistem

| Komponen | Kebutuhan |
|---|---|
| Sistem operasi | Linux x86-64 atau arm64 |
| Perangkat lunak | Docker Engine versi 25 atau lebih baru, dengan *plugin* `docker compose` |
| Sumber daya awal | 4 vCPU, 8 GB RAM, SSD 60 GB — titik awal dari uji laboratorium, **bukan jaminan**. Pantau pemakaian disk setelah berjalan ([Bab 21](21-operasional.md)). |
| Perkiraan data | 1.000 perangkat yang mengirim tiap 30 detik ≈ 2,9 juta posisi/hari ≈ 1 GB/hari sebelum indeks dan WAL |
| Nama domain | Disarankan, misalnya `track.perusahaan-anda.co.id`, agar HTTPS dapat dipasang |
| Firewall masuk | 80/443 (bila memakai *reverse proxy*) atau 8082 (akses langsung), ditambah port alat GPS untuk protokol yang diaktifkan. **Jangan pernah** membuka 5432. |

> **Catatan:** Untuk armada di atas ±5.000 perangkat, lihat batasan kapasitas di [Bab 21](21-operasional.md#kapasitas-dan-hasil-uji-beban).

## Langkah 1 — Ambil rilis TrackCore

**Langkah-langkah:**

1. Masuk ke server lewat SSH.
2. Ambil kode/rilis TrackCore dari repositori perusahaan Anda, lalu masuk ke foldernya:

   ```sh
   git clone <repositori TrackCore Anda> trackcore && cd trackcore
   ```

Semua perintah selanjutnya dijalankan dari folder ini.

## Langkah 2 — Buat konfigurasi dan rahasia dengan wizard penyiapan

TrackCore menyediakan *wizard* penyiapan (`scripts/setup`) yang menulis dua berkas sekaligus:

| Berkas | Isi | Hak akses berkas |
|---|---|---|
| `config.yaml` | Konfigurasi server. **Tidak berisi rahasia**: kata sandi dan kunci hanya dirujuk lewat nama variabel lingkungan, sehingga berkas ini aman disimpan di sistem kontrol versi. | 0640 |
| `.env` | Rahasia yang dibuat acak: kata sandi superuser PostgreSQL, kata sandi peran pemilik dan peran aplikasi, alamat koneksi basis data (DSN), **token penyiapan** sekali pakai, dan **frasa sandi cadangan**. | 0600 (hanya pemilik) |

Wizard membuat lima rahasia acak 256-bit yang saling independen dan tidak pernah menampilkannya di layar.

**Langkah-langkah:**

1. Jalankan wizard dengan alamat publik server Anda. Contoh untuk server di belakang *reverse proxy* HTTPS, dengan protokol GT06, Teltonika dan OsmAnd:

   ```sh
   go run ./scripts/setup -public-url https://track.perusahaan-anda.co.id \
     -protocols gt06:5023,teltonika:5027,osmand:5055 -behind-proxy -out .
   ```

   Bila Go belum terpasang di server, jalankan lewat container Go:

   ```sh
   docker run --rm -v "$PWD:/src" -w /src golang:1.27.4 \
     go run ./scripts/setup -public-url https://track.perusahaan-anda.co.id -out .
   ```

2. Perhatikan pesan penutup wizard: ia menyebutkan berkas yang ditulis dan tiga langkah berikutnya.
3. **Segera** simpan nilai `TRACKCORE_BACKUP_PASSPHRASE` dari berkas `.env` ke pengelola kata sandi (*password manager*) atau brankas perusahaan.

> **Perhatian:** Tanpa frasa sandi cadangan (`TRACKCORE_BACKUP_PASSPHRASE`), berkas cadangan **tidak dapat dipulihkan sama sekali**. Simpan frasa ini terpisah dari berkas cadangannya.

Pilihan wizard yang tersedia:

| Pilihan | Bawaan | Keterangan |
|---|---|---|
| `-public-url` | (wajib) | Alamat publik yang dibuka pengguna, misalnya `https://track.perusahaan-anda.co.id`. Harus URL http/https lengkap tanpa nama pengguna/kata sandi. Alamat `https://` otomatis menyalakan *cookie* aman (`security.secureCookies: true`). |
| `-protocols` | `gt06:5023,teltonika:5027,osmand:5055` | Protokol alat yang diaktifkan beserta portnya, format `nama:port,...`. Port tidak boleh bentrok satu sama lain atau dengan port web. |
| `-behind-proxy` | mati | Pakai bila HTTPS diterminasi oleh Caddy/nginx. Wizard lalu memercayai alamat proksi di jaringan privat dan mengikat port web hanya ke `127.0.0.1` (`TRACKCORE_HTTP_BIND=127.0.0.1`). |
| `-http-port` | `8082` | Port web/API yang dipublikasikan di *host* (`TRACKCORE_HTTP_PORT` di `.env`). Di dalam container server selalu mendengarkan port 8082. |
| `-language` | `en` | Bahasa bawaan notifikasi: `en` atau `id`. |
| `-out` | `.` | Folder tujuan `config.yaml` dan `.env`. |
| `-force` | mati | Menimpa berkas yang sudah ada. Tanpa pilihan ini wizard menolak menimpa. |
| `-i` | mati | Mode tanya-jawab: wizard menanyakan alamat publik, daftar protokol dan apakah server berada di belakang *reverse proxy*. |

Selain itu, `config.yaml` hasil wizard sudah berisi: folder data `/var/lib/trackcore`, retensi posisi 30 hari, pendaftaran mandiri dimatikan, **cadangan terjadwal setiap 24 jam dengan 7 berkas terakhir disimpan**, dan titik tengah peta awal di Tangerang Selatan.

> **Catatan:** `-http-port` hanya mengubah port di sisi *host*. `compose.yaml` memetakan `TRACKCORE_HTTP_PORT` ke port 8082 di dalam container, menyetel `TRACKCORE_SERVER_PORT=8082` dan pemeriksaan kesehatannya memanggil port 8082, sehingga nilai apa pun tetap berfungsi. Bila memakai *reverse proxy* di jaringan compose, proksi tetap diarahkan ke `trackcore:8082`.

> **Tips:** Untuk uji coba di jaringan lokal tanpa domain dan tanpa HTTPS, gunakan alamat `http://` (misalnya `http://192.168.1.10:8082`). Wizard lalu mematikan *cookie* aman; dengan *cookie* aman menyala, peramban tidak akan menyimpan sesi masuk di koneksi HTTP biasa.

### Alternatif: menyiapkan berkas secara manual

Bila tidak ingin memakai wizard:

1. Salin `config/config.example.yaml` (referensi lengkap setiap kunci, lihat [Lampiran D](lampiran-d-konfigurasi.md)) menjadi `config.yaml`.
2. Salin `deploy/compose.env.example` menjadi `.env`.
3. Ganti setiap nilai `CHANGE_ME` dengan nilai acak panjang, misalnya hasil perintah:

   ```sh
   openssl rand -base64 32 | tr '+/' '-_' | tr -d '='
   ```

4. Batasi hak akses berkas: `chmod 600 .env`.

Rahasia juga dapat dibaca dari berkas (misalnya Docker secrets) dengan bentuk `setupToken: {file: /run/secrets/setup_token}`.

## Langkah 3 — Sesuaikan port alat GPS di compose

Berkas `compose.yaml` bawaan menerbitkan port web dan port alat untuk tiga protokol bawaan:

| Protokol | Port | Transport | Keterangan |
|---|---|---|---|
| GT06 (`gt06`) | 5023 | TCP | Keluarga Concox/GT06 |
| Teltonika (`teltonika`) | 5027 | TCP + UDP | Codec 8/8E/16 |
| OsmAnd (`osmand`) | 5055 | TCP (HTTP) | Aplikasi OsmAnd / Traccar Client |

Bila Anda memakai wizard dengan protokol lain (misalnya `-protocols gt06:5023,h02:5013`), port tambahannya otomatis ditulis ke `compose.override.yaml`, yang dibaca Docker Compose tanpa pengaturan lagi. Wizard tidak pernah menimpa `compose.override.yaml` buatan Anda sendiri, dan menolak nama protokol yang tidak didukung. Anda tetap harus membuka port itu di firewall.

Daftar `ports:` pada layanan `trackcore` harus **sama persis** dengan protokol yang diaktifkan di `config.yaml`. Protokol yang tidak diterbitkan tidak dapat dijangkau alat; port yang diterbitkan tetapi protokolnya tidak aktif akan ditolak oleh sistem operasi. Cara menambah protokol lain dijelaskan di bagian [Membuka port alat GPS](#membuka-port-alat-gps).

## Langkah 4 — Jalankan TrackCore

**Langkah-langkah:**

1. Bangun dan jalankan kedua container:

   ```sh
   docker compose up -d --build
   ```

2. Periksa bahwa kedua layanan berstatus *healthy*:

   ```sh
   docker compose ps
   ```

3. Ikuti log TrackCore. Log ditulis sebagai baris JSON; cari baris tentang migrasi yang diterapkan (`migration applied`) dan tanda server siap:

   ```sh
   docker compose logs -f trackcore
   ```

Pada start pertama, container basis data menjalankan skrip inisialisasi yang membuat peran `trackcore_owner` dan `trackcore_app`. TrackCore kemudian membuat seluruh tabel (migrasi) sebagai pemilik skema, lalu memberikan hak baca-tulis data kepada peran aplikasi.

> **Tips:** Bila container `trackcore` langsung berhenti, periksa log-nya. Konfigurasi yang tidak valid menghentikan program saat start dengan daftar masalah yang jelas (`invalid configuration: ...`), dan kunci konfigurasi yang tidak dikenal juga ditolak. Konfigurasi dapat diperiksa dengan perintah `trackcore config-check -config <berkas>`, yang menampilkan konfigurasi efektif dengan rahasia disamarkan.

## Langkah 5 — Buat administrator pertama

Selama belum ada satu akun pun, antarmuka web otomatis menampilkan halaman penyiapan **Siapkan TrackCore** saat alamat publik dibuka.

| Isian | Keterangan |
|---|---|
| **Token penyiapan** | Token sekali pakai. Ambil dari `.env` (nilai `TRACKCORE_SETUP_TOKEN`). Petunjuk di bawah kolom ini juga menjelaskan lokasi token buatan server. |
| **Nama organisasi** | Nama tenant pertama, misalnya "PT Armada Serpong". Nama ini tampil sebagai **Organisasi** di menu akun. |
| **Nama lengkap** | Nama administrator. |
| **Email** | Alamat email untuk masuk. |
| **Kata sandi** | Kata sandi yang kuat. Server mewajibkan panjang minimal sesuai `security.passwordMinLength` (bawaan **10 karakter**). |
| **Konfirmasi kata sandi** | Ulangi kata sandi. |

![Halaman penyiapan Siapkan TrackCore](img/01-setup-form.png)

*Gambar 1.1 — Halaman **Siapkan TrackCore** dengan contoh isian: **Token penyiapan** beserta petunjuk lokasi token, **Nama organisasi**, **Nama lengkap**, **Email**, **Kata sandi** (minimal 10 karakter), **Konfirmasi kata sandi** dan tombol **Buat administrator**.*

**Langkah-langkah:**

1. Buka alamat publik TrackCore di peramban, misalnya `https://track.perusahaan-anda.co.id`. Halaman **Siapkan TrackCore** tampil.
2. Salin nilai `TRACKCORE_SETUP_TOKEN` dari berkas `.env` ke kolom **Token penyiapan**.
3. Isi **Nama organisasi**, **Nama lengkap**, **Email**, **Kata sandi** dan **Konfirmasi kata sandi**.
4. Klik **Buat administrator**.
5. TrackCore membuat tenant pertama dan akun **Administrator server**, lalu langsung memasukkan Anda dan membuka **Tampilan armada**. Bila server mewajibkan autentikasi dua faktor (`security.totpEnforce: true`), Anda lebih dulu diarahkan ke halaman **Siapkan autentikasi dua faktor** (lihat [Bab 02](02-akun-preferensi.md)).

> **Catatan:** Petunjuk di bawah kolom kata sandi mengikuti batas server (`security.passwordMinLength`, bawaan 10 karakter); kata sandi yang lebih pendek langsung ditandai sebelum dikirim.

Hal yang perlu diketahui tentang token penyiapan:

- Token hanya berlaku **satu kali**. Setelah administrator pertama dibuat, halaman penyiapan hanya menampilkan **TrackCore sudah disiapkan** dengan pesan **Penyiapan sudah selesai. Silakan masuk.** dan tombol **Masuk** (Gambar 1.2). Anda boleh menghapus `TRACKCORE_SETUP_TOKEN` dari `.env` setelahnya.

  ![Halaman penyiapan setelah selesai](img/01-setup.png)

  *Gambar 1.2 — Halaman penyiapan setelah administrator pertama dibuat: **TrackCore sudah disiapkan**, pesan **Penyiapan sudah selesai. Silakan masuk.** dan tombol **Masuk**.*

- Bila tidak ada token yang dikonfigurasi, server membuat token acak dan menyimpannya di berkas `setup-token` di folder data server (pada instalasi compose: `/var/lib/trackcore/setup-token`, hak akses 0600). Baca berkas tersebut dari dalam container, misalnya `docker compose exec trackcore cat /var/lib/trackcore/setup-token`. Berkas ini dihapus otomatis setelah penyiapan selesai.
- Nilai token **tidak pernah** dicetak di log server. Saat server berjalan tanpa akun, log hanya memuat satu baris peringatan "initial setup required" yang menyebut sumber token: `setupTokenFile=/var/lib/trackcore/setup-token` untuk token buatan server, atau `setupTokenEnv=TRACKCORE_SETUP_TOKEN` bila token diambil dari `.env`. Ambil tokennya dari `.env` atau dari berkas tersebut.
- Permintaan penyiapan dibatasi ketat jumlahnya untuk mencegah tebakan token.
- Pada lingkungan pengembangan (`make dev`), tokennya adalah nilai `TRACKCORE_SETUP_TOKEN` di `.env` lokal (salinan `.env.example`), bawaannya `dev-setup-token-change-me`. Nilai ini hanya untuk komputer pengembang; jangan dipakai di server produksi.

> **Tips:** Token dapat juga dikirim lewat alamat, misalnya `https://track.perusahaan-anda.co.id/setup?token=<token>`; kolom **Token penyiapan** lalu terisi otomatis. Jangan kirim alamat seperti ini lewat saluran yang tidak aman.

> **Catatan:** Untuk instalasi tanpa peramban, administrator pertama juga dapat dibuat dari baris perintah dengan subperintah `trackcore bootstrap-admin -config <berkas> -email ... -name ... -tenant ...` (kata sandi dibaca dari variabel `TRACKCORE_ADMIN_PASSWORD` atau dari input). Perintah ini gagal bila sudah ada akun.

Langkah yang disarankan setelah masuk pertama kali:

1. Aktifkan autentikasi dua faktor (TOTP) untuk akun administrator ini (lihat [Bab 02](02-akun-preferensi.md)).
2. Buat akun **Administrator** tenant untuk pekerjaan sehari-hari, jangan memakai akun Administrator server setiap hari ([Bab 18](18-pengguna-izin-tenant.md)).
3. Tinjau **Admin → Pengaturan server**, misalnya bahasa dan zona waktu bawaan ([Bab 19](19-administrasi-server.md)).

## Langkah 6 — Pasang HTTPS (TLS) di depan TrackCore

Lalu lintas web (antarmuka, API, WebSocket) berjalan sebagai HTTP biasa di dalam instalasi, lalu dienkripsi oleh *reverse proxy* di depannya. TrackCore menyediakan contoh konfigurasi untuk **Caddy** (sertifikat otomatis) dan **nginx**. Port alat GPS **tidak** melewati *reverse proxy* ini; port tersebut diterbitkan langsung oleh container `trackcore`.

### Pilihan A: Caddy (sertifikat HTTPS otomatis)

Contoh di folder `deploy/caddy` meneruskan semua permintaan ke `trackcore:8082`, menjaga koneksi WebSocket tetap terbuka, mengirim header HSTS, menyembunyikan `/metrics` dari internet, dan hanya memercayai header `X-Forwarded-*` dari jaringan privat.

**Langkah-langkah:**

1. Tambahkan ke `.env`:

   ```sh
   TRACKCORE_DOMAIN=track.perusahaan-anda.co.id
   ACME_EMAIL=it@perusahaan-anda.co.id
   TRACKCORE_HTTP_BIND=127.0.0.1
   ```

   `TRACKCORE_HTTP_BIND=127.0.0.1` menjaga port 8082 tidak terbuka ke internet, karena Caddy yang melayani port 80/443.
2. Pastikan `config.yaml` berisi:

   ```yaml
   server:
     publicUrl: https://track.perusahaan-anda.co.id
     trustedProxies: ["172.16.0.0/12"]
   security:
     secureCookies: true
   ```

   (Wizard dengan `-behind-proxy` sudah mengisi rentang jaringan privat ini.)
3. Arahkan DNS domain ke alamat IP server, lalu jalankan dengan berkas tambahan Caddy:

   ```sh
   docker compose -f compose.yaml -f deploy/caddy/compose.caddy.yaml up -d
   ```

4. Buka `https://track.perusahaan-anda.co.id`. Caddy mengambil sertifikat secara otomatis.

### Pilihan B: nginx di host

Berkas `deploy/nginx/trackcore.conf` berisi pengalihan HTTP ke HTTPS, TLS 1.2/1.3, HSTS, pengaturan *upgrade* WebSocket untuk `/ws/` dan `/api/socket` (batas waktu baca 1 jam), tanpa *buffering* untuk unduhan besar, serta pemblokiran `/metrics`.

**Langkah-langkah:**

1. Salin berkas ke `/etc/nginx/conf.d/trackcore.conf` dan ganti `track.example.com` dengan domain Anda.
2. Ambil sertifikat, misalnya dengan `certbot --nginx -d track.perusahaan-anda.co.id`.
3. Di `.env`, isi `TRACKCORE_HTTP_BIND=127.0.0.1`, lalu jalankan ulang `docker compose up -d`.
4. Di `config.yaml`, isi `server.publicUrl` dengan alamat HTTPS, `server.trustedProxies: ["127.0.0.1/32"]` dan `security.secureCookies: true`, lalu jalankan ulang TrackCore.
5. Uji konfigurasi dengan `nginx -t`, lalu muat ulang nginx.

> **Catatan:** Untuk instalasi kecil, TrackCore juga dapat melayani HTTPS sendiri dengan `server.tlsCertFile` dan `server.tlsKeyFile`. Memakai *reverse proxy* tetap lebih disarankan.

### Memeriksa HTTPS

```sh
curl -sI https://track.perusahaan-anda.co.id | grep -i strict-transport   # header HSTS ada
websocat wss://track.perusahaan-anda.co.id/ws/v1/tracking                # 401 tanpa sesi = WebSocket sampai ke aplikasi
```

## Membuka port alat GPS

Setiap protokol alat GPS mendengarkan di port TCP dan/atau UDP-nya sendiri (lihat [Lampiran A](lampiran-a-protokol.md) untuk daftar protokol). Agar alat dapat terhubung, port itu harus terbuka di tiga tempat: konfigurasi TrackCore, pemetaan port container, dan firewall.

### Langkah-langkah: mengaktifkan protokol baru

1. Di `config.yaml`, aktifkan protokolnya, misalnya:

   ```yaml
   protocols:
     teltonika:
       enabled: true
       port: 5027
       transports: [tcp, udp]
   ```

   Pemuat konfigurasi menolak port yang bentrok dengan port web atau protokol lain.
2. Di `compose.yaml`, pada bagian `trackcore` → `ports`, tambahkan `"5027:5027/tcp"` dan/atau `"5027:5027/udp"` persis sesuai transport protokol tersebut.
3. Buka port dan transport yang sama di firewall server (dan firewall jaringan/penyedia cloud bila ada).
4. Jalankan `docker compose up -d`. Perubahan listener memerlukan start ulang container.
5. Buka **Admin → Protokol & port** untuk melihat pemetaan yang benar-benar berlaku ([Bab 19](19-administrasi-server.md#protokol--port)).
6. Uji dari luar: `nc -vz track.perusahaan-anda.co.id 5027` harus berhasil.
7. Arahkan alat GPS ke alamat server dan port tersebut, lalu daftarkan alatnya ([Bab 03](03-perangkat-gps.md)).

> **Perhatian:** Mengubah port protokol dari halaman **Protokol & port** di UI memang langsung memindahkan listener, tetapi **tidak** mengubah pemetaan port container. Perbarui juga `compose.yaml` dan firewall, lalu jalankan `docker compose up -d`.

> **Catatan:** Bila host *reverse proxy* harus memegang port alat, contoh `deploy/nginx/stream.conf` meneruskan TCP/UDP apa adanya (modul *stream* nginx). Akibatnya, TrackCore melihat alamat proksi sebagai alamat pengirim, sehingga halaman inspeksi paket dan batas koneksi per IP menampilkan alamat proksi. Identifikasi alat tetap berdasarkan IMEI/ID alat, bukan alamat IP.

Untuk protokol yang mendukung TLS di sisi alat, aktifkan `protocols.<id>.tls: true` dan isi `gateway.tlsCertFile`/`gateway.tlsKeyFile`.

## Cadangan pertama

TrackCore membuat cadangan basis data terenkripsi (AES-256-GCM, kunci diturunkan dari frasa sandi cadangan). Konfigurasi hasil wizard sudah menjadwalkan cadangan **setiap 24 jam** dan menyimpan **7** berkas terbaru. Tetap buat satu cadangan manual segera setelah instalasi untuk memastikan semuanya berfungsi.

### Langkah-langkah: membuat dan menyalin cadangan pertama

1. Masuk sebagai Administrator server, buka **Admin → Cadangan**.
2. Klik **Buat cadangan**. Setelah selesai, berkas bernama seperti `trackcore-20261127T020000Z.tcbk` muncul di tabel (detail di [Bab 19](19-administrasi-server.md#cadangan)).
3. Salin cadangan ke luar server, misalnya:

   ```sh
   docker compose cp trackcore:/var/lib/trackcore/backups ./offsite/
   sha256sum -c ./offsite/backups/*.sha256
   ```

   Perintah kedua memverifikasi bahwa salinan identik dengan aslinya.
4. Simpan salinan di lokasi lain (penyimpanan objek, kantor lain). Simpan **frasa sandi cadangan** di tempat yang terpisah dari berkasnya.
5. Cadangkan juga `config.yaml` dan `.env` ke penyimpanan rahasia Anda.

> **Perhatian:** Bila halaman menampilkan **Cadangan belum dikonfigurasi: atur backup.passphrase di konfigurasi server.**, berarti frasa sandi cadangan belum diatur. Cadangan selalu ditolak tanpa frasa sandi.

Cadangan basis data **tidak** mencakup berkas media dan berkas konfigurasi. Cara mencadangkan media, menjadwalkan cadangan dan latihan pemulihan dijelaskan di [Bab 21](21-operasional.md).

## Daftar periksa pasca-instalasi

### Pemeriksaan teknis

| Pemeriksaan | Perintah / hasil yang diharapkan |
|---|---|
| Proses hidup (*liveness*) | `curl -fsS http://127.0.0.1:8082/healthz` → 200 |
| Siap melayani (*readiness*) | `curl -fsS http://127.0.0.1:8082/readyz` → 200 (basis data, migrasi, listener) |
| Basis data tertutup | `nc -vz <host> 5432` dari luar **gagal** |
| Port alat terbuka | `nc -vz <host> 5023` dari luar berhasil |
| Metrik | `/metrics` dapat diambil dari jaringan pemantauan saja, idealnya dengan `metrics.token` dan/atau `metrics.allowedCidrs` ([Bab 21](21-operasional.md#pemantauan)) |
| Cadangan | **Admin → Cadangan → Buat cadangan** berhasil |

### Pengerasan keamanan

- [ ] `.env` berhak akses 0600, dimiliki pengguna *deploy*, tidak masuk ke sistem kontrol versi dan tidak ikut dalam konteks *build* Docker.
- [ ] Frasa sandi cadangan tersimpan di luar server (pengelola kata sandi/brankas).
- [ ] `security.secureCookies: true` dan HTTPS terpasang.
- [ ] `security.registration: false`, kecuali pendaftaran mandiri memang diinginkan.
- [ ] Hanya port alat yang dibutuhkan yang diterbitkan.
- [ ] `/metrics` hanya dapat dijangkau dari jaringan pemantauan (tanpa pengaturan, endpoint ini terbuka; atur `metrics.token` dan/atau `metrics.allowedCidrs`, lihat [Bab 21](21-operasional.md#melindungi-metrics)).
- [ ] `egress.allowPrivate: false`, kecuali penerusan data harus menjangkau server internal (lebih baik gunakan `egress.allowHosts`).

### Pengaturan awal aplikasi

- [ ] Autentikasi dua faktor aktif untuk akun Administrator server.
- [ ] Bahasa dan zona waktu bawaan diatur di **Admin → Pengaturan server** (misalnya `id` dan `Asia/Jakarta`) — lihat [Bab 19](19-administrasi-server.md#pengaturan-server).
- [ ] Akun administrator tenant dan pengguna dibuat ([Bab 18](18-pengguna-izin-tenant.md)).
- [ ] Alat GPS pertama terdaftar dan tampil **Online** ([Bab 03](03-perangkat-gps.md)).
- [ ] Cadangan pertama sudah disalin ke luar server.

## Ringkasan

- TrackCore dipasang sebagai dua container: `trackcore` dan `db` (PostgreSQL + PostGIS); basis data tidak pernah dibuka ke luar.
- `scripts/setup` membuat `config.yaml` (tanpa rahasia) dan `.env` (rahasia, 0600) termasuk token penyiapan dan frasa sandi cadangan.
- Administrator pertama dibuat di halaman **Siapkan TrackCore** dengan token sekali pakai.
- HTTPS dipasang dengan Caddy atau nginx; port alat GPS diterbitkan langsung dan harus cocok antara `config.yaml`, `compose.yaml` dan firewall.
- Buat dan salin cadangan pertama ke luar server, dan simpan frasa sandinya secara terpisah.

## Lihat juga

- [Bab 19 — Administrasi server](19-administrasi-server.md)
- [Bab 21 — Operasional](21-operasional.md)
- [Lampiran A — Protokol](lampiran-a-protokol.md)
- [Lampiran D — Referensi singkat konfigurasi](lampiran-d-konfigurasi.md)
