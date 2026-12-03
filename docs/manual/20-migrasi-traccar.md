# Bab 20 — Migrasi dari Traccar & kompatibilitas

Di bab ini Anda akan belajar memindahkan sistem pelacakan dari **Traccar 6.17.0** ke TrackCore: mengonversi berkas `traccar.xml` menjadi konfigurasi TrackCore, mengimpor basis data Traccar (pengguna, perangkat, geofence, notifikasi, riwayat posisi, dan lainnya), memakai aplikasi **Traccar Manager** dan **Traccar Client** terhadap server TrackCore, memahami perbedaan dan 12 endpoint API yang tidak didukung, serta menjalankan rencana peralihan (*cut-over*) langkah demi langkah.

Bab ini ditujukan untuk **administrator sistem**. Perintah dijalankan di terminal server TrackCore.

> **Hak akses:** Alat konversi dan impor dijalankan dari baris perintah server oleh administrator sistem yang memegang kredensial pemilik basis data. Tidak ada menu di antarmuka web untuk migrasi.

## Gambaran migrasi

| Dari Traccar | Ke TrackCore | Alat |
|---|---|---|
| Berkas konfigurasi `traccar.xml` | Bagian-bagian `config.yaml` + laporan per kunci | `trackcore convert-config` |
| Basis data Traccar (PostgreSQL atau MySQL) | Tenant TrackCore beserta isinya | `trackcore import-traccar` |
| Alat GPS di kendaraan | Diarahkan ke server TrackCore (port sama dengan Traccar) | Pengaturan DNS / alat |
| Aplikasi Traccar Manager, Traccar Client, skrip yang memakai API Traccar | Tetap dipakai lewat API kompatibel `/api` dan `/api/socket` | Ganti alamat server |

Hasil pengujian yang tercatat saat manual ini ditulis (lihat `docs/RELEASE-GATE.md`):

- **107 dari 117** operasi API Traccar 6.17.0 didukung; **10** dijawab "tidak didukung" (daftarnya di bawah).
- Uji perbandingan langsung terhadap Traccar 6.17.0 asli: **0 perbedaan terbuka** (perbedaan yang tersisa sudah dinilai dapat diterima, misalnya selisih jarak tingkat sentimeter).
- Impor dari basis data Traccar asli di **PostgreSQL 18** dan **MySQL 8.4**: 0 perbedaan terbuka. Satu perbedaan yang diterima: perangkat hasil impor berstatus **Tidak diketahui** sampai alatnya mengirim data ke TrackCore.

> **Perhatian:** Protokol alat GPS di TrackCore baru diuji dengan contoh data resmi Traccar, **belum dengan alat fisik**. Selalu jalankan uji coba dengan beberapa unit nyata sebelum memindahkan seluruh armada (lihat [Rencana peralihan](#rencana-peralihan-langkah-demi-langkah)).

## Persiapan

Sebelum mulai, pastikan:

1. **Versi Traccar 6.17.0.** Pengimpor memeriksa bahwa catatan skema basis data Traccar (Liquibase) berakhir di `changelog-6.17.0`. Bila versi Anda lebih lama, perbarui Traccar ke 6.17.0 terlebih dahulu. Opsi `--allow-schema` melewati pemeriksaan ini, tetapi hasilnya tidak dijamin.
2. **TrackCore sudah terpasang** dan skema basis datanya mutakhir ([Bab 01](01-instalasi.md)). Pengimpor menolak berjalan bila versi skema basis data TrackCore tidak sama dengan versi program.
3. **Kredensial pemilik basis data TrackCore** tersedia di konfigurasi (`database.migrateDsnEnv`, bawaan variabel `TRACKCORE_MIGRATE_DATABASE_URL`). Pengimpor otomatis memakainya.
4. **Akses baca ke basis data Traccar** dari server TrackCore (port 5432 untuk PostgreSQL atau 3306 untuk MySQL terbuka di firewall). Pengimpor membuka basis data sumber dalam mode **hanya-baca**; pengguna basis data dengan hak `SELECT` sudah cukup, dan data Traccar tidak diubah.
5. **Masa simpan posisi.** Pengimpor **melewati posisi yang lebih tua** dari `tracking.retentionDays` (bawaan **30 hari**), karena posisi itu toh akan dihapus oleh tugas pembersihan. Bila Anda ingin membawa riwayat lebih panjang, naikkan nilainya (atau `0` = simpan selamanya) di `config.yaml` **sebelum** impor. Lihat `docs/runbooks/retention.md`.
6. **Zona waktu server Traccar.** Kolom waktu di basis data Traccar tidak menyimpan zona waktu. Ketahui zona waktu JVM server Traccar lama (misalnya `UTC` atau `Asia/Jakarta`) untuk opsi `--source-tz`.
7. **Cadangan.** Buat cadangan basis data Traccar dan TrackCore sebelum impor final ([Bab 21](21-operasional.md)).

## Mengonversi traccar.xml

Perintah `convert-config` membaca `traccar.xml` dan menghasilkan dua hal: potongan YAML untuk `config.yaml` TrackCore dan **laporan per kunci**. Setiap kunci di `traccar.xml` dilaporkan dengan satu status; tidak ada yang dibuang diam-diam.

### Langkah-langkah: mengonversi konfigurasi

1. Salin `traccar.xml` dari server lama (biasanya `/opt/traccar/conf/traccar.xml`) ke server TrackCore.
2. Jalankan:

   ```sh
   trackcore convert-config \
     -out trackcore-dari-traccar.yaml \
     -report laporan-konfigurasi.md \
     traccar.xml
   ```

3. Buka `laporan-konfigurasi.md` dan periksa setiap baris yang statusnya bukan `mapped`/`converted` (lihat tabel status di bawah).
4. Salin bagian yang relevan dari `trackcore-dari-traccar.yaml` ke `config.yaml` Anda (yang dibuat saat instalasi). Berkas hasil konversi **bukan** konfigurasi lengkap: misalnya alamat basis data TrackCore tidak ada di dalamnya.
5. Siapkan variabel lingkungan untuk rahasia yang tercantum di laporan (misalnya `TRACKCORE_SMTP_PASSWORD`). Nilai rahasia tidak pernah ditulis ke YAML.
6. Periksa konfigurasi dengan `trackcore config-check -config config.yaml`, lalu mulai ulang TrackCore.

Opsi perintah:

| Opsi | Keterangan |
|---|---|
| `-out <berkas>` | Tulis YAML ke berkas (bawaan: layar). |
| `-report <berkas>` | Tulis laporan ke berkas (bawaan: layar). |
| `-format md\|json` | Format laporan (bawaan `md`). |
| `-strict` | Gagal bila ada kunci berstatus `unsupported`, `unknown`, atau `invalid`. Berguna untuk pemeriksaan otomatis. |

Arti status di laporan:

| Status | Arti | Tindakan |
|---|---|---|
| `mapped` | Disalin ke kunci YAML yang sesuai. | Tidak ada. |
| `converted` | Disalin dengan konversi satuan (misalnya detik → durasi, knot → m/detik). | Periksa nilainya. |
| `secret` | Rahasia; di YAML diganti rujukan `{env: NAMA}`. | Isi variabel lingkungan tersebut. |
| `admin-setting` | Pengaturan server yang diubah saat berjalan. | Atur di **Admin → Pengaturan server** ([Bab 19](19-administrasi-server.md)). |
| `device-attribute` | Hanya didukung sebagai atribut perangkat/grup. | Atur di perangkat atau grup ([Bab 03](03-perangkat-gps.md)). |
| `import-source` | Menjelaskan basis data Traccar. | Pakai untuk `--source-dsn` pengimpor. |
| `unsupported` | Tidak ada padanannya di TrackCore (alasan disertakan). | Baca alasannya; cari alternatif. |
| `unknown` | Bukan kunci Traccar 6.17.0 (salah ketik atau versi lain). | Periksa ejaan. |
| `invalid` | Nilai tidak dapat dikonversi. | Perbaiki nilai di `traccar.xml`, ulangi. |

Contoh pemetaan:

| Kunci `traccar.xml` | Hasil |
|---|---|
| `web.port` | `server.port` |
| `gt06.port` | `protocols.gt06.port` dan `protocols.gt06.enabled: true` |
| `server.timeout` (detik) | `gateway.idleTimeout` (durasi) |
| `mail.smtp.port` | `notifications.smtp.port` |
| `mail.smtp.password` | `notifications.smtp.password: {env: TRACKCORE_SMTP_PASSWORD}` |
| `database.url`, `database.user`, `database.password` | `import-source` (dipakai untuk `--source-dsn`) |
| `database.positionPeriod` | `unsupported` — gunakan `tracking.retentionDays` (hari) |

> **Perhatian:** Protokol hanya diaktifkan bila port-nya tercantum di `traccar.xml`. Protokol yang di Traccar memakai port bawaan tanpa ditulis di `traccar.xml` **tidak** otomatis aktif. Aktifkan sendiri protokol yang dipakai alat Anda (misalnya `protocols.gt06.enabled: true`), buka port-nya di `compose.yaml` dan firewall. Protokol yang belum diimplementasikan TrackCore dilaporkan `unsupported`; daftar protokol yang didukung ada di [Lampiran A](lampiran-a-protokol.md).

## Mengimpor basis data Traccar

Perintah `import-traccar` memindahkan isi basis data Traccar ke satu **tenant** TrackCore. Objek konfigurasi (pengguna, grup, perangkat, dan seterusnya) dibuat lewat layanan TrackCore sendiri, sehingga divalidasi dan dicatat di log audit seperti data yang dibuat dari antarmuka. Riwayat posisi dan peristiwa ditulis langsung dalam kelompok (*batch*) yang punya titik simpan, sehingga impor yang terputus dapat dilanjutkan. Riwayat yang diimpor **tidak** memicu notifikasi, penerusan data, atau peristiwa baru.

Bentuk umum perintah:

```sh
trackcore import-traccar -config /etc/trackcore/config.yaml <perintah> [opsi]
```

| Perintah | Fungsi |
|---|---|
| `plan` | Uji coba kering (*dry run*): membaca sumber, menulis laporan rencana dan masalah, **tidak mengubah apa pun**. |
| `run` | Menjalankan impor: membuat tenant bila belum ada, mengimpor objek, tautan izin, pengaturan server, riwayat, lalu rekonsiliasi. |
| `resume` | Melanjutkan impor riwayat yang terputus (perlu `--batch`). |
| `reconcile` | Mengulang pemeriksaan kecocokan sumber dan hasil (perlu `--batch`). |
| `status` | Menampilkan status impor untuk tenant (opsional `--batch`). |
| `rollback` | Membatalkan satu batch impor (perlu `--batch`). |

Opsi penting:

| Opsi | Bawaan | Keterangan |
|---|---|---|
| `--source-dsn` | variabel `TRACCAR_SOURCE_DSN` | Alamat basis data Traccar. PostgreSQL: `postgres://traccar:RAHASIA@10.10.1.5:5432/traccar?sslmode=disable`. MySQL: `traccar:RAHASIA@tcp(10.10.1.5:3306)/traccar`. |
| `--dialect` | dari bentuk DSN | `postgres` atau `mysql`. |
| `--tenant` | — | Nama atau UUID tenant tujuan. `run` membuat tenant baru bila belum ada. |
| `--batch` | — | ID batch (dari laporan `run`) untuk `resume`, `reconcile`, `rollback`, `status`. |
| `--credentials` | `preserve` | `preserve`: kata sandi lama tetap berlaku. `reissue`: akun dibuat tanpa kata sandi; pengguna harus memakai **Lupa kata sandi?**. |
| `--legacy-ids` | `preserve` | `preserve`: ID angka Traccar dipertahankan. `remap`: diberi ID baru (pemetaan tetap dicatat). |
| `--history` | `true` | Impor posisi dan peristiwa. `--history=false` hanya mengimpor konfigurasi. |
| `--batch-size` | `5000` | Jumlah baris riwayat per transaksi. |
| `--source-tz` | `UTC` | Zona waktu kolom waktu di basis data Traccar (zona JVM server Traccar), misalnya `Asia/Jakarta`. |
| `--server-admins` | `false` | Jadikan administrator Traccar sebagai **Administrator server** TrackCore. |
| `--invalid-email-domain` | — | Login Traccar yang bukan alamat email diubah menjadi `<login>@<domain>`, bukan dilewati. Contoh: login `budi` menjadi `budi@armada.co.id`. |
| `--allow-schema` | `false` | Tetap impor meski skema sumber bukan tepat 6.17.0. |
| `--report`, `--format` | layar, `md` | Simpan laporan ke berkas, format `md` atau `json`. |
| `--sample` | `200` | Jumlah posisi contoh yang diperiksa ulang saat rekonsiliasi. |

> **Tips:** Simpan alamat basis data sumber di variabel `TRACCAR_SOURCE_DSN` daripada menuliskannya di perintah, agar kata sandinya tidak tersimpan di riwayat terminal.

> **Perhatian:** Hentikan layanan TrackCore (atau jalankan dalam masa pemeliharaan) selama `run`, `resume`, dan `rollback`. Dengan Docker Compose: `docker compose stop trackcore` (basis data tetap berjalan), lalu jalankan pengimpor dengan `docker compose run --rm trackcore import-traccar -config /etc/trackcore/config.yaml …`, dan hidupkan kembali dengan `docker compose up -d trackcore`.

### Langkah-langkah: impor uji coba kering (plan)

1. Jalankan:

   ```sh
   export TRACCAR_SOURCE_DSN='postgres://traccar:RAHASIA@10.10.1.5:5432/traccar?sslmode=disable'
   trackcore import-traccar -config /etc/trackcore/config.yaml plan \
     --tenant "PT Armada Tangerang Selatan" \
     --source-tz Asia/Jakarta \
     --report rencana-impor.md
   ```

2. Buka `rencana-impor.md`. Bagian yang perlu diperhatikan:
   - **error** per objek, misalnya login yang bukan email, `uniqueId` perangkat yang sudah terdaftar di tenant lain, ekspresi atribut terhitung yang tidak dapat dikonversi, kalender kosong;
   - **warning** ID lama yang sudah terpakai (akan diberi ID baru);
   - jumlah kata sandi yang dipertahankan dan yang harus diterbitkan ulang;
   - tabel yang tidak diimpor (lihat [Yang tidak diimpor](#yang-tidak-diimpor)).
3. Perbaiki masalah di sumber bila perlu (misalnya ubah login non-email di Traccar), atau putuskan memakai `--invalid-email-domain`. Ulangi `plan` sampai laporan bersih.

### Langkah-langkah: menjalankan impor

1. Hentikan layanan TrackCore.
2. Jalankan:

   ```sh
   trackcore import-traccar -config /etc/trackcore/config.yaml run \
     --tenant "PT Armada Tangerang Selatan" \
     --source-tz Asia/Jakarta \
     --report hasil-impor.md
   ```

3. Catat **batch** (ID impor) yang tertulis di awal laporan. ID ini diperlukan untuk `resume`, `reconcile`, dan `rollback`.
4. Periksa tabel **Entities** (jumlah sumber, terimpor, dilewati), **Permission links**, **History**, dan **Reconciliation** di laporan.
5. Hidupkan kembali TrackCore, lalu masuk dan periksa beberapa pengguna, perangkat, dan laporan.

Bila impor terputus saat mengimpor riwayat (misalnya koneksi ke server lama putus), jalankan:

```sh
trackcore import-traccar -config /etc/trackcore/config.yaml resume \
  --tenant "PT Armada Tangerang Selatan" --batch <ID-batch>
```

Setiap kelompok riwayat disimpan bersama titik simpannya dalam satu transaksi, sehingga `resume` melanjutkan tepat dari titik terakhir tanpa data ganda.

### Langkah-langkah: membatalkan impor (rollback)

1. Hentikan layanan TrackCore.
2. Jalankan:

   ```sh
   trackcore import-traccar -config /etc/trackcore/config.yaml rollback \
     --tenant "PT Armada Tangerang Selatan" --batch <ID-batch>
   ```

3. Bila batch tersebut **membuat tenant baru**, seluruh tenant dihapus. Bila impor dilakukan ke **tenant yang sudah ada**, hanya objek yang diimpor batch tersebut yang dihapus (perangkat yang dihapus ikut menghapus posisi, peristiwa, dan tautannya).

> **Perhatian:** Rollback menghapus data, termasuk posisi yang mungkin sudah diterima TrackCore dari perangkat hasil impor setelah impor selesai. Lakukan hanya pada impor uji coba atau sebelum perangkat dialihkan.

## Apa dipetakan ke apa

### Objek yang diimpor

Urutan impor: pengguna, grup, kalender, perangkat, geofence, atribut terhitung, pengemudi, perawatan, perintah tersimpan, notifikasi, pesanan; lalu semua tautan izin (`tc_user_device`, `tc_device_geofence`, `tc_group_notification`, dan seterusnya), pengaturan server, riwayat posisi dan peristiwa.

| Traccar | TrackCore |
|---|---|
| Pengguna dengan **administrator** | Peran **Administrator** (ditambah **Administrator server** bila `--server-admins`) |
| Pengguna dengan **userLimit** bukan 0 | Peran **Manajer** |
| Pengguna lain | Peran **Operator**; tanda baca saja, perangkat baca saja, batasi perintah, nonaktif, kedaluwarsa, batas perangkat/pengguna ikut dibawa |
| Preferensi pengguna (`map`, `coordinateFormat`, satuan) | Preferensi akun ([Bab 02](02-akun-preferensi.md)); `latitude`, `longitude`, `zoom`, `poiLayer`, dan sejenisnya menjadi atribut berawalan `traccar.` |
| Kata sandi (PBKDF2) | Dipertahankan; diubah otomatis ke format Argon2id saat pengguna pertama kali masuk |
| Kunci 2FA (TOTP) | **Tidak diimpor** — pengguna harus memasang ulang 2FA |
| ID angka (`id`) | UUID internal + ID lama (*legacy id*) |
| `speed` (knot) | m/detik (tampilan mengikuti preferensi satuan) |
| `attributes.distance`, `totalDistance` | Kolom jarak (meter) |
| Waktu tanpa zona | UTC, ditafsirkan dengan `--source-tz` |
| `attributes.speedLimit` (knot) di perangkat, grup, geofence | m/detik (geofence: isian batas kecepatan) |
| Area geofence (WKT) | Geometri PostGIS (divalidasi) |
| Data kalender | Teks iCalendar (divalidasi) |
| Ekspresi atribut terhitung (JEXL) | CEL; yang tidak dapat dikonversi **dilewati** dan dilaporkan |
| `notificators` notifikasi | Saluran notifikasi |
| Pengaturan server (`tc_servers`) | Pengaturan server TrackCore (pendaftaran, baca saja global, posisi awal peta, URL peta, pengumuman, format koordinat, dan lainnya); nilai yang tidak valid dilaporkan sebagai *warning* |

Atribut terhitung di Traccar ditulis dalam bahasa JEXL, sedangkan TrackCore memakai CEL. Pengimpor mengonversi otomatis bagian yang didukung; cara memeriksa dan menulis ulang ekspresi yang dilewati dijelaskan di [Bab 16](16-atribut-kalender-telemetri.md).

### Yang tidak diimpor

| Tabel Traccar | Alasan / pengganti |
|---|---|
| `tc_reports`, `tc_user_report`, `tc_device_report`, `tc_group_report` | Laporan terjadwal memakai model lain; buat ulang di **Laporan** ([Bab 15](15-laporan.md)). |
| `tc_commands_queue` | Antrean perintah tidak dibawa, agar perintah tidak terkirim dua kali saat peralihan. |
| `tc_device_device` | Tautan perangkat ke perangkat; gunakan atribut perangkat `proximityDevices`. |
| `tc_actions` | Log audit Traccar tetap tersimpan di basis data lama. |
| `tc_statistics` | Statistik Traccar tidak dibawa. |
| `tc_revoked_tokens`, `tc_keystore` | Token Traccar tidak berlaku di TrackCore; buat token baru ([Bab 02](02-akun-preferensi.md#token-api)). |
| `tc_protocols` | Pengaturan port per protokol; atur di `protocols.<nama>` (lihat konversi konfigurasi). |

Posisi yang lebih tua dari `tracking.retentionDays` juga dilewati dan dicatat di laporan.

### ID lama (legacy id)

Di dalam TrackCore setiap objek memakai UUID. Agar aplikasi dan integrasi Traccar yang memakai ID angka tetap berjalan, objek yang dapat diakses lewat API kompatibel (pengguna, perangkat, grup, geofence, kalender, atribut terhitung, pengemudi, perawatan, notifikasi, perintah tersimpan, pesanan, peristiwa, perintah) juga memiliki **ID lama**:

- Dengan `--legacy-ids preserve` (bawaan), ID angka dari Traccar disimpan sebagai ID lama. Perangkat yang di Traccar ber-ID 17 tetap ber-ID 17 di API kompatibel, sehingga skrip lama yang memanggil `/api/devices/17` tetap bekerja.
- Bila ID tersebut sudah terpakai, objek diberi ID baru dan pasangan ID asli–baru dicatat (tercantum sebagai *warning* di laporan `plan`).
- Objek yang dibuat langsung di TrackCore otomatis mendapat ID lama berikutnya.
- ID lama unik per jenis objek di **seluruh server**, bukan per tenant (sama seperti Traccar).
- API asli TrackCore (`/api/v1`) tetap memakai UUID; ID lama tampil sebagai `legacyId`.

## Memakai Traccar Manager dan Traccar Client

Server TrackCore menyediakan API yang kompatibel dengan Traccar di alamat yang sama: `/api/...` (REST) dan `/api/socket` (pembaruan langsung lewat WebSocket). Fitur ini aktif secara bawaan (`server.enableTraccarApi: true`); bila dimatikan, kedua alamat itu tidak tersedia.

### Traccar Client (ponsel sebagai pelacak)

Traccar Client mengirim posisi dengan protokol **OsmAnd** lewat HTTP. Bentuk permintaan Traccar Client versi terbaru (GET dengan parameter, POST formulir, dan badan JSON) sudah diuji terhadap TrackCore.

**Langkah-langkah:**

1. Pastikan protokol OsmAnd aktif di `config.yaml` (`protocols.osmand.enabled: true`, port bawaan **5055**, transport `http`) dan port-nya terbuka di `compose.yaml` serta firewall.
2. Daftarkan perangkat di TrackCore dengan **ID unik** sama seperti **Device identifier** di aplikasi ([Bab 03](03-perangkat-gps.md)). Perangkat hasil impor sudah memiliki ID unik yang sama.
3. Di aplikasi Traccar Client, ubah **Server URL** menjadi alamat server TrackCore dengan port OsmAnd, misalnya `http://track.perusahaan-anda.co.id:5055`.
4. Aktifkan layanan pelacakan di aplikasi, lalu periksa perangkat muncul **Online** di **Tampilan armada**.

> **Catatan:** Perintah yang diantrekan untuk perangkat OsmAnd disimpan di memori selama sesi HTTP; bila sesi berakhir sebelum ponsel menghubungi server lagi, perintah tersebut hilang.

### Traccar Manager dan aplikasi lain yang memakai API Traccar

Alur yang dipakai Traccar Manager dan antarmuka web Traccar (masuk, informasi server, daftar perangkat, posisi, WebSocket, perintah, laporan, token, keluar) sudah diuji otomatis terhadap API kompatibel TrackCore.

**Langkah-langkah:**

1. Di aplikasi Traccar Manager, ubah alamat server menjadi alamat web TrackCore, misalnya `https://track.perusahaan-anda.co.id`.
2. Masuk dengan **email** dan kata sandi akun TrackCore. Pengguna hasil impor dengan `--credentials preserve` memakai kata sandi lama.
3. Bila akun memakai 2FA, server meminta kode seperti perilaku Traccar.

Cara autentikasi yang diterima API kompatibel:

| Cara | Keterangan |
|---|---|
| Sesi (cookie) dari `POST /api/session` | Email + kata sandi (+ kode 2FA). |
| `Authorization: Basic` | Email + kata sandi di setiap permintaan. |
| `Authorization: Bearer tct_…` | Token API TrackCore ([Bab 02](02-akun-preferensi.md#token-api)). Token Traccar lama **tidak berlaku**. |
| `?token=tct_…` | Untuk `GET /api/session` dan sambungan `/api/socket`. |

`POST /api/session/token` di API kompatibel menerbitkan token TrackCore, tetapi hanya dari sesi cookie (bukan dari token lain).

### Perbedaan yang perlu diketahui

API kompatibel meniru Traccar, termasuk satuannya: kecepatan dalam **knot**, durasi laporan dalam milidetik, dan ID angka. Perbedaan yang tersisa:

- Administrator melihat **semua** objek di tenant-nya pada daftar API (Traccar hanya menampilkan objek yang tertaut kecuali `all=true`).
- Atribut terhitung dikembalikan dalam bentuk **CEL** yang tersimpan, bukan JEXL. Ekspresi JEXL yang dikirim ke API dikonversi ke CEL; bila tidak dapat dikonversi, permintaan ditolak dengan penjelasan. Satuan kecepatan tetap knot (`knots(speed)`), dan hasil rumus dibandingkan langsung dengan Traccar 6.17.0 asli pada posisi yang sama.
- Berbagi perangkat/grup (`/api/share/device`, `/api/share/group`) membuat tautan **Berbagi lokasi** TrackCore (hanya baca, tanpa perintah dan laporan), bukan pengguna sementara. Tautan `/?token=…` yang dibuat aplikasi Traccar langsung membuka halaman berbagi publik.
- Laporan via email (`/api/reports/*/mail`) dijawab "tidak didukung"; unduhan XLSX didukung.
- `/api/statistics` tidak menghitung pengguna aktif, permintaan, email, SMS, dan geocoder (nilainya 0).
- Penguncian setelah terlalu banyak gagal masuk mengikuti kebijakan TrackCore ([Bab 02](02-akun-preferensi.md#bila-masuk-gagal)).
- Untuk sesi cookie, permintaan pengubah data yang datang lintas situs dari peramban (asal yang bukan alamat server, `server.publicUrl`, atau `security.allowedOrigins`) ditolak, demikian juga sambungan `/api/socket` dari asal asing.
- Tidak ada aliran log (`{"logs":true}` diterima, tetapi log tidak dikirim).

## Endpoint API Traccar yang tidak didukung

Sepuluh operasi berikut dijawab dengan HTTP **501** dan teks `Unsupported by TrackCore: <alasan>`:

| No | Metode | Alamat | Alasan / alternatif |
|---|---|---|---|
| 1 | `POST` | `/api/devices/{id}/image` | Gambar perangkat tidak disimpan. Gunakan fitur **Media** ([Bab 17](17-berbagi-penerusan-media.md)). |
| 2 | `POST` | `/api/server/file/{path}` | Operasi pemeliharaan server Java; tidak ada padanannya. |
| 3 | `GET` | `/api/server/gc` | Operasi pemeliharaan server Java; tidak ada padanannya. |
| 4 | `GET` | `/api/server/cache` | Operasi pemeliharaan server Java; tidak ada padanannya. |
| 5 | `POST` | `/api/server/reboot` | Operasi pemeliharaan server Java; tidak ada padanannya. |
| 6 | `GET` | `/api/session/{id}` | Administrator tidak dapat masuk sebagai pengguna lain (*impersonation*). Gunakan token API per pengguna. |
| 7 | `POST` | `/api/notifications/send/{notificator}` | Pengiriman pesan bebas ke pengguna lewat saluran notifikasi tidak tersedia. |
| 8 | `GET` | `/api/reports/devices/{type}` | Laporan daftar perangkat (spreadsheet) tidak ada. Gunakan ekspor perangkat ([Bab 03](03-perangkat-gps.md)). |
| 9 | `GET` | `/api/stream/{deviceId}/{channel}/live.m3u8` | Siaran video langsung (HLS) belum tersedia. |
| 10 | `GET` | `/api/stream/{deviceId}/{channel}/{index}.ts` | Siaran video langsung (HLS) belum tersedia. |

Selain itu, varian **email** dari laporan Traccar (`/api/reports/*/mail`) juga dijawab 501, walaupun operasi laporannya sendiri didukung.

## Rencana peralihan langkah demi langkah

Rencana berikut meminimalkan risiko: Traccar tetap berjalan sampai TrackCore terbukti bekerja dengan data dan alat Anda sendiri. Basis data Traccar hanya dibaca, sehingga Anda selalu dapat kembali.

> **Catatan:** TrackCore memakai **port protokol yang sama** dengan Traccar (misalnya GT06 5023, Teltonika 5027, OsmAnd 5055). Karena itu Traccar dan TrackCore sebaiknya berjalan di **server terpisah** selama masa paralel.

### Fase 1 — Persiapan (beberapa hari sebelum)

1. Pasang TrackCore di server baru ([Bab 01](01-instalasi.md)), termasuk `server.publicUrl`, email (SMTP), dan HTTPS.
2. Konversi `traccar.xml` ([Mengonversi traccar.xml](#mengonversi-traccarxml)), aktifkan protokol yang dipakai armada, buka port di `compose.yaml` dan firewall.
3. Atur `tracking.retentionDays` sesuai panjang riwayat yang ingin dibawa.
4. Jalankan `plan` dan bereskan semua *error* di laporan.

### Fase 2 — Uji coba paralel (1–2 minggu)

1. Jalankan `run` sebagai **impor uji coba**. Catat ID batch-nya.
2. Minta beberapa pengguna dari setiap peran masuk ke TrackCore dan memeriksa bahwa kendaraan, geofence, notifikasi, dan izin mereka sesuai dengan di Traccar.
3. Bandingkan laporan untuk periode yang sama di kedua sistem, misalnya laporan **Perjalanan** dan **Ringkasan** kemarin untuk "Bus Pondok Aren 06" ([Bab 15](15-laporan.md)). Selisih jarak tingkat sentimeter wajar.
4. Alihkan **1–3 alat uji** (atau satu ponsel dengan Traccar Client) ke server TrackCore. Periksa di **Tampilan armada** bahwa alat tampil **Online**, posisi bergerak, peristiwa muncul di **Aktivitas**, notifikasi terkirim, dan perintah (bila dipakai) berhasil ([Bab 11](11-perintah.md)). Periksa juga **Admin → Koneksi** dan **Admin → Perangkat tak dikenal** ([Bab 19](19-administrasi-server.md)).
5. Alat lainnya tetap ke Traccar. Ingat bahwa data alat uji selama masa ini hanya ada di TrackCore.
6. Latih pembatalan: jalankan `rollback --batch <ID-uji-coba>` agar Anda tahu prosedurnya dan tenant kembali bersih sebelum impor final.

> **Perhatian:** Jangan mendaftarkan perangkat secara manual di TrackCore dengan ID unik yang sama dengan perangkat Traccar menjelang impor final. Pengimpor menganggapnya bentrok dan melewati perangkat tersebut.

### Fase 3 — Hari peralihan

Pilih waktu sepi, misalnya Minggu dini hari WIB.

1. Umumkan kepada tim bahwa perubahan konfigurasi di Traccar dibekukan.
2. Buat cadangan basis data Traccar dan TrackCore.
3. Pastikan tenant uji coba sudah di-*rollback*.
4. Hentikan Traccar agar tidak ada data baru yang masuk ke basis data lama. Banyak alat GPS menyimpan posisi selama tidak terhubung dan mengirimkannya kembali setelah tersambung ke server baru; periksa kemampuan alat Anda.
5. Hentikan layanan TrackCore, lalu jalankan impor final:

   ```sh
   trackcore import-traccar -config /etc/trackcore/config.yaml run \
     --tenant "PT Armada Tangerang Selatan" \
     --source-tz Asia/Jakarta \
     --report hasil-impor-final.md
   ```

6. Periksa bagian **Reconciliation** di laporan, lalu hidupkan TrackCore.
7. Alihkan alat ke TrackCore:
   - bila alat memakai **nama domain** (misalnya `gps.perusahaan-anda.co.id`), ubah catatan DNS ke alamat IP server TrackCore. Port sama, sehingga alat tidak perlu disetel ulang;
   - bila alat memakai **alamat IP**, pindahkan IP tersebut ke server TrackCore, atau ubah alamat server di setiap alat sesuai cara konfigurasi mereknya.
8. Pantau **Tampilan armada**: jumlah kendaraan **Online** naik bertahap. Perangkat yang belum mengirim data tetap **Tidak diketahui**. Periksa **Admin → Perangkat tak dikenal** untuk alat yang ID uniknya belum terdaftar.
9. Beri tahu pengguna Traccar Manager dan Traccar Client alamat server yang baru.

### Fase 4 — Setelah peralihan

1. Pengguna masuk dengan email dan kata sandi lama. Pengguna dengan kata sandi yang harus diterbitkan ulang memakai **Lupa kata sandi?** ([Bab 02](02-akun-preferensi.md#lupa-kata-sandi)).
2. Pengguna yang sebelumnya memakai 2FA memasangnya ulang di **Pengaturan → Akun**.
3. Buat ulang laporan terjadwal ([Bab 15](15-laporan.md)) dan token API untuk integrasi ([Bab 02](02-akun-preferensi.md#token-api)).
4. Tinjau atribut terhitung yang dilewati saat impor ([Bab 16](16-atribut-kalender-telemetri.md)).
5. Simpan basis data Traccar dalam keadaan hanya-baca sebagai arsip (log audit Traccar tidak diimpor).

**Rencana kembali.** Bila terjadi masalah serius setelah peralihan, arahkan kembali DNS atau IP ke server Traccar lalu hidupkan Traccar. Basis data Traccar tidak diubah oleh pengimpor, tetapi posisi yang diterima TrackCore sejak peralihan tidak otomatis kembali ke Traccar.

## Ringkasan

- `trackcore convert-config` mengubah `traccar.xml` menjadi potongan `config.yaml` plus laporan; periksa setiap kunci `unsupported`, `unknown`, `invalid`, dan aktifkan protokol yang dipakai.
- `trackcore import-traccar` dengan urutan `plan` → `run` → (`resume`) → `reconcile`; `rollback` membatalkan per batch. Sumber hanya dibaca.
- Kata sandi lama tetap berlaku (`--credentials preserve`); 2FA, token, laporan terjadwal, antrean perintah, dan log audit tidak dibawa.
- Posisi lebih tua dari `tracking.retentionDays` (bawaan 30 hari) dilewati; atur sebelum impor.
- Traccar Manager, Traccar Client, dan skrip API Traccar tetap dapat dipakai lewat `/api` dan `/api/socket`; 10 operasi tidak didukung.
- Jalankan uji coba paralel dengan beberapa alat nyata sebelum memindahkan seluruh armada.

## Lihat juga

- [Bab 01 — Instalasi](01-instalasi.md)
- [Bab 16 — Atribut, kalender & telemetri](16-atribut-kalender-telemetri.md) (JEXL ke CEL)
- [Bab 19 — Administrasi server](19-administrasi-server.md)
- [Bab 21 — Operasional](21-operasional.md) (cadangan, pembaruan)
- [Lampiran A — Protokol](lampiran-a-protokol.md)
- [Lampiran D — Konfigurasi](lampiran-d-konfigurasi.md)
