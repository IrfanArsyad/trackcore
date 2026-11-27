# Bab 17 — Berbagi lokasi, penerusan data & media

Di bab ini Anda akan belajar tiga fitur integrasi: **Berbagi lokasi** (membuat tautan publik berbatas waktu agar pelanggan atau rekan dapat mengikuti kendaraan tanpa akun), **Penerusan data** (mengirim posisi, peristiwa, atau paket mentah secara otomatis ke sistem lain melalui HTTP, TCP, atau UDP), dan **Media** (foto, video, dan audio dari alat atau unggahan pengguna).

## Berbagi lokasi

Dengan **Berbagi lokasi**, Anda membuat **tautan** yang menampilkan posisi langsung satu perangkat atau satu grup. Siapa pun yang memegang tautan dapat membukanya di peramban tanpa masuk ke TrackCore, sampai tautan **kedaluwarsa** atau **dicabut**. Contoh pemakaian: mengirim tautan ke pelanggan yang menunggu kiriman dari "Pickup Ciputat 05".

> **Hak akses:** Membuat tautan: Administrator, Manajer, Operator (bukan akun **Baca saja**), dan hanya untuk perangkat atau grup yang dapat Anda lihat. Setiap pengguna melihat dan mengelola tautan buatannya sendiri; Administrator tenant melihat semua tautan di organisasinya. Mencabut tautan boleh dilakukan pembuat atau Administrator, termasuk akun **Baca saja** (pencabutan hanya mengurangi akses).

### Halaman Berbagi lokasi

Buka **Pengaturan → Berbagi lokasi**. Daftar tautan memiliki kolom:

| Kolom | Isi |
|---|---|
| **Bagikan** | Label dan perangkat/grup yang dibagikan, mis. "Kiriman SJ-0112 (Pickup Ciputat 05)". |
| **Dibuat** | Waktu tautan dibuat. |
| **Kedaluwarsa** | Waktu tautan berhenti berlaku. |
| **Status** | **Aktif**, **Kedaluwarsa**, atau **Dicabut**. |
| **Dilihat** | Berapa kali tautan dibuka dan kapan terakhir dibuka. |
| **Tautan berbagi** | Tautan yang bisa disalin, hanya untuk tautan yang dibuat dalam sesi ini; selain itu tertulis **Ditampilkan sekali**. |

![Halaman Berbagi lokasi](img/17-berbagi.png)

*Gambar 17.1 — Daftar tautan berbagi dengan tombol **Bagikan lokasi** di kanan atas. Contoh: tautan teratas "Contoh Manual – Paket pelanggan (Car Bintaro 03)" berstatus **Aktif** dan belum pernah dilihat; tautan lain berstatus **Dicabut**, masing-masing sudah dilihat satu kali. Kolom **Tautan berbagi** bertuliskan **Ditampilkan sekali** karena tautannya dibuat di sesi lain.*

### Langkah-langkah: membagikan lokasi kendaraan dari peta

1. Di **Tampilan armada**, pilih kendaraan, lalu klik tombol **Bagikan** di kartu detail.
2. Dialog **Bagikan lokasi langsung: <nama kendaraan>** terbuka. **Label** sudah terisi nama kendaraan; ubah bila perlu, mis. "Kiriman SJ-0112 untuk PT Maju Jaya".
3. Pilih **Tautan kedaluwarsa**: **Dalam 1 jam**, **Dalam 24 jam** (bawaan), **Dalam 7 hari**, **Dalam 30 hari**, atau **Tanggal kustom** (lalu isi **Tanggal kedaluwarsa**).
4. Klik **Bagikan lokasi**.
5. Muncul **Tautan berbagi**. Salin dan kirimkan kepada orang yang perlu melihat lokasi (mis. lewat WhatsApp atau email).

### Langkah-langkah: membagikan lokasi grup dari halaman Berbagi lokasi

1. Buka **Pengaturan → Berbagi lokasi**, lalu klik **Bagikan lokasi**.
2. Pada **Bagikan**, pilih **Satu perangkat** atau **Satu grup**, lalu pilih perangkat/grupnya.
3. Isi **Label** (opsional) dan pilih **Tautan kedaluwarsa**.
4. Klik **Bagikan lokasi**, lalu salin **Tautan berbagi**.

![Dialog Bagikan lokasi langsung](img/17-buat-tautan.png)

*Gambar 17.2 — Dialog **Bagikan lokasi langsung**: **Bagikan** (**Satu perangkat** / **Satu grup**), **Perangkat**, **Label**, dan **Tautan kedaluwarsa** (bawaan **Dalam 24 jam**).*

Untuk tautan grup, daftar kendaraan dihitung **saat tautan dibuka**: kendaraan yang ditambahkan ke grup (termasuk subgrupnya) kemudian otomatis ikut tampil.

> **Perhatian:** Demi keamanan, tautan **hanya ditampilkan sekali** saat dibuat. Server hanya menyimpan sidik (*hash*) tautan, bukan tautannya, sehingga tautan tidak bisa ditampilkan ulang. Jika tautan hilang, buat tautan baru (dan cabut yang lama bila perlu).

Batas masa berlaku:

| Pengaturan server | Bawaan | Arti |
|---|---|---|
| `sharing.defaultTtl` | 24 jam | Masa berlaku bila tidak ditentukan. |
| `sharing.maxTtl` | 720 jam (30 hari) | Masa berlaku terpanjang yang diizinkan. |
| `sharing.enabled` | aktif | Jika dimatikan administrator, tautan baru tidak bisa dibuat dan semua tautan lama berhenti berfungsi. |

Waktu kedaluwarsa harus minimal 1 menit ke depan. Satu tautan dapat mencakup maksimal 100 perangkat dan 20 grup (melalui API; antarmuka membuat tautan untuk satu perangkat atau satu grup).

### Halaman publik yang dilihat penerima

Penerima yang membuka tautan melihat halaman **Lokasi yang dibagikan** ("Posisi langsung yang dibagikan kepada Anda") berisi:

- daftar kendaraan dengan nama, status gerak, kecepatan, status koneksi, dan kapan posisi terakhir diperbarui;
- peta dengan posisi dan arah kendaraan;
- keterangan **Diperbarui otomatis setiap 15 detik** dan waktu muat ulang terakhir di header.

![Halaman publik Lokasi yang dibagikan](img/17-halaman-publik.png)

*Gambar 17.3 — Halaman publik yang dibuka penerima tautan: daftar kendaraan di kiri ("Car Bintaro 03" yang sedang offline: **Data lama**, "Kecepatan terakhir: 73 km/j", **Offline**, "Diperbarui 5 jam lalu"), peta di kanan, serta keterangan "Dimuat ulang sekarang" di kanan atas.*

Jika kendaraan sedang **Offline** atau posisi terakhirnya lebih dari 10 menit yang lalu, halaman tidak menampilkan status gerak, melainkan **Data lama** beserta **Kecepatan terakhir**, agar penerima tidak mengira kendaraan masih melaju. Kecepatan tampil dalam km/j.

Halaman memperbarui diri setiap 15 detik selama tab peramban terlihat, dan langsung memuat ulang saat tab kembali dibuka. Penerima **hanya** melihat nama kendaraan, posisi, kecepatan, arah, waktu posisi, dan status. Riwayat perjalanan, alamat, data sensor, dan data lain tidak ditampilkan.

Jika tautan sudah kedaluwarsa atau dicabut, halaman menampilkan **Tautan ini telah kedaluwarsa atau dicabut** dan **Minta tautan baru kepada pengirim.**

> **Catatan:** Tautan juga berhenti menampilkan kendaraan bila akun pembuatnya dinonaktifkan atau dihapus, atau bila pembuatnya tidak lagi berhak melihat kendaraan tersebut. Tautan tidak diindeks mesin pencari, dan permintaan yang terlalu sering dari satu alamat IP dibatasi (bawaan 2 permintaan per detik, `sharing.rateLimit`).

### Mencabut tautan dan melihat log akses

Klik menu tiga titik pada baris tautan:

- **Salin tautan** — menyalin tautan (hanya tersedia untuk tautan aktif yang dibuat dalam sesi ini).
- **Log akses** — dialog **Log akses untuk “<nama>”** dengan kolom **Dibuka**, **Alamat IP**, **Hasil** (**Dilihat**, **Ditolak**, **Kedaluwarsa**, **Dicabut**), dan **Klien** (jenis peramban). Jika kosong: **Tautan belum pernah dibuka.**
- **Cabut** — konfirmasi "Cabut tautan untuk “<nama>”? Orang yang memakainya langsung kehilangan akses.", lalu klik **Cabut**. Pencabutan berlaku seketika.

![Dialog Log akses](img/17-log-akses.png)

*Gambar 17.4 — Dialog **Log akses** untuk "Contoh Manual – Paket pelanggan (Car Bintaro 03)": satu kunjungan dengan **Hasil** **Dilihat**, alamat IP, dan identitas peramban di kolom **Klien**.*

Tautan yang kedaluwarsa atau dicabut lebih dari 90 hari dihapus otomatis beserta log aksesnya.

> **Tips:** Biasakan memakai masa berlaku sependek mungkin, misalnya **Dalam 1 jam** atau **Dalam 24 jam** untuk satu kali pengiriman, dan cabut tautan segera setelah barang diterima.

## Penerusan data

**Penerusan data** mengirim data TrackCore secara otomatis dan terus-menerus ke sistem lain: ERP, *data lake*, platform pemantauan lain, atau server Traccar lama. Satu organisasi dapat memiliki banyak **penerus** (*forwarder*), masing-masing dengan tujuan, filter, autentikasi, dan antreannya sendiri. Pengiriman yang gagal dicoba ulang dengan jeda bertahap dan antreannya tetap tersimpan walaupun server dimulai ulang.

> **Hak akses:** Hanya **Administrator** tenant atau **Administrator server** (bukan akun **Baca saja**). Peran lain tidak melihat menu ini.

### Halaman Penerusan data

Buka **Pengaturan → Penerusan data**. Daftar penerus memiliki kolom **Nama**, **Transport**, **Tujuan** (beserta **Galat terakhir** bila ada), **Teruskan**, **Terkirim / gagal / antre**, dan **Aktif**, serta tombol **Penerus baru**. Server demo memiliki contoh nonaktif "Contoh Manual – Webhook ERP".

![Halaman Penerusan data](img/17-penerusan.png)

*Gambar 17.5 — Daftar penerus. Contoh: "Contoh Manual – Webhook ERP" dengan transport **JSON (HTTP POST)**, tujuan `https://erp.example.com/trackcore/events`, data **Peristiwa**, penghitung 0 / 0 / 0, dan status **Nonaktif**.*

### Jenis transport dan data

| **Transport** | **Teruskan** yang diizinkan | Bentuk pengiriman |
|---|---|---|
| **JSON (HTTP POST)** | **Posisi** atau **Peristiwa** | POST JSON: `{position, device}` untuk posisi, `{event, position, device}` untuk peristiwa. Format asli TrackCore: nama kolom camelCase, satuan SI (kecepatan m/detik), ID berupa UUID. |
| **Kueri URL (HTTP GET)** | **Posisi** | GET ke URL templat dengan penanda yang diganti nilai posisi (kompatibel dengan format URL Traccar). |
| **TCP mentah** / **UDP mentah** | **Paket mentah** | Meneruskan byte asli yang dikirim alat ke `host:port` tujuan (pengganti `server.forward` di Traccar). |

Kombinasi lain ditolak dengan pesan **Transport ini tidak mendukung data yang dipilih.**

### Langkah-langkah: membuat penerus

1. Buka **Pengaturan → Penerusan data**, lalu klik **Penerus baru**.
2. Isi **Nama**, misalnya "ERP – peristiwa armada".
3. Pilih **Transport** dan **Teruskan** (lihat tabel di atas).
4. Untuk HTTP, isi **URL tujuan**, misalnya `https://erp.perusahaan.co.id/trackcore/events`. Untuk TCP/UDP, isi **Alamat tujuan** dalam bentuk `host:port`, misalnya `receiver.perusahaan.co.id:5055`.
5. Biarkan **Aktif** menyala agar pengiriman langsung berjalan.
6. Untuk HTTP, pilih **Autentikasi**:
   - **Tanpa**;
   - **Header statis** — isi **Kredensial** dengan satu baris `Nama: nilai` per header, mis. `X-Api-Key: abc123`;
   - **Basic auth** — isi **Nama pengguna** dan **Kredensial** (kata sandi);
   - **Token bearer** — isi **Kredensial** dengan token.
7. Opsional untuk HTTP: isi **Rahasia penandatanganan** (minimal 16 karakter) agar setiap permintaan ditandatangani.
8. Opsional: batasi dengan **Hanya perangkat ini**, **Hanya grup ini**, dan (untuk peristiwa) **Hanya jenis peristiwa ini**. Kosongkan untuk meneruskan semua.
9. Atur **Batas waktu (md)** (100–60.000, bawaan 10.000) dan **Antrean maksimum** (1–1.000.000, bawaan 10.000).
10. Klik **Simpan**.
11. Klik menu tiga titik pada baris penerus → **Kirim uji** untuk memastikan tujuan dapat dihubungi.

![Formulir Penerus baru](img/17-form-penerusan.png)

*Gambar 17.6 — Formulir **Penerus baru** dengan transport **JSON (HTTP POST)**: **Teruskan**, **URL tujuan**, sakelar **Aktif**, **Autentikasi**, **Rahasia penandatanganan**, filter **Hanya perangkat ini** dan **Hanya grup ini**, **Batas waktu (md)**, serta **Antrean maksimum**.*

> **Catatan:** **Kredensial** dan **Rahasia penandatanganan** bersifat hanya-tulis: setelah disimpan, nilainya tidak ditampilkan lagi. Saat mengubah penerus, kosongkan isian untuk mempertahankan nilai lama (**Nilai sudah tersimpan. Kosongkan untuk mempertahankannya.**). Untuk menghapus rahasia penandatanganan yang tersimpan, aktifkan sakelar **Hapus rahasia penandatanganan** lalu simpan; setelah itu permintaan dikirim tanpa tanda tangan, dan penghapusannya dicatat di log audit. Nilai rahasia ini tersimpan tanpa enkripsi di basis data, jadi lindungi akses ke basis data dan berkas cadangannya.

### Kueri URL (HTTP GET)

Untuk **Kueri URL**, tulis URL dengan penanda di dalam kurung kurawal. Contoh:

```
https://gps.perusahaan.co.id/terima?id={uniqueId}&lat={latitude}&lon={longitude}&t={fixTime}
```

| Penanda | Nilai |
|---|---|
| `{name}`, `{uniqueId}`, `{status}` | Nama perangkat, IMEI/ID, status `online`/`offline`/`unknown`. |
| `{deviceId}` / `{deviceUuid}` | ID numerik (kompatibel Traccar) / UUID TrackCore. |
| `{protocol}` | Nama protokol. |
| `{fixTime}`, `{deviceTime}`, `{serverTime}` | Waktu dalam milidetik sejak 1970 (epoch). |
| `{valid}` | `true`/`false`. |
| `{latitude}`, `{longitude}`, `{altitude}`, `{course}`, `{accuracy}` | Nilai desimal. |
| `{speed}` | Kecepatan dalam **knot** (sama seperti Traccar). |
| `{address}`, `{attributes}` | Alamat dan atribut posisi (JSON), sudah di-*encode* untuk URL. |
| `{statusCode}`, `{gprmc}` | Kode status OpenGTS dan kalimat NMEA `$GPRMC`. |

### Header dan tanda tangan

Setiap permintaan HTTP membawa header:

- `User-Agent: TrackCore-Forwarder/1.0`;
- `X-TrackCore-Event-Id` — ID unik yang tetap sama saat dicoba ulang. Sistem penerima sebaiknya memakainya untuk membuang duplikat, karena pengiriman bersifat "minimal sekali" (*at-least-once*);
- `X-TrackCore-Signature: t=<detik>,v1=<HMAC-SHA256>` bila **Rahasia penandatanganan** diisi. Tanda tangan dihitung dari `t + "." + isi permintaan` (atau URL lengkap untuk **Kueri URL**). Penerima sebaiknya menolak tanda tangan yang lebih tua dari sekitar 5 menit.

### Paket mentah (TCP/UDP)

Penerus **TCP mentah** / **UDP mentah** mengirim ulang byte asli dari alat, yang disimpan TrackCore di atribut posisi `raw`. Ketentuannya:

- hanya posisi yang memiliki atribut `raw` yang diteruskan; posisi lain dilewati (dihitung sebagai *skipped*). Apakah `raw` tersedia bergantung pada protokol alat;
- satu paket dikirim sebagai satu koneksi TCP baru atau satu datagram UDP;
- paket tanpa posisi (mis. *heartbeat* atau *login*) tidak diteruskan.

### Antrean, percobaan ulang, dan riwayat pengiriman

- Setiap penerus punya antrean sendiri. Jika antrean melebihi **Antrean maksimum**, data **terlama** dibuang.
- Pengiriman yang gagal dicoba ulang dengan jeda yang makin panjang (mulai 2 detik, paling lama 10 menit), hingga 10 kali, lalu dianggap gagal permanen.
- Respons HTTP selain 2xx dianggap gagal. Respons 4xx (kecuali 408 dan 429) langsung dianggap gagal permanen tanpa dicoba ulang.
- Urutan data tidak dijamin bila ada percobaan ulang.

Kolom **Terkirim / gagal / antre** di daftar menunjukkan jumlah terkirim, gagal (termasuk gagal permanen), dan sisa antrean. Untuk rincian, klik menu baris → **Pengiriman**. Dialog **Pengiriman untuk “<nama>”** menampilkan setiap percobaan dengan kolom **Waktu**, **Status**, **Jenis** (**Posisi**, **Peristiwa**, atau **Paket mentah**; bertanda "uji" untuk kiriman uji), **Respons** (kode HTTP), **Latensi**, **Percobaan**, dan **Galat**. Riwayat pengiriman disimpan selama 7 hari.

| Status | Arti |
|---|---|
| **Terkirim** | Tujuan menerima pengiriman. |
| **Gagal, akan dicoba ulang** | Percobaan ini gagal; data tetap di antrean dan dicoba ulang dengan jeda bertahap. |
| **Gagal permanen** | Percobaan habis atau tujuan menolak secara permanen; data dibuang. |

**Kirim uji** mengirim satu data contoh secara langsung dan menampilkan hasilnya: **Uji terkirim** beserta kode HTTP dan latensi, atau pesan galat (**Uji pengiriman gagal**).

### Keamanan tujuan (egress)

Untuk mencegah penyalahgunaan, server menolak tujuan yang mengarah ke alamat **privat** atau **loopback** (mis. `127.0.0.1`, `10.x.x.x`, `192.168.x.x`), baik saat penerus disimpan maupun setiap kali mengirim, termasuk setelah pengalihan (*redirect*). Tujuan yang diblokir langsung dianggap gagal permanen. Jika sistem tujuan memang berada di jaringan internal, administrator server dapat mengizinkannya lewat konfigurasi `egress.allowHosts` atau `egress.allowPrivate` ([Lampiran D](lampiran-d-konfigurasi.md)).

> **Catatan:** Format penerusan Traccar berikut **tidak didukung**: AMQP, Kafka, Redis, MQTT, dan Wialon. Gunakan **JSON (HTTP POST)** ke jembatan HTTP milik broker tersebut (mis. Kafka REST Proxy) sebagai alternatif.

> **Tips:** Untuk memberi tahu orang (bukan sistem) tentang peristiwa tertentu, gunakan notifikasi kanal **Webhook** atau **Email** ([Bab 10](10-notifikasi.md)). Penerusan data cocok untuk aliran data terus-menerus ke sistem lain.

## Media

Halaman **Media** menampung foto, video, dan audio yang dikirim alat GPS berkamera atau diunggah pengguna, misalnya foto bukti serah terima barang.

> **Hak akses:** Melihat dan mengunduh: semua peran, untuk perangkat yang dapat dilihatnya. Mengunggah: Administrator, Manajer, Operator (bukan akun **Baca saja**). Menghapus: seperti mengunggah, dan bukan akun **Perangkat baca saja**. Informasi pemakaian penyimpanan hanya tampil untuk Administrator.

### Melihat media

1. Buka **Pengaturan → Media**.
2. Saring dengan **Perangkat** (bawaan **Semua**) dan rentang waktu (bawaan **7 hari terakhir**).
3. Media tampil sebagai kisi kartu: pratinjau gambar (atau ikon untuk video/audio), nama perangkat, waktu, dan ukuran berkas.
4. Klik kartu untuk membuka detail: pratinjau besar (gambar, pemutar video, atau pemutar audio), **Perangkat**, **Diterima**, **Jenis**, **Ukuran**, **ID posisi** (bila media terkait posisi tertentu), dan **SHA-256** (sidik berkas untuk memastikan berkas tidak berubah).
5. Klik **Unduh** untuk menyimpan berkas, atau **Hapus** untuk menghapusnya secara permanen (konfirmasi **Hapus media?**).

Administrator melihat baris **Penyimpanan terpakai**, misalnya "1,2 GB dari 5 GB · 340 berkas · disimpan 90 hari", beserta bilah pemakaian kuota.

![Halaman Media](img/17-media.png)

*Gambar 17.7 — Halaman **Media** dengan filter **Perangkat** dan **Rentang waktu** (**Dari**/**Sampai**), baris **Penyimpanan terpakai** ("0 B dari 5 GB · 0 berkas · disimpan 90 hari"), dan pesan kosong **Tidak ada media pada periode ini**. Tombol **Unggah** ada di kanan atas.*

### Langkah-langkah: mengunggah media

1. Di **Pengaturan → Media**, klik **Unggah**.
2. Pada dialog **Unggah media**, pilih **Perangkat** yang terkait, misalnya "Pickup Ciputat 05".
3. Pilih **Berkas**. Keterangan di bawah isian menyebutkan ukuran maksimal dan jenis berkas yang diizinkan.
4. Klik **Unggah**. Muncul pesan **Media diunggah**.

### Batasan

| Batas | Bawaan | Kunci konfigurasi |
|---|---|---|
| Ukuran per berkas | 20 MB | `media.maxFileBytes` |
| Kuota per organisasi | 5 GB (0 = tanpa batas) | `media.tenantQuotaBytes` |
| Masa simpan | 90 hari sejak diterima server (0 = selamanya) | `media.retentionDays` |
| Lokasi penyimpanan | disk lokal server, atau penyimpanan S3/MinIO | `media.storage` |

Jenis berkas yang diizinkan: gambar JPEG (`.jpg` maupun `.jpeg`), PNG, GIF, WebP; video MP4, QuickTime (MOV), 3GPP, WebM; audio MP3, WAV, OGG, AAC, AMR. Server memeriksa isi berkas, bukan hanya nama berkasnya; berkas yang isinya tidak sesuai jenisnya ditolak. Berkas yang melebihi ukuran ditolak dengan pesan **Berkas melebihi batas ...**, dan bila kuota habis muncul **Kuota akun Anda telah tercapai.**

Media yang melewati masa simpan dihapus otomatis. Menghapus perangkat juga menghapus seluruh medianya.

### Media dari alat GPS dan video

- **Foto** dari alat berkamera didukung untuk banyak protokol (antara lain GT06, Teltonika, Meitrack, Ruptela, Jimi, Watch), tergantung apakah adaptor protokolnya mengirim berkas foto. Uji dengan alat Anda sendiri ([Lampiran A](lampiran-a-protokol.md)).
- **Klip video** yang dikirim alat sebagai berkas disimpan bila formatnya MP4, QuickTime, 3GPP, atau WebM. Video mentah H.265 dari Teltonika DualCam tidak didukung karena tidak dapat diputar di peramban.
- Setiap berkas yang diterima dari alat juga membuat peristiwa **Media diterima** di **Aktivitas** ([Bab 08](08-aktivitas-event.md)); buat aturan notifikasi jenis **Media diterima** bila ingin diberi tahu ([Bab 10](10-notifikasi.md)). Berkas yang diunggah pengguna tidak membuat peristiwa.
- **Video langsung** (*live streaming*, protokol JT/T 1078) **tidak didukung** di versi ini. Gunakan platform video bawaan vendor alat untuk video langsung.

## Ringkasan

- **Berbagi lokasi**: tautan publik per perangkat atau grup, masa berlaku 1 jam sampai 30 hari, ditampilkan sekali, dapat dicabut seketika, dilengkapi log akses; halaman publik diperbarui setiap 15 detik.
- **Penerusan data** (khusus Administrator): JSON/URL untuk posisi dan peristiwa, TCP/UDP untuk paket mentah; mendukung autentikasi, tanda tangan HMAC, antrean tahan restart, percobaan ulang, dan riwayat pengiriman; alamat privat diblokir kecuali diizinkan.
- **Media**: galeri foto/video/audio per perangkat dengan unggah, unduh, dan hapus; batas 20 MB per berkas, kuota 5 GB, masa simpan 90 hari; tanpa video langsung.

## Lihat juga

- [Bab 04 — Tampilan armada](04-tampilan-armada.md) (tombol **Bagikan** di kartu kendaraan)
- [Bab 10 — Notifikasi](10-notifikasi.md) (kanal **Webhook**)
- [Bab 14 — Pesanan](14-pesanan.md)
- [Bab 21 — Operasional](21-operasional.md) (cadangan dan penyimpanan)
- [Lampiran D — Konfigurasi](lampiran-d-konfigurasi.md)
