# Lampiran D — Referensi singkat konfigurasi

Lampiran ini merangkum kunci-kunci terpenting di berkas `config.yaml`, variabel lingkungan di `.env`/`compose.yaml`, dan pengaturan mana saja yang dapat diubah administrator langsung dari antarmuka web saat server berjalan. Referensi lengkap setiap kunci (dengan komentar dan nilai bawaan) ada di berkas `config/config.example.yaml` di dalam paket TrackCore; lampiran ini hanya memuat yang paling sering dibutuhkan administrator.

> **Hak akses:** Berkas konfigurasi hanya dapat diubah oleh administrator sistem yang memiliki akses ke server. Pengaturan di antarmuka web (bagian terakhir lampiran ini) memerlukan **Administrator server**.

## Aturan umum

- **Parsing ketat.** Kunci yang tidak dikenal (misalnya salah ketik) ditolak saat start, dan server tidak mau berjalan dengan konfigurasi yang tidak valid. Pesan galat menyebutkan semua masalah sekaligus (`invalid configuration: ...`).
- **Nilai bawaan.** Kunci yang tidak ditulis memakai nilai bawaan. Nilai di tabel di bawah adalah bawaan program, kecuali disebut lain.
- **Durasi** ditulis seperti `30s`, `15m`, `24h`, atau bilangan bulat (detik). Contoh: `744h` = 31 hari.
- **Satuan** selalu metrik SI: kecepatan dalam **m/detik** (1 m/detik = 3,6 km/j), jarak dalam **meter**.
- **Rahasia** (kata sandi, token, kunci API) tidak pernah ditulis langsung di berkas produksi. Setiap rahasia ditulis sebagai rujukan dengan tepat satu dari:

  ```yaml
  password:
    env: TRACKCORE_SMTP_PASSWORD     # dibaca dari variabel lingkungan
  # atau
  password:
    file: /run/secrets/smtp_password # dibaca dari berkas (baris baru di akhir dibuang)
  # atau (hanya untuk pengembangan)
  password:
    value: "..."
  ```

- **Setiap rahasia bawaan sudah merujuk variabel standarnya.** Tanpa blok apa pun di `config.yaml`, program membaca rahasia dari variabel `TRACKCORE_*` yang sama dengan `config/config.example.yaml` (daftar di [Variabel rahasia standar](#variabel-rahasia-standar)), dan basis data dari `TRACKCORE_DATABASE_URL` (`database.dsnEnv`). Jadi cukup isi variabelnya di `.env` lalu jalankan ulang; variabel yang kosong atau tidak ada berarti rahasia itu tidak diatur. Blok yang Anda tulis di `config.yaml` **menggantikan** rujukan bawaan seluruhnya: `file: /run/secrets/...` membaca berkas (variabel bawaan diabaikan), nama variabel lain dapat dipakai dengan `env: NAMA_LAIN`, dan `{}` mematikan rujukan bawaan. Pengecualian: kunci API asisten AI ditulis per penyedia (`assistant.providers[].apiKey`), sehingga penyedianya tetap harus didaftarkan di `config.yaml` ([Bab 23](23-asisten-ai.md)).
- Perubahan `config.yaml` berlaku setelah TrackCore dijalankan ulang (`docker compose restart trackcore`).
- Periksa konfigurasi sebelum menjalankan ulang dengan `trackcore config-check -config <berkas>`; perintah ini menampilkan konfigurasi efektif dengan rahasia disamarkan.

## server — server web

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `server.host` | `0.0.0.0` | Alamat yang didengarkan server web/API. |
| `server.port` | `8082` | Port web/API (sama dengan Traccar). Pada instalasi compose nilai ini ditimpa `TRACKCORE_SERVER_PORT=8082`; port yang terlihat dari luar diatur dengan `TRACKCORE_HTTP_PORT`. |
| `server.publicUrl` | kosong | Alamat publik, misalnya `https://track.perusahaan-anda.co.id`. Dipakai untuk tautan di email, SSO (OIDC) dan tautan berbagi. |
| `server.dataDir` | `./data` | Folder berkas kerja (laporan, berkas `setup-token`). Wizard mengisi `/var/lib/trackcore`. |
| `server.shutdownTimeout` | `20s` | Waktu maksimum untuk menyelesaikan pekerjaan saat berhenti. |
| `server.maxBodyBytes` | `2097152` (2 MB) | Batas ukuran permintaan (unggahan media punya batas sendiri). |
| `server.tlsCertFile`, `server.tlsKeyFile` | kosong | Melayani HTTPS langsung. Lebih disarankan memakai *reverse proxy* ([Bab 01](01-instalasi.md#langkah-6--pasang-https-tls-di-depan-trackcore)). |
| `server.trustedProxies` | `[]` | Alamat/rentang proksi yang header `X-Forwarded-For`-nya dipercaya, misalnya `["172.16.0.0/12"]` untuk Caddy di compose atau `["127.0.0.1/32"]` untuk nginx di host. |
| `server.enableTraccarApi` | `true` | Menyediakan API kompatibel Traccar (`/api`, `/api/socket`) untuk aplikasi Traccar Manager/Client ([Bab 20](20-migrasi-traccar.md)). |

## database — basis data

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `database.driver` | `postgres` | Hanya PostgreSQL/PostGIS yang didukung. |
| `database.dsnEnv` | `TRACKCORE_DATABASE_URL` | Nama variabel lingkungan berisi alamat koneksi peran aplikasi (pemisahan tenant dipaksakan basis data). |
| `database.migrateDsnEnv` | `TRACKCORE_MIGRATE_DATABASE_URL` | Nama variabel berisi alamat koneksi peran pemilik skema, untuk migrasi dan cadangan. |
| `database.dsnFile`, `database.migrateDsnFile` | kosong | Alternatif: baca alamat koneksi dari berkas (Docker secret). |
| `database.runtimeRole` | kosong | Nama peran aplikasi (wizard: `trackcore_app`) yang diberi hak baca-tulis setelah migrasi. |
| `database.maxConns` / `minConns` | `30` / `2` | Ukuran *pool* koneksi. |
| `database.statementTimeout` | `60s` | Batas waktu satu perintah SQL. |
| `database.autoMigrate` | `true` | Menerapkan migrasi skema otomatis saat start. |

## tracking — pelacakan

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `tracking.retentionDays` | `30` | Lama penyimpanan posisi dalam hari (`0` = selamanya). Lihat [Bab 21](21-operasional.md#retensi-data). |
| `tracking.offlineTimeout` | `10m` | Tanpa data selama ini, perangkat dianggap **Offline**. |
| `tracking.inactiveTimeout` | `168h` | Ambang peristiwa perangkat tidak aktif (7 hari). |
| `tracking.wsBatchInterval` | `250ms` | Interval pengelompokan pembaruan peta langsung ke peramban. |
| `tracking.maxQueryRange` | `744h` | Rentang maksimum satu kueri riwayat posisi (31 hari). |
| `tracking.registerUnknown` | `false` | Bila `true`, alat tak dikenal didaftarkan otomatis ke tenant `tracking.defaultTenant`. |
| `tracking.defaultTenant` | kosong | UUID tenant untuk pendaftaran otomatis di atas. |
| `tracking.registerUnknownRegex` | `\w{3,15}` | Hanya identitas yang **seluruhnya** cocok dengan pola ini yang didaftarkan otomatis (sama dengan Traccar). Mencegah data sampah dari port yang terbuka menjadi alat baru. Sintaks RE2. |
| `tracking.registerUnknownCategory` | kosong | Kategori ikon untuk alat yang didaftarkan otomatis (misalnya `truck`). |
| `tracking.registerUnknownGroup` | kosong | Grup untuk alat yang didaftarkan otomatis: UUID grup atau ID angka dari Traccar (dipertahankan saat impor). Grup yang tidak ditemukan diabaikan dengan peringatan di log. |
| `tracking.invalidFixPolicy` | `store` | Perlakuan posisi tanpa *fix* GPS valid: `store` (simpan), `reject` (tolak), `useLast` (pakai posisi terakhir). |
| `tracking.useDeviceOdometer` | `false` | Pakai odometer dari alat. |
| `tracking.ignitionHours` | `true` | Hitung jam mesin dari status kunci kontak. |

## protocols dan gateway — alat GPS

Setiap protokol diaktifkan di bawah `protocols.<id>`. Semua protokol mati secara bawaan; wizard mengaktifkan yang Anda pilih.

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `protocols.<id>.enabled` | `false` | Aktifkan listener protokol. |
| `protocols.<id>.port` | sesuai protokol | Contoh: `gt06` 5023, `teltonika` 5027, `osmand` 5055. Tidak boleh bentrok dengan `server.port` atau protokol lain. |
| `protocols.<id>.transports` | bawaan adaptor | `tcp`, `udp`, `http`. Contoh Teltonika: `[tcp, udp]`. |
| `protocols.<id>.host` | (ikut `server.host`) | Alamat dengar khusus protokol ini. |
| `protocols.<id>.tls` | `false` | TLS di sisi alat (memakai `gateway.tlsCertFile`/`tlsKeyFile`). |
| `protocols.<id>.timeout` | `10m` | Batas waktu diam per protokol. |
| `protocols.<id>.options` | `{}` | Opsi khusus protokol (misalnya zona waktu). Opsi `captureMask` menyamarkan identitas di tangkapan paket, `captureDisabled` mematikan tangkapan paket untuk protokol itu. |
| `gateway.maxConnections` | `20000` | Total koneksi alat maksimum. |
| `gateway.maxConnectionsPerIp` | `200` | Koneksi maksimum per alamat IP. |
| `gateway.idleTimeout` | `10m` | Koneksi tanpa data ditutup setelah ini. |
| `gateway.identifyTimeout` | `2m` | Koneksi harus mengidentifikasi alatnya dalam waktu ini. |
| `gateway.frameTimeout` | `2m` | Koneksi TCP yang macet pada paket tidak lengkap (misalnya karena data rusak) ditutup agar alat menyambung ulang dan mengirim ulang datanya. Baru berlaku setelah paket tertahan minimal 3 kiriman dan 64 byte. `0s` = nonaktif. |
| `gateway.ingestWorkers` / `ingestQueue` | `8` / `10000` | Jumlah pekerja dan panjang antrean pemrosesan data masuk. |
| `gateway.unknownRateLimit` | `1` | Frame per detik untuk identitas tak dikenal. |
| `gateway.quarantineAfter` / `quarantineDuration` | `20` / `15m` | Identitas tak dikenal dikarantina setelah 20 percobaan selama 15 menit. |
| `gateway.capturePackets` | `true` | Aktifkan inspeksi paket (terbatas dan disamarkan). |
| `gateway.captureRetention` / `captureMaxBytes` | `24h` / `1024` | Lama simpan dan ukuran maksimum per paket tertangkap. |

Pastikan setiap port yang diaktifkan juga diterbitkan di `compose.yaml` dan dibuka di firewall ([Bab 01](01-instalasi.md#membuka-port-alat-gps)).

## filter — penyaringan posisi

Kelompok `filter.*` mengikuti filter Traccar. Yang paling sering diubah:

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `filter.enable` | `true` | Aktifkan penyaringan. |
| `filter.zero` | `true` | Buang posisi berkoordinat 0,0. |
| `filter.duplicate` | `true` | Buang posisi duplikat. |
| `filter.future` | `24h` | Buang posisi bertanggal lebih dari 24 jam di masa depan. |
| `filter.invalid` | `false` | Buang posisi tanpa *fix* valid. |
| `filter.distance` / `filter.maxSpeed` | `0` (mati) | Jarak minimum (meter) / kecepatan maksimum (m/detik). |

## events dan trips — peristiwa dan perjalanan

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `events.motionSpeedThreshold` | `0.5` | Ambang kecepatan "bergerak" (m/detik ≈ 1,8 km/j). |
| `events.defaultSpeedLimit` | `0` (mati) | Batas kecepatan bawaan untuk peristiwa kelebihan kecepatan (m/detik). |
| `events.overspeedMinDuration` | `0s` | Durasi minimum kelebihan kecepatan sebelum peristiwa dibuat. |
| `events.geofenceHysteresis` | `20` | Toleransi (meter) masuk/keluar geofence. |
| `events.fuelDropThreshold` / `fuelIncreaseThreshold` | `5` / `5` | Ambang peristiwa penurunan/penambahan bahan bakar. |
| `events.statusEnable` | `false` | Buat peristiwa perangkat Online/Offline/Tidak diketahui. |
| `trips.newLogic` | `true` | Logika perjalanan baru Traccar (`report.trip.newLogic`). `false` = logika lama. |
| `trips.minDistance` / `minDuration` | `200` / `180s` | Logika baru: kendaraan dianggap berhenti bila tidak berpindah lebih dari 200 m selama 3 menit; perjalanan mulai bila menjauh lebih dari 200 m. |
| `trips.stopGap` | `1h` | Logika baru: celah data lebih lama dari ini memotong perjalanan. |
| `trips.speedThreshold` | `0.5` | Ambang kecepatan "bergerak" untuk perjalanan (m/detik). |
| `trips.minimalTripDuration` / `minimalTripDistance` | `5m` / `500` | Hanya logika lama (`trips.newLogic: false`): durasi dan jarak (meter) minimum sebuah perjalanan. |
| `trips.minimalParkingDuration` / `minimalNoDataDuration` | `5m` / `60m` | Hanya logika lama: durasi minimum sebuah berhenti / celah tanpa data yang mengakhiri perjalanan. |
| `trips.useIgnition` | `false` | Tentukan perjalanan dari kunci kontak. |

Penjelasan peristiwa ada di [Lampiran B](lampiran-b-event-alarm.md) dan perjalanan di [Bab 07](07-perjalanan-berhenti.md).

## logging — log

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `logging.level` | `info` | `debug`, `info`, `warn`, `error`. |
| `logging.format` | `json` | `json` (satu objek per baris) atau `text`. Rahasia selalu disamarkan. |

## metrics — endpoint Prometheus

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `metrics.token` | `env: TRACKCORE_METRICS_TOKEN` | Token *bearer* opsional untuk `GET /metrics` (`Authorization: Bearer <token>`). Variabel kosong/tidak ada = tanpa token, endpoint terbuka. Salah/tidak ada token → 401. Cukup isi `TRACKCORE_METRICS_TOKEN` di `.env`; blok `metrics` di `config.yaml` hanya perlu untuk `allowedCidrs` atau sumber token lain. |
| `metrics.allowedCidrs` | `[]` | Daftar CIDR atau alamat IP yang boleh mengambil metrik, misalnya `["10.0.0.0/8", "127.0.0.1"]`. Kosong = semua alamat. Alamat klien mengikuti `server.trustedProxies`. Di luar daftar → 403. Bila token dan daftar diisi, keduanya wajib terpenuhi. |

## security — keamanan

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `security.sessionTtl` / `sessionIdle` | `720h` / `168h` | Umur maksimum sesi (30 hari) / sesi diam (7 hari). |
| `security.secureCookies` | `true` | Cookie hanya dikirim lewat HTTPS. Matikan hanya untuk uji coba HTTP lokal. |
| `security.loginMaxAttempts` / `loginLockout` | `10` / `15m` | Percobaan masuk gagal sebelum dikunci, dan lamanya. |
| `security.passwordMinLength` | `10` | Panjang minimum kata sandi (tidak boleh di bawah 8). |
| `security.tokenMaxTtl` | `8760h` | Umur maksimum token API (1 tahun). |
| `security.resetTokenTtl` | `1h` | Masa berlaku tautan atur ulang kata sandi. |
| `security.registration` | `false` | Pendaftaran mandiri pengguna. |
| `security.registrationTenant` | kosong | Tenant (ID atau nama) penerima pengguna yang mendaftar sendiri. |
| `security.setupToken` | `env: TRACKCORE_SETUP_TOKEN` | Token sekali pakai untuk administrator pertama. Bila variabelnya kosong, token acak ditulis ke `<dataDir>/setup-token`. Nilai token tidak pernah dicatat di log. |
| `security.allowedOrigins` | `[]` | Origin tambahan untuk CORS/WebSocket (bawaan hanya `publicUrl`). |
| `security.totpEnforce` | `false` | Wajibkan autentikasi dua faktor. |

Kelompok `oidc.*` (bawaan mati) mengatur masuk lewat SSO: `oidc.enabled`, `issuer`, `clientId`, `clientSecret` (rujukan rahasia), `redirectUrl`, `force` (matikan masuk dengan kata sandi), `autoRegister`, `adminGroup`, `defaultTenant`.

## notifications — notifikasi

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `notifications.channels` | `[web, mail, sms, telegram, webhook, push]` | Saluran yang tersedia. |
| `notifications.maxAttempts` | `8` | Jumlah percobaan kirim sebelum gagal. |
| `notifications.defaultLanguage` | `en` | Bahasa bawaan isi notifikasi: `en` atau `id`. |
| `notifications.smtp.*` | port `587`, `startTls: true` | Server email: `host`, `port`, `username`, `password` (rahasia), `from`, `fromName`, `startTls`, `tls`. |
| `notifications.telegram.*` | `apiUrl: https://api.telegram.org` | `token` (rahasia), `chatId`, `sendLocation`. |
| `notifications.sms.*` | `method: POST` | *Gateway* SMS HTTP: `url`, `authorization` (rahasia), `template`, `contentType`. |
| `notifications.webPush.*` | kosong | Kunci VAPID untuk notifikasi push peramban. |
| `notifications.webhook.signingSecret` | `env: TRACKCORE_WEBHOOK_SIGNING_SECRET` | Rahasia penanda tangan webhook. |

Saluran tambahan (Pushover, Firebase, WhatsApp, relay push Traccar, SMS AWS) diatur dari **Admin → Pengaturan server**, bukan dari berkas ini. Lihat [Bab 10](10-notifikasi.md).

## map — peta

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `map.defaultLatitude` / `defaultLongitude` | `-6.2` / `106.8167` | Titik tengah peta awal (Jakarta). Wizard mengisi Tangerang Selatan (`-6.2886`, `106.7179`). |
| `map.defaultZoom` | `11` | Tingkat zoom awal (wizard: `12`). |
| `map.tileUrl` | `https://tile.openstreetmap.org/{z}/{x}/{y}.png` | Templat ubin raster. |
| `map.styleUrl` | kosong | URL gaya peta vektor (opsional). |
| `map.attribution` | `© OpenStreetMap contributors` | Teks atribusi peta. |
| `map.defaultBasemap` | `osm` | ID peta dasar yang dipakai pengguna yang belum memilih gaya peta. |
| `map.basemaps` | katalog bawaan (9 peta) | Daftar peta dasar yang dapat dipilih pengguna. `[]` menghapus katalog (situs tanpa internet; pakai `map.tileUrl` lokal). |
| `map.clustering` | `true` | Kelompokkan penanda kendaraan yang berdekatan di peta langsung (pengaturan server `map.clustering` menimpa). |

Katalog `map.basemaps` bawaan berisi sembilan peta tanpa kunci API: `osm` (Standard), `voyager` (Classic), `positron` (Light), `dark` (Dark), `liberty` (Liberty 3D), `bright` (Bright), `vivid` (Vivid navigation), `satellite` (Satellite) dan `topo` (Topographic). Setiap entri berisi `id`, `name`, `type` (`raster` = templat XYZ, `vector` = URL gaya MapLibre), `url`, `attribution`, `maxZoom`, serta opsional `dark`, `preview`, `origins` dan `disabled`. Origin setiap peta otomatis ditambahkan ke kebijakan keamanan konten (CSP) antarmuka.

- Hapus kunci `basemaps` dari berkas untuk memakai katalog bawaan.
- Untuk lokasi yang sepenuhnya offline, isi `basemaps: []` atau tandai entri dengan `disabled: true`, lalu arahkan ke server ubin lokal ([Bab 21](21-operasional.md#operasi-offline-dan-tanpa-internet)).
- Cara pengguna memilih peta dijelaskan di [Bab 05](05-gaya-peta-ikon.md).

Contoh menambah peta dasar dari server ubin lokal:

```yaml
map:
  defaultBasemap: lokal
  basemaps:
    - {id: lokal, name: Peta Kantor, type: raster, url: "http://tiles.lan/{z}/{x}/{y}.png", attribution: "© OpenStreetMap contributors", maxZoom: 19}
```

## Layanan eksternal opsional

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `geocoder.enabled` | `false` | Pencarian alamat dari koordinat. Penyedia (`provider`): `nominatim` (bawaan), `google`, `opencage`, `locationiq`, `custom`; `rateLimit` 1 permintaan/detik; *cache* 30 hari. |
| `geolocation.enabled` | `false` | Posisi dari BTS/Wi-Fi (LBS). |
| `mapMatching.enabled` | `false` | Pencocokan jalur ke jalan (OSRM). |
| `egress.allowPrivate` | `false` | Izinkan penerusan data/webhook ke alamat jaringan privat. Lebih aman memakai `egress.allowHosts`. |
| `egress.timeout` | `10s` | Batas waktu koneksi keluar. |

Kegagalan layanan-layanan ini tidak menghentikan pelacakan ([Bab 21](21-operasional.md#operasi-offline-dan-tanpa-internet)).

## commands, media, reports — perintah, media, laporan

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `commands.riskyRequireApproval` | `true` | Perintah berisiko (misalnya mematikan mesin) memerlukan persetujuan pengguna kedua ([Bab 11](11-perintah.md)). |
| `commands.safeMaxSpeed` | `1.5` | Perintah berisiko hanya boleh bila kendaraan praktis berhenti (m/detik ≈ 5,4 km/j). |
| `commands.queueExpiry` | `24h` | Perintah dalam antrean kedaluwarsa setelah ini. |
| `media.storage` | `local` | `local` atau `s3`. |
| `media.path` | `./data/media` | Folder media lokal (wizard: `/var/lib/trackcore/media`). |
| `media.maxFileBytes` | 20 MB | Ukuran maksimum satu berkas media. |
| `media.tenantQuotaBytes` | 5 GB | Kuota media per tenant (`0` = tanpa batas). |
| `media.retentionDays` | `90` | Lama simpan media (`0` = selamanya). |
| `reports.maxRange` | `2232h` | Rentang maksimum laporan (93 hari). |
| `reports.syncRowLimit` | `20000` | Laporan yang lebih besar harus dibuat sebagai laporan latar belakang ([Bab 15](15-laporan.md)). |
| `reports.fileRetention` | `168h` | Berkas laporan yang dihasilkan dihapus setelah 7 hari. |

## backup — cadangan

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `backup.path` | `./data/backups` | Folder cadangan (wizard: `/var/lib/trackcore/backups`). |
| `backup.passphrase` | `env: TRACKCORE_BACKUP_PASSPHRASE` | Frasa sandi enkripsi. Tanpa ini cadangan ditolak. |
| `backup.schedule` | `0s` (tidak terjadwal) | Interval cadangan otomatis, misalnya `24h`. Wizard mengisi `24h`. |
| `backup.keep` | `7` | Jumlah cadangan terbaru yang disimpan setelah cadangan terjadwal (`0` = simpan semua). |
| `backup.pgDumpPath`, `pgRestorePath`, `psqlPath` | `pg_dump`, `pg_restore`, `psql` | Lokasi alat PostgreSQL (sudah tersedia di image TrackCore). |

## sharing — berbagi lokasi

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `sharing.enabled` | `true` | Aktifkan tautan berbagi lokasi ([Bab 17](17-berbagi-penerusan-media.md)). |
| `sharing.defaultTtl` / `maxTtl` | `24h` / `720h` | Masa berlaku bawaan / maksimum tautan (30 hari). |
| `sharing.rateLimit` | `2` | Permintaan per detik per IP ke tautan publik. |

## assistant — asisten AI (bawaan mati)

| Kunci | Bawaan | Keterangan |
|---|---|---|
| `assistant.enabled` | `false` | Asisten AI di dalam aplikasi. **Bawaan mati.** Bila diaktifkan, pertanyaan pengguna dan data armada yang dibaca alat-alat asisten dikirim ke penyedia model yang dipilih. |
| `assistant.defaultProvider` | `claude` | ID penyedia bawaan. |
| `assistant.providers` | (contoh: `claude`, `openai`, `local`) | Daftar penyedia: `type` `anthropic` atau `openai` (semua *endpoint* kompatibel OpenAI, termasuk Ollama lokal), `model`, `baseUrl`, `apiKey` (rujukan rahasia, misalnya `env: ANTHROPIC_API_KEY`), `maxTokens`, `effort`. |
| `assistant.requestsPerMinute` | `6` | Batas permintaan per pengguna per menit. |
| `assistant.retentionDays` | `90` | Lama simpan percakapan (`0` = simpan). |

Bila asisten diaktifkan, daftar penyedia tidak boleh kosong. Penyedia `local` (Ollama di jaringan sendiri) tidak mengirim data ke luar jaringan. Detail di [Bab 23](23-asisten-ai.md).

## modules — modul

```yaml
modules: {}            # bawaan: tidak ada yang dikunci
# contoh: modules: {forwarding: false}
```

Kunci `modules` **mengunci** modul opsional pada keadaan aktif/nonaktif. Modul yang dikunci di sini tidak dapat diubah dari halaman **Admin → Modul** (tampil **Dikunci oleh konfigurasi**). Modul wajib tidak dapat dinonaktifkan. Lihat [Bab 19](19-administrasi-server.md#modul).

Kelompok lain yang jarang diubah — `outbox.*` (antrean tahan lama: pekerja, percobaan ulang, retensi 72 jam), `coordinates.*`, `location.*` — dijelaskan di `config/config.example.yaml`.

## Variabel lingkungan

### Berkas `.env` dan `compose.yaml`

| Variabel | Keterangan |
|---|---|
| `TRACKCORE_PUBLIC_URL` | Alamat publik; menimpa `server.publicUrl`. |
| `TRACKCORE_HTTP_PORT` | Port web yang diterbitkan di host (bawaan 8082). |
| `TRACKCORE_HTTP_BIND` | Alamat host untuk port web: `0.0.0.0` (semua antarmuka) atau `127.0.0.1` (hanya lokal, di belakang *reverse proxy*). |
| `POSTGRES_PASSWORD` | Kata sandi superuser PostgreSQL di container `db`. |
| `TRACKCORE_DB_OWNER_PASSWORD` | Kata sandi peran pemilik skema `trackcore_owner`. |
| `TRACKCORE_DB_APP_PASSWORD` | Kata sandi peran aplikasi `trackcore_app`. |
| `TRACKCORE_DATABASE_URL` | Alamat koneksi peran aplikasi (dirujuk `database.dsnEnv`). |
| `TRACKCORE_MIGRATE_DATABASE_URL` | Alamat koneksi peran pemilik (dirujuk `database.migrateDsnEnv`). |
| `TRACKCORE_SETUP_TOKEN` | Token sekali pakai untuk administrator pertama. |
| `TRACKCORE_METRICS_TOKEN` | Token *bearer* untuk `/metrics` (opsional, lihat `metrics.token`). |
| `TRACKCORE_SERVER_PORT` | Menimpa `server.port`. `compose.yaml` menyetelnya ke 8082 (port di dalam container); port di *host* diatur dengan `TRACKCORE_HTTP_PORT`. |
| `TRACKCORE_BACKUP_PASSPHRASE` | Frasa sandi cadangan. **Simpan juga di luar server.** |
| `TRACKCORE_DOMAIN`, `ACME_EMAIL` | Domain dan email untuk sertifikat otomatis Caddy. |
| `TRACKCORE_IMAGE` | Image container yang dipakai (bawaan `trackcore:local`); berguna saat upgrade/rollback. |
| `TRACKCORE_VERSION` | Label versi saat membangun image. |

Container `trackcore` selalu berjalan dengan `TZ=UTC`; tampilan waktu di layar mengikuti zona waktu pengguna.

### Variabel yang menimpa konfigurasi

Variabel berikut dibaca program setelah `config.yaml` dan menimpa nilainya: `TRACKCORE_SERVER_HOST`, `TRACKCORE_SERVER_PORT`, `TRACKCORE_DATA_DIR`, `TRACKCORE_PUBLIC_URL`, `TRACKCORE_LOG_LEVEL`, `TRACKCORE_SECURE_COOKIES` (`true`/`1`), ditambah variabel yang dinamai `database.dsnEnv` dan `database.migrateDsnEnv`.

### Variabel rahasia standar

Rahasia berikut dibaca langsung dari variabelnya tanpa blok di `config.yaml` (rujukan bawaan program, sama dengan `config/config.example.yaml`):

| Variabel | Kunci konfigurasi |
|---|---|
| `TRACKCORE_SETUP_TOKEN` | `security.setupToken` |
| `TRACKCORE_BACKUP_PASSPHRASE` | `backup.passphrase` |
| `TRACKCORE_METRICS_TOKEN` | `metrics.token` |
| `TRACKCORE_SMTP_PASSWORD` | `notifications.smtp.password` |
| `TRACKCORE_TELEGRAM_TOKEN` | `notifications.telegram.token` |
| `TRACKCORE_SMS_AUTHORIZATION` | `notifications.sms.authorization` |
| `TRACKCORE_VAPID_PRIVATE_KEY` | `notifications.webPush.vapidPrivateKey` |
| `TRACKCORE_WEBHOOK_SIGNING_SECRET` | `notifications.webhook.signingSecret` |
| `TRACKCORE_OIDC_CLIENT_SECRET` | `oidc.clientSecret` |
| `TRACKCORE_GEOCODER_KEY` | `geocoder.key` |
| `TRACKCORE_GEOLOCATION_KEY` | `geolocation.key` |
| `TRACKCORE_MAPMATCHING_KEY` | `mapMatching.key` |
| `TRACKCORE_S3_ACCESS_KEY`, `TRACKCORE_S3_SECRET_KEY` | `media.s3AccessKey`, `media.s3SecretKey` |

Rahasia saja tidak menyalakan fiturnya: kanal SMTP, misalnya, tetap memerlukan `notifications.smtp.host` dan pengirim di `config.yaml`; OIDC memerlukan `oidc.enabled`, `issuer` dan `clientId`.

`ANTHROPIC_API_KEY` dan `OPENAI_API_KEY` **bukan** rujukan bawaan: keduanya baru dipakai bila `config.yaml` berisi penyedia asisten dengan `apiKey: {env: ANTHROPIC_API_KEY}` (atau `OPENAI_API_KEY`), seperti contoh di [Bab 23](23-asisten-ai.md).

`compose.yaml` bawaan meneruskan semua variabel di atas (ditambah `TRACKCORE_LOG_LEVEL`) dari `.env` ke container `trackcore`; variabel yang kosong dianggap tidak diatur. Kata sandi superuser dan peran basis data sengaja tidak diteruskan.

> **Perhatian:** Setelah mengubah `.env`, jalankan `docker compose up -d` (bukan hanya `restart`) agar container dibuat ulang dengan variabel baru. Bila Anda memakai nama variabel sendiri (`env: NAMA_LAIN` di `config.yaml`), tambahkan juga ke bagian `environment:` layanan `trackcore` di `compose.yaml`.

## Pengaturan yang dapat diubah dari antarmuka saat berjalan

Sebagian pengaturan dapat diubah **tanpa mengedit berkas konfigurasi** dari menu **Admin**. Nilai yang disimpan di UI disimpan di basis data dan menimpa nilai bawaan yang berasal dari berkas konfigurasi; tombol **Gunakan bawaan** mengembalikannya ([Bab 19](19-administrasi-server.md#pengaturan-server)). Nilai ini ikut tersimpan di cadangan basis data.

| Kelompok (halaman **Pengaturan server**) | Kunci | Bawaan berasal dari |
|---|---|---|
| **Server** | `server.name` (nama server, bawaan "TrackCore"), `server.announcement` (pengumuman untuk semua pengguna), `server.readonly`, `server.deviceReadonly`, `server.limitCommands`, `server.disableReports` | nilai tetap |
| **Pendaftaran** | `registration` (pendaftaran mandiri), `registration.defaultRole` (`viewer`/`operator`/`manager`, bawaan `operator`), `registration.tenantId` | `security.registration`, `security.registrationTenant`, `oidc.defaultTenant` |
| **Batas** | `limits.deviceLimit` (bawaan -1 = tanpa batas) untuk akun baru; `limits.userLimit` (bawaan -1) untuk manajer baru. Berlaku untuk pendaftaran mandiri, akun OIDC baru, dan akun yang dibuat admin tanpa kuota eksplisit | nilai tetap |
| **Perangkat** | `device.defaultAttributes` — atribut bawaan semua perangkat | nilai tetap |
| **Peta** | `map.defaultLatitude`, `map.defaultLongitude`, `map.defaultZoom`, `map.styleUrl`, `map.tileUrl`, `map.attribution`, `map.layers` (daftar ID peta dasar yang ditawarkan, berurutan; yang pertama menjadi bawaan; kosong = semua peta dasar aktif), `map.clustering`, `map.overlayUrl`, `map.poiLayer` | `map.*` di berkas |
| **Pencarian alamat** | `geocoder.enabled`, `geocoder.provider`, `geocoder.url`, `geocoder.language`, `geocoder.onRequest` | `geocoder.*` di berkas |
| **Tampilan bawaan** | `ui.language` (bawaan `en`), `ui.timezone` (bawaan `UTC`), `ui.speedUnit`, `ui.distanceUnit`, `ui.volumeUnit`, `ui.coordinateFormat`, `ui.theme`, `ui.dateFormat`, `ui.hour12`, `ui.forceSettings` | nilai tetap |
| **Saluran notifikasi** | `notificator.types` dan pengaturan Pushover, Firebase, relay Traccar, WhatsApp, proksi Telegram, SMS AWS (`sms.aws.*`) | nilai tetap (kosong) |

Pengaturan lain yang dapat diubah dari menu **Admin**:

- **Protokol & port** — status aktif, port dan transport setiap protokol. Perubahan ini disimpan sebagai *override* dan menang atas berkas (kolom **Sumber** menampilkan **Diubah di sini**). Pemetaan port container tetap harus diubah di `compose.yaml`.
- **Modul** — aktif/nonaktif modul opsional, berlaku setelah start ulang; kecuali modul yang dikunci `modules:` di berkas.

Semua pengaturan lain (basis data, keamanan, cadangan, retensi, `map.basemaps`, `map.defaultBasemap`, asisten AI, dan sebagainya) hanya dapat diubah di `config.yaml` dan berlaku setelah start ulang.

## Lihat juga

- [Bab 01 — Instalasi & setup awal](01-instalasi.md)
- [Bab 19 — Administrasi server](19-administrasi-server.md)
- [Bab 21 — Operasional](21-operasional.md)
- [Lampiran C — Glosarium](lampiran-c-glosarium.md)
