# Bab 19 — Administrasi server

Di bab ini Anda akan belajar memakai setiap halaman di menu **Admin**: mengubah pengaturan seluruh server, mengelola listener protokol dan port, memantau koneksi alat, memeriksa dan memutar ulang paket mentah, mendaftarkan perangkat tak dikenal, mengaktifkan atau menonaktifkan modul, membaca log audit, memantau statistik dan kesehatan, menjalankan tugas terjadwal dan mengelola outbox, membuat serta memulihkan cadangan, dan mengelola tenant. Bab ini ditujukan untuk Administrator server; pemeliharaan rutin (jadwal cadangan, upgrade, pemantauan dari luar) dibahas di [Bab 21](21-operasional.md).

> **Hak akses:** Semua halaman di menu **Admin** hanya untuk **Administrator server**, kecuali **Log audit** yang juga dapat dibuka **Administrator** tenant (hanya untuk tenant-nya sendiri). Server selalu memeriksa ulang hak akses setiap permintaan.

## Membuka menu Admin

1. Di sidebar, pada kelompok **Sistem**, klik **Admin**.
2. Halaman Admin terbuka dengan kolom navigasi di sebelah kiri area kerja, berisi sebelas halaman:

| Halaman | Kegunaan |
|---|---|
| **Pengaturan server** | Pengaturan seluruh server yang dapat diubah saat berjalan |
| **Protokol & port** | Listener protokol alat GPS: aktif/nonaktif, port, transport |
| **Koneksi** | Alat yang sedang terhubung saat ini |
| **Inspeksi paket** | Paket mentah terbaru dari alat dan alat dekode terisolasi |
| **Perangkat tak dikenal** | Alat yang terhubung dengan identitas yang belum terdaftar |
| **Modul** | Mengaktifkan/menonaktifkan modul opsional |
| **Log audit** | Catatan tindakan administratif dan perubahan data |
| **Statistik & kesehatan** | Kesehatan server, kesiapan dan penghitung |
| **Tugas & outbox** | Tugas terjadwal dan antrean pemrosesan latar belakang |
| **Cadangan** | Cadangan basis data terenkripsi |
| **Tenant** | Organisasi yang dihosting di server ini |

![Halaman Pengaturan server](img/19-pengaturan-server.png)

*Gambar 19.1 — Halaman **Pengaturan server**: navigasi halaman Admin di kolom kiri, kolom **Cari pengaturan**, deretan tab kelompok (**Perangkat**, **Pencarian alamat**, **Batas**, ...) dengan tab **Perangkat** yang sedang terbuka; tombol **Buang perubahan** dan **Simpan perubahan** di kanan atas.*

Menu yang tidak boleh Anda buka disembunyikan. Administrator tenant hanya melihat **Log audit**.

> **Tips:** Hampir setiap halaman Admin memiliki tombol **Muat ulang** di header. Halaman **Koneksi** dan **Statistik & kesehatan** juga memuat ulang otomatis; sakelar **Muat ulang otomatis setiap 10 dtk** / **Muat ulang otomatis setiap 15 dtk** dapat dimatikan bila Anda ingin membaca data tanpa berubah-ubah.

## Pengaturan server

Halaman ini berisi pengaturan seluruh server yang dapat diubah tanpa mengedit berkas konfigurasi. Teks pengantarnya berbunyi "Konfigurasi seluruh server. Hanya nilai yang diubah yang disimpan." Artinya, pengaturan yang tidak pernah Anda ubah tetap mengikuti nilai bawaan (sebagian berasal dari `config.yaml`, lihat [Lampiran D](lampiran-d-konfigurasi.md#pengaturan-yang-dapat-diubah-dari-antarmuka-saat-berjalan)).

Susunan halaman:

- Kolom **Cari pengaturan** untuk menyaring pengaturan. Selama kolom ini terisi, deretan tab disembunyikan dan hasil dari **semua** kelompok ditampilkan sekaligus, masing-masing di bawah judul kelompoknya.
- Deretan tab, satu per kelompok: **Perangkat**, **Pencarian alamat**, **Batas**, **Peta**, **Saluran notifikasi**, **Pendaftaran**, **Server** dan **Tampilan bawaan**. Hanya kelompok yang dipilih yang ditampilkan. Tab yang berisi perubahan belum tersimpan menampilkan jumlah perubahannya; tab dengan isian tidak valid diberi titik merah. Tab yang terbuka tercatat di alamat halaman (misalnya `/admin/server?group=map`).
- Isian pengaturan kelompok yang dipilih, misalnya **Nama server**, **Zona waktu bawaan** atau **Lintang awal**. Di bawah setiap isian tampil keterangan, nilai bawaan (**Bawaan: ...**) dan nama kunci teknisnya (misalnya `map.defaultLatitude`).
- Tombol **Buang perubahan** dan **Simpan perubahan** di header.

> **Catatan:** Setiap isian menampilkan nama dan keterangan dalam bahasa antarmuka; nama kunci teknis tetap ditampilkan di bawah setiap isian untuk mencocokkan dengan tabel di bawah.

Kelompok pengaturan yang tersedia:

| Kelompok | Kunci | Fungsi |
|---|---|---|
| **Server** | `server.name` | **Nama server**: nama yang tampil di halaman masuk dan di email (bawaan "TrackCore") |
| | `server.announcement` | Pengumuman yang tampil untuk semua pengguna (kosong = tidak ada) |
| | `server.readonly` | Pengguna selain administrator tidak dapat mengubah apa pun |
| | `server.deviceReadonly` | Pengguna selain administrator tidak dapat mengubah perangkat dan grup |
| | `server.limitCommands` | Pengguna selain administrator hanya dapat mengirim perintah tersimpan |
| | `server.disableReports` | Sembunyikan laporan untuk pengguna selain administrator |
| **Pendaftaran** | `registration` | **Pendaftaran mandiri**: izinkan pendaftaran mandiri pengguna baru |
| | `registration.defaultRole` | **Peran akun baru**: peran untuk pengguna yang mendaftar sendiri: `viewer` (Pemirsa), `operator` (bawaan), `manager`. Peran Administrator tidak pernah diberikan lewat pendaftaran |
| | `registration.tenantId` | **Organisasi untuk akun baru**: tenant penerima pengguna yang mendaftar sendiri (kosong = tenant pertama) |
| **Batas** | `limits.deviceLimit` | **Batas perangkat bawaan**: kuota perangkat bawaan untuk pengguna baru (-1 = tanpa batas) |
| | `limits.userLimit` | **Batas pengguna bawaan**: jumlah pengguna bawaan yang boleh dibuat manajer baru (-1 = tanpa batas) |
| **Perangkat** | `device.defaultAttributes` | **Atribut perangkat bawaan**: atribut bawaan yang diwarisi semua perangkat (nilai di grup/perangkat menang), dalam format JSON |
| **Peta** | `map.defaultLatitude`, `map.defaultLongitude`, `map.defaultZoom` | Titik tengah dan zoom awal peta |
| | `map.tileUrl`, `map.styleUrl`, `map.attribution` | Alamat ubin raster, gaya vektor (menggantikan ubin bila diisi) dan teks atribusi |
| | `map.layers` | **Lapisan peta dasar**: ID peta dasar yang ditawarkan (dari katalog `map.basemaps`, ditambah `tiles`/`style` untuk `map.tileUrl`/`map.styleUrl`), satu ID per baris sesuai urutan; ID pertama menjadi bawaan. Kosong = semua peta dasar ditawarkan |
| | `map.clustering` | **Kelompokkan penanda**: kelompokkan penanda kendaraan yang berdekatan di peta langsung |
| | `map.overlayUrl`, `map.poiLayer` | Lapisan ubin tambahan dan lapisan POI (KML/GeoJSON) opsional |
| **Pencarian alamat** | `geocoder.enabled`, `geocoder.provider`, `geocoder.url`, `geocoder.language`, `geocoder.onRequest` | Pencarian alamat dari koordinat; menimpa nilai di berkas konfigurasi |
| **Tampilan bawaan** | `ui.language`, `ui.timezone`, `ui.speedUnit`, `ui.distanceUnit`, `ui.volumeUnit`, `ui.coordinateFormat`, `ui.theme`, `ui.dateFormat`, `ui.hour12` | Nilai bawaan preferensi pengguna (bawaan: `en`, `UTC`, `kmh`, `km`, `ltr`, `dd`, `system`, `YYYY-MM-DD`, jam 24) |
| | `ui.forceSettings` | Nilai bawaan server menimpa preferensi setiap pengguna |
| **Saluran notifikasi** | `notificator.types` dan kunci `notificator.pushover.*`, `notificator.firebase.*`, `notificator.traccar.*`, `notificator.whatsapp.*`, `notificator.telegram.proxy.url`, `sms.aws.*` | Saluran notifikasi tambahan dan kredensialnya ([Bab 10](10-notifikasi.md)) |

![Tab Peta di Pengaturan server](img/19-pengaturan-server-peta.png)

*Gambar 19.2 — Tab **Peta** di **Pengaturan server** (termasuk **Kelompokkan penanda** dan **Lapisan peta dasar**). Di bawah setiap isian tampil keterangan, **Bawaan: ...** dan nama kuncinya, misalnya `map.defaultZoom`.*

### Langkah-langkah: mengubah pengaturan server

1. Buka **Admin → Pengaturan server**.
2. Ketik sebagian nama di **Cari pengaturan** (misalnya `timezone`), atau klik tab kelompoknya.
3. Ubah nilainya. Sakelar dipakai untuk ya/tidak, daftar pilihan untuk nilai tetap, dan kotak teks untuk teks/angka/JSON. Jumlah perubahan tampil sebagai **Perubahan belum disimpan: N**.
4. Klik **Simpan perubahan**. Bila berhasil, muncul pesan **Pengaturan server disimpan.**

Hal yang perlu diketahui:

- Penyimpanan bersifat **semua atau tidak sama sekali**: bila satu nilai tidak valid, tidak ada yang disimpan. Isian yang salah ditandai dan muncul pesan **Perbaiki pengaturan yang ditandai sebelum menyimpan.** Bila isian yang salah ada di tab lain, halaman otomatis pindah ke tab tersebut dan kursor diletakkan di isian itu.
- Bila tidak ada yang berubah, muncul **Tidak ada perubahan untuk disimpan.**
- **Buang perubahan** mengembalikan semua isian ke nilai tersimpan.
- Bila Anda meninggalkan halaman dengan perubahan yang belum disimpan, muncul dialog **Buang perubahan yang belum disimpan?** dengan tombol **Buang dan tinggalkan**.
- Setiap pengaturan yang diubah tercatat di **Log audit** (tindakan `settings.update`, berisi nilai lama dan baru).

> **Tips:** Untuk tim di Indonesia, atur `ui.language` ke `id` dan `ui.timezone` ke `Asia/Jakarta` (atau `Asia/Makassar`/`Asia/Jayapura` sesuai lokasi). Pengguna tetap dapat mengubah preferensinya sendiri di **Pengaturan → Akun**, kecuali `ui.forceSettings` dinyalakan.

### Langkah-langkah: mengembalikan pengaturan ke nilai bawaan

Pengaturan yang pernah disimpan diberi lencana **Diubah** (arahkan kursor untuk melihat waktu perubahannya).

1. Klik **Gunakan bawaan** di samping isian tersebut. Keterangan isian menampilkan **Kembali ke nilai bawaan saat disimpan**.
2. Klik **Simpan perubahan**.

### Pengaturan rahasia (hanya tulis)

Beberapa isian di kelompok **Saluran notifikasi** berisi rahasia, misalnya token Pushover, akun layanan Firebase, kunci relay Traccar, token WhatsApp, proksi Telegram dan kunci rahasia SMS AWS. Nilainya **tidak pernah ditampilkan kembali**:

- Bila sudah ada nilai, keterangan menampilkan **Nilai sudah tersimpan. Masukkan nilai baru untuk menggantinya.** dan isian berisi teks bantu **Tidak berubah (hanya tulis)**. Biarkan kosong untuk mempertahankan nilai lama.
- Bila belum ada, keterangan menampilkan **Belum ada nilai tersimpan.**
- Di log audit, nilai rahasia dicatat sebagai `[REDACTED]`.

## Protokol & port

Halaman ini menampilkan listener protokol alat GPS. Teks pengantarnya: "Listener protokol perangkat. Mengubah listener akan memulai ulang listener tersebut; perangkat yang terhubung akan menyambung ulang."

TrackCore mengenal 268 protokol dari katalog Traccar. **41 di antaranya diimplementasikan** (memiliki adaptor TrackCore dan dapat diaktifkan); sisanya hanya tercatat sebagai inventaris. Daftar protokol yang didukung ada di [Lampiran A](lampiran-a-protokol.md).

Bagian atas halaman berisi kolom **Cari protokol** (nama, ID atau nomor port), pilihan tampilan **Diimplementasikan** (bawaan), **Hanya inventaris** atau **Semua protokol**, dan jumlah protokol yang tampil.

![Halaman Protokol & port](img/19-protokol.png)

*Gambar 19.3 — Halaman **Protokol & port** dengan tampilan **Diimplementasikan** (41 protokol, urut abjad). Protokol yang belum diaktifkan menampilkan **Nonaktif** dan sumber **Bawaan**; protokol aktif (misalnya GT06, lebih ke bawah) menampilkan **Aktif**, listener **Berjalan** dan sumber **Berkas konfigurasi**. Ikon pensil di ujung baris membuka dialog ubah.*

Kolom tabel:

| Kolom | Keterangan |
|---|---|
| **Protokol** | Nama dan ID protokol. Protokol tanpa adaptor diberi lencana **Hanya inventaris**. |
| **Port** | Port yang dipakai. |
| **Transport** | TCP, UDP dan/atau HTTP. |
| **Aktif** | **Aktif** atau **Nonaktif**. |
| **Listener** | Status listener (misalnya **Berjalan**), alamat yang didengarkan, dan pesan galat bila listener gagal. |
| **Sesi** | Jumlah sesi alat yang terhubung. |
| **Sumber** | Asal pengaturan: **Bawaan**, **Berkas konfigurasi** (dari `config.yaml`) atau **Diubah di sini** (dari halaman ini). |

### Langkah-langkah: mengubah protokol

1. Buka **Admin → Protokol & port**.
2. Klik baris protokol, atau ikon pensil **Ubah {nama}** di ujung baris. Dialog **Ubah {nama}** terbuka.
3. Baca peringatan: "Menyimpan akan memulai ulang listener ini. Perangkat yang terhubung akan terputus dan harus menyambung ulang."
4. Atur isian:

   | Isian | Keterangan |
   |---|---|
   | **Aktif** | Nyalakan untuk membuka listener, matikan untuk menutupnya. |
   | **Port** | Nomor port 1–65535. |
   | **Transport** | Centang transport yang dipakai (hanya transport yang didukung protokol tersebut yang tampil). Minimal satu. |

   Di bawah isian ada bagian yang dapat dibuka **Catatan teknis pengembang** berisi hasil uji kesesuaian adaptor protokol dengan Traccar dan keterbatasannya. Catatan ini berasal dari server, hanya tersedia dalam bahasa Inggris, dan tertutup secara bawaan; protokol kandidat (tanpa adaptor) tidak menampilkannya.

5. Klik **Simpan**. Bila berhasil, muncul pesan **Protokol {nama} diperbarui. Listener sedang dimulai ulang.**

![Dialog ubah protokol](img/19-ubah-protokol.png)

*Gambar 19.4 — Dialog **Ubah GT06**: peringatan bahwa listener akan dimulai ulang, sakelar **Aktif**, isian **Port**, kotak centang **Transport**, catatan teknis protokol, serta tombol **Batal** dan **Simpan**.*

Perubahan hanya disimpan bila listener berhasil dibuka di port baru. Bila port sudah dipakai, perubahan ditolak dengan pesan seperti **Port {port} sudah dipakai oleh listener atau proses lain.** Protokol yang hanya inventaris menampilkan catatan **Belum ada adaptor TrackCore untuk protokol ini, sehingga tidak dapat diaktifkan.** Setiap perubahan tercatat di log audit.

> **Perhatian:** Halaman ini mengubah listener di dalam TrackCore, tetapi **tidak** mengubah pemetaan port container Docker maupun firewall. Setelah mengaktifkan protokol atau mengganti port, perbarui juga `compose.yaml` dan firewall, lalu jalankan `docker compose up -d` (lihat [Bab 01](01-instalasi.md#membuka-port-alat-gps)). Bila tidak, alat dari luar tidak dapat menjangkau port tersebut.

## Koneksi

Halaman **Koneksi** menampilkan alat yang sedang terhubung ke listener protokol ("Perangkat yang sedang terhubung ke listener protokol."). Halaman memuat ulang otomatis setiap 10 detik.

Ringkasan gateway di bagian atas:

| Angka | Arti |
|---|---|
| **Sesi** | Jumlah koneksi alat yang terbuka |
| **Perangkat online** | Jumlah perangkat yang sedang online |
| **Antrean ingest** | Isi antrean pemrosesan data masuk / kapasitasnya. Angka yang terus mendekati kapasitas menandakan server kewalahan. |
| **Dikarantina** | Jumlah identitas tak dikenal yang sedang dikarantina |
| **Protokol berjalan** | Protokol yang listenernya aktif |

![Halaman Koneksi](img/19-koneksi.png)

*Gambar 19.5 — Halaman **Koneksi**: ringkasan **Sesi**, **Perangkat online**, **Antrean ingest**, **Dikarantina** dan **Protokol berjalan**, filter, sakelar muat ulang otomatis, dan tabel koneksi (di sini kosong: **Tidak ada koneksi aktif**).*

Tabel koneksi dapat disaring dengan **Cari koneksi** (identitas, alamat, nama perangkat, protokol) dan pilihan protokol (**Semua protokol**). Kolomnya: **Perangkat** (nama dan IMEI/ID), **Protokol** (beserta transport), **Status**, **Alamat remote** (alamat IP dan port alat), **Lalu lintas** (byte masuk/keluar dan jumlah frame), **Terhubung** dan **Terakhir terlihat**. Di atas tabel tampil **Koneksi aktif: N** dan waktu pembaruan terakhir.

> **Tips:** Bila pengguna melaporkan kendaraan **Offline**, cari IMEI-nya di halaman ini. Bila tidak ada koneksi, masalahnya ada di alat atau jaringan seluler (APN, alamat server, port). Bila ada koneksi tetapi posisi tidak bertambah, periksa **Inspeksi paket**.

> **Catatan:** Alat yang terhubung lewat proksi TCP/UDP (misalnya nginx *stream*) tampil dengan alamat proksi di **Alamat remote**.

## Inspeksi paket

Halaman **Inspeksi paket** menampilkan "Paket mentah terbaru yang ditangkap gateway (retensi terbatas dan disamarkan)." Tangkapan paket aktif secara bawaan (`gateway.capturePackets`), disimpan 24 jam (`gateway.captureRetention`) dan dibatasi 1.024 byte per paket (`gateway.captureMaxBytes`); paket yang lebih panjang diberi lencana **Tangkapan terpotong**.

### Langkah-langkah: mencari paket dari satu alat

1. Buka **Admin → Inspeksi paket**.
2. Di baris filter, pilih **Protokol** (atau biarkan **Semua protokol**), isi **Identitas perangkat** (IMEI/ID alat) bila perlu, dan pilih **Batas** (50, 100 atau 500).
3. Klik **Tampilkan paket**.
4. Tabel menampilkan paket terbaru lebih dulu dengan kolom **Waktu**, **Protokol**, **Identitas perangkat**, **Arah** (**Diterima** dari alat atau **Dikirim** ke alat), **Transport**, **Alamat remote** dan **Panjang**. Klik **Muat lebih banyak** di bawah tabel untuk paket yang lebih lama.
5. Klik satu baris untuk membuka dialog **Detail paket**: berisi data paket dan **Hex dump** (isi paket dalam heksadesimal).
6. Di dialog, klik **Salin hex** untuk menyalin isi paket, atau **Putar ulang paket ini** untuk mendekodenya.

![Halaman Inspeksi paket](img/19-inspeksi-paket.png)

*Gambar 19.6 — Halaman **Inspeksi paket**: filter **Protokol**, **Identitas perangkat**, **Batas** dan tombol **Tampilkan paket**, lalu daftar paket dengan arah **Diterima**/**Dikirim**.*

### Langkah-langkah: memutar ulang (mendekode) paket

Panel **Putar ulang paket** di bagian bawah halaman "Dekode paket mentah secara terisolasi. Tidak ada yang disimpan dan status perangkat tidak berubah." Fitur ini berguna untuk menguji apakah data dari alat jenis baru dapat dibaca TrackCore, atau untuk menyelidiki mengapa sebuah paket tidak menghasilkan posisi.

![Panel Putar ulang paket](img/19-replay-paket.png)

*Gambar 19.7 — Di bawah daftar paket tampil jumlah baris dan tombol **Muat lebih banyak**, lalu panel **Putar ulang paket**: pilih **Protokol**, tempel **Paket (hex)**, lalu klik **Dekode**; hasilnya tampil di **Hasil dekode**.*

1. Pilih **Protokol**.
2. Tempel data paket di **Paket (hex)**. Spasi boleh ada, tetapi jumlah karakter heksadesimal harus genap. Bila Anda memakai **Putar ulang paket ini** dari dialog detail, protokol dan hex sudah terisi.
3. Klik **Dekode**.
4. Baca **Hasil dekode**:
   - **Frame terdekode: N · Posisi: N** — jumlah frame dan posisi yang berhasil dibaca.
   - **Teridentifikasi sebagai {id}** — identitas alat yang dibaca dari paket.
   - **Kesalahan dekoder: ...** — bila dekoder gagal.
   - **Sisa yang tidak terdekode: ...** — byte yang tersisa.
   - **Hasil mentah** — hasil lengkap dalam format JSON.
   - **Dekoder tidak menghasilkan data.** — bila tidak ada yang terbaca.

Pemutaran ulang dibatasi (64 KiB, 256 frame, 5 detik) dan setiap pemakaiannya tercatat di log audit.

> **Catatan:** Paket di inspektur dapat disamarkan (misalnya identitas alat bila protokol diberi opsi `captureMask`) atau terpotong. Memutar ulang paket seperti itu dapat menghasilkan identitas yang berbeda atau galat dekode, meskipun paket aslinya benar.

## Perangkat tak dikenal

Halaman ini menampilkan upaya koneksi dengan identitas yang belum terdaftar. Alat seperti ini ditolak: koneksinya ditutup tanpa balasan, sehingga datanya tidak disimpan. Karantina bersifat sementara, bukan "sampai didaftarkan": setelah 20 percobaan (`gateway.quarantineAfter`), identitas (atau alamat asal yang mencoba banyak identitas) **dikarantina** selama 15 menit (`gateway.quarantineDuration`) agar tidak membebani server. Mendaftarkan atau menghapus entri langsung mencabut karantina.

Kolom tabel: **Identitas** (IMEI/ID alat), **Protokol**, **Alamat remote**, **Percobaan**, **Pertama terlihat**, **Terakhir terlihat** dan **Dikarantina** (lencana; arahkan kursor untuk melihat **Dikarantina hingga {waktu}**).

![Halaman Perangkat tak dikenal](img/19-perangkat-tak-dikenal.png)

*Gambar 19.8 — Halaman **Perangkat tak dikenal** dalam keadaan kosong (**Tidak ada perangkat tak dikenal**), dengan teks pengantar tentang karantina. Bila ada alat tak dikenal, setiap baris memiliki tombol **Daftarkan** dan menu tindakan.*

### Langkah-langkah: mendaftarkan perangkat tak dikenal

1. Buka **Admin → Perangkat tak dikenal**.
2. Pada baris alat, klik **Daftarkan** (atau menu tindakan baris → **Daftarkan**). Dialog **Daftarkan {identitas}** terbuka.
3. Pilih **Tenant** tujuan. Bila server hanya punya satu tenant, pilihan ini terisi otomatis.
4. Isi **Nama perangkat** bila perlu (terisi awal dengan identitas alat).
5. Klik **Daftarkan**. Muncul pesan **Perangkat {nama} terdaftar.**, baris hilang dari daftar dan karantina dicabut.
6. Buka **Perangkat** di tenant tersebut untuk melengkapi data perangkat ([Bab 03](03-perangkat-gps.md)).

> **Catatan:** Isian **Nama perangkat** menjadi nama perangkat baru (bila dikosongkan, identitas alat dipakai sebagai nama). Perangkat dibuat di tenant yang dipilih tanpa tautan ke pengguna mana pun: administrator tenant langsung melihatnya, pengguna lain perlu ditautkan lewat **Koneksi**.

### Langkah-langkah: menghapus dari daftar

1. Pada baris alat, buka menu tindakan baris → **Hapus**.
2. Konfirmasi di dialog **Hapus perangkat tak dikenal?** dengan **Hapus**.

Identitas dihapus dari daftar dan karantinanya dicabut. Bila alat itu tersambung lagi, ia akan muncul kembali. Data perangkat tak dikenal yang tidak terlihat selama 30 hari dihapus otomatis.

> **Tips:** Bila semua alat baru memang harus diterima otomatis, administrator sistem dapat menyalakan `tracking.registerUnknown` dengan tenant tujuan `tracking.defaultTenant` di berkas konfigurasi ([Lampiran D](lampiran-d-konfigurasi.md#tracking--pelacakan)). Pertimbangkan risikonya: alat mana pun yang mengetahui alamat server akan terdaftar.

## Modul

TrackCore tersusun atas modul. Halaman **Modul** menampilkan "Modul opsional dapat diaktifkan atau dinonaktifkan. Dependensi divalidasi dan perubahan berlaku setelah dimulai ulang."

Setiap modul tampil dengan:

- nama/ID modul dan lencana **Wajib** (tidak dapat dinonaktifkan), **Dikunci oleh konfigurasi**, **Perlu dimulai ulang** atau **Tidak berjalan**;
- deskripsi singkat dalam bahasa antarmuka;
- **Versi {versi}**, **Bergantung pada: ...** dan **Dibutuhkan oleh: ...**;
- sakelar dengan label **Hidup**/**Mati** di sebelah kanan.

![Halaman Modul](img/19-modul.png)

*Gambar 19.9 — Halaman **Modul**: setiap modul dengan nama (misalnya **Administrasi**) dan ID-nya (`admin`), lencana **Wajib**, deskripsi, versi, ketergantungan (**Bergantung pada**, **Dibutuhkan oleh**) dan sakelar **Hidup**/**Mati** di kanan.*

Modul wajib (misalnya `admin`, `devices`, `gateway`, `identity`, `platform`, `positions`) tidak dapat dimatikan. Modul opsional antara lain `attributes`, `calendars`, `commands`, `drivers`, `events`, `forwarding`, `geofences`, `maintenance`, `media`, `notifications`, `orders`, `poi`, `reports`, `sharing`, `simulator`, `trips`.

### Langkah-langkah: menonaktifkan atau mengaktifkan modul

1. Buka **Admin → Modul**.
2. Klik sakelar pada modul yang diinginkan.
3. Bila berhasil, muncul pesan **{nama} dinonaktifkan. Perlu dimulai ulang.** (atau **diaktifkan**). Modul diberi lencana **Perlu dimulai ulang** dan keterangan **Setelah restart: Aktif/Nonaktif**, dan di atas daftar tampil spanduk **Mulai ulang TrackCore untuk menerapkan perubahan modul.**
4. Jalankan ulang TrackCore dari server:

   ```sh
   docker compose restart trackcore
   ```

   Halaman ini **tidak** memiliki tombol untuk memulai ulang server; start ulang dilakukan oleh administrator sistem.
5. Setelah start ulang, klik **Muat ulang** dan pastikan lencana **Perlu dimulai ulang** hilang.

Bila perubahan melanggar ketergantungan, muncul kotak galat **{nama} tidak dapat diubah** dengan penjelasan, misalnya **Nonaktifkan modul berikut terlebih dahulu: ...** (modul lain masih membutuhkannya) atau **Aktifkan modul berikut terlebih dahulu: ...**. Modul yang dikunci di berkas konfigurasi (`modules:`) menampilkan "Dikunci di berkas konfigurasi (modules.{id}); tidak dapat diubah di sini."

> **Perhatian:** Menonaktifkan modul mematikan fiturnya untuk **semua tenant** setelah start ulang (misalnya mematikan `forwarding` menghentikan semua penerusan data). Lakukan di luar jam sibuk dan beri tahu pengguna.

## Log audit

**Log audit** berisi "Catatan tindakan administratif dan perubahan data", misalnya login, perubahan perangkat, perubahan pengaturan, cadangan dan pemulihan. Administrator tenant melihat entri tenant-nya; Administrator server melihat semua entri, termasuk entri tingkat server.

Filter di bagian atas:

| Filter | Keterangan |
|---|---|
| **Rentang waktu**, **Dari**, **Sampai** | Bawaan **7 hari terakhir**; maksimum 366 hari. |
| **Tindakan** | Nama tindakan persis, misalnya `device.update`, atau awalan dengan bintang, misalnya `backup.*`. |
| **Pelaku** | Pengguna tertentu, atau **Siapa saja**. |
| **Hasil** | **Berhasil**, **Ditolak**, **Gagal**, atau **Semua hasil**. |

![Halaman Log audit](img/19-log-audit.png)

*Gambar 19.10 — Halaman **Log audit**: filter **Rentang waktu** (**Dari**/**Sampai**), **Tindakan**, **Pelaku** dan **Hasil**, lalu daftar entri terbaru di atas. Akses lewat tautan berbagi tampil sebagai pelaku **Tautan berbagi: {nama} (dibuat oleh {email})**.*

Kolom tabel: **Waktu**, **Pelaku**, **Tindakan**, **Hasil**, **Objek** (jenis dan ID objek) dan **Alamat** (alamat IP). Entri terbaru tampil paling atas; klik **Muat lebih banyak** untuk entri yang lebih lama. Klik satu baris untuk membuka dialog **Entri audit** yang berisi rincian lengkap, termasuk **ID permintaan** dan **Detail** dalam format JSON.

Contoh tindakan yang sering dicari:

| Tindakan | Arti |
|---|---|
| `session.login` | Pengguna masuk |
| `settings.update` | Pengaturan server diubah |
| `module.enable`, `module.disable` | Modul diaktifkan/dinonaktifkan |
| `job.run` | Tugas dijalankan manual |
| `outbox.requeue` | Pesan outbox gagal diantrekan ulang |
| `backup.create`, `backup.download`, `backup.delete`, `backup.restore` | Cadangan dibuat, diunduh, dihapus, dipulihkan |
| `tenant.delete` | Tenant dihapus |

> **Tips:** Saat pengguna melaporkan galat yang menampilkan **ID permintaan**, cocokkan dengan **ID permintaan** di entri audit atau di log server.

> **Catatan:** Log audit tidak pernah dihapus otomatis. Arsipkan secara manual bila kebijakan perusahaan mengharuskan ([Bab 21](21-operasional.md#retensi-data)).

## Statistik & kesehatan

Halaman ini menampilkan "Kesehatan, kesiapan, dan penghitung runtime instans TrackCore ini." dan memuat ulang otomatis setiap 15 detik.

![Halaman Statistik & kesehatan](img/19-kesehatan.png)

*Gambar 19.11 — Halaman **Statistik & kesehatan**: **Status keseluruhan** dan **Kesiapan** (**Basis data**, **Listener perangkat**, **Migrasi basis data**) di atas, lalu tabel **Komponen** (basis data dan setiap modul, misalnya **Modul Fondasi**).*

Bagian-bagian halaman:

1. **Status keseluruhan** — **OK**, **Menurun** atau **Mati**, beserta daftar **Masalah** (atau **Tidak ada masalah yang dilaporkan.**).
2. **Kesiapan** — **Siap** atau **Belum siap**, dengan hasil pemeriksaan basis data, listener dan migrasi (sama dengan `/readyz`).
3. **Komponen** — tabel berisi **Komponen**, **Status**, **Pesan** dan **Latensi**: **Basis data** (misalnya "0 dari 30 koneksi digunakan" dan latensinya), satu baris **Modul {id}** per modul (misalnya **Berjalan**), dan disk **Disk (data)**, **Disk (backups)** serta **Disk (media)** dengan sisa ruang "... kosong dari ... (... %)" dan foldernya. Disk dengan sisa di bawah 10 % ditandai **Peringatan**.
4. **Statistik** — periode 30 hari terakhir: **Tenant**, **Perangkat**, **Perangkat online**, **Pesan tersimpan**, serta data runtime **Versi**, **Versi Go**, **Waktu aktif**, **Goroutine**, **CPU**, **Heap terpakai**, **Memori dipesan**, **Pesan outbox diproses** dan **Kegagalan outbox**.
5. **Aktivitas harian** — tabel per hari: **Hari**, **Perangkat aktif** dan **Pesan tersimpan**.

> **Tips:** Setelah pemulihan cadangan, bandingkan angka **Perangkat** dan **Pesan tersimpan** di sini dengan kondisi sebelum pemulihan.

> **Catatan:** Statistik tidak mencakup jumlah pengguna, email/SMS terkirim atau permintaan geocoder. Untuk angka-angka seperti itu gunakan metrik Prometheus ([Bab 21](21-operasional.md#pemantauan)).

## Tugas & outbox

Halaman ini memiliki dua tab: **Tugas terjadwal** dan **Outbox**.

### Tab Tugas terjadwal

Menampilkan tugas latar belakang TrackCore, misalnya penghapusan data lama, pengecekan perangkat offline, laporan terjadwal dan cadangan terjadwal. Kolom tabel:

| Kolom | Keterangan |
|---|---|
| **Tugas** | Nama tugas dalam bahasa antarmuka (misalnya **Partisi dan retensi posisi**) dengan nama teknisnya di bawahnya (misalnya `positions.partitions`). Setiap tugas bawaan punya nama terjemahan, misalnya **Tandai perangkat yang diam sebagai offline** (`events.offline-timeout`) atau **Kirim ulang notifikasi yang gagal** (`notifications.retry`). |
| **Jadwal** | **Setiap {durasi}**, atau **Nonaktif** |
| **Terakhir dijalankan** / **Berikutnya** | Waktu relatif; **Belum pernah** bila belum pernah berjalan |
| **Status** | Status jalan terakhir, misalnya **Berhasil** atau **Gagal** |
| **Jumlah jalan** | Berapa kali tugas telah berjalan |
| **Durasi terakhir** | Lama jalan terakhir (milidetik) |
| **Galat terakhir** | Pesan galat bila jalan terakhir gagal |

![Halaman Tugas & outbox](img/19-tugas-outbox.png)

*Gambar 19.12 — Tab **Tugas terjadwal** di halaman **Tugas & outbox**: nama tugas (misalnya **Retensi statistik** dengan nama teknis `admin.stats-retention` di bawahnya), **Jadwal** (misalnya **Setiap 1 j**), **Terakhir dijalankan**, **Berikutnya**, **Status**, **Jumlah jalan** dan **Durasi terakhir**.*

### Langkah-langkah: menjalankan tugas sekarang

1. Buka tab **Tugas terjadwal**.
2. Klik **Jalankan sekarang** pada baris tugas.
3. Konfirmasi dialog **Jalankan tugas {nama} sekarang?** dengan **Jalankan sekarang**. Untuk tugas yang menghapus data (retensi, pembersihan, partisi posisi, `admin.backup`) dialog memperingatkan bahwa data dapat terhapus dan tombol baru aktif setelah Anda mengetik nama teknis tugas.
4. Tugas dijalankan langsung dan halaman menunggu sampai selesai. Muncul pesan **Tugas {nama} selesai: {status}.**, atau **Tugas {nama} tidak dijalankan: {status}.** bila tugas sedang dijalankan oleh instans lain.

> **Perhatian:** Tugas penghapusan (misalnya `positions.partitions`, `media.retention`) langsung menghapus data yang sudah melewati batas retensi, dan `admin.backup` langsung membuat cadangan serta memangkas cadangan lama sesuai `backup.keep`.

### Tab Outbox

**Outbox** adalah antrean tahan lama di basis data tempat pekerjaan latar belakang (misalnya notifikasi, penerusan data, peristiwa, statistik) menunggu diproses. Bila sebuah pesan terus gagal sampai batas percobaan, pesan itu berstatus "mati" dan berhenti dicoba.

Di atas tabel tampil **Diproses sejak mulai: N · gagal: N**. Kolom tabel:

| Kolom | Keterangan |
|---|---|
| **Konsumen** | Nama pemroses, misalnya `admin.stats` |
| **Tertunda** | Pesan menunggu diproses |
| **Sedang diproses** | Pesan yang sedang dikerjakan |
| **Mati** | Pesan yang gagal permanen (ditandai mencolok bila lebih dari 0) |
| **Jeda** | Umur pesan tertua yang belum diproses |

Bila tidak ada pesan tertunda atau gagal, tab menampilkan **Outbox kosong**.

### Langkah-langkah: mengantrekan ulang pesan yang gagal

Lakukan setelah penyebab kegagalan diperbaiki (misalnya server email atau alamat webhook sudah kembali normal).

1. Buka tab **Outbox**.
2. Pada konsumen dengan angka **Mati** lebih dari 0, klik **Antrekan ulang yang gagal**.
3. Konfirmasi di dialog **Antrekan ulang pesan yang gagal?**.
4. Muncul pesan **Pesan gagal diantrekan ulang untuk {konsumen}.** Pesan-pesan itu kembali berstatus tertunda dan dicoba lagi.

## Cadangan

Halaman **Cadangan** menampilkan "Cadangan basis data yang tersimpan di server." Setiap cadangan adalah hasil `pg_dump` seluruh basis data yang dienkripsi (AES-256-GCM) dengan frasa sandi cadangan. Media dan berkas konfigurasi **tidak** termasuk ([Bab 21](21-operasional.md#cadangan-terjadwal)).

Kolom tabel: **Nama** (misalnya `trackcore-20261127T020000Z.tcbk`, waktu dalam UTC), **Ukuran**, **Dibuat** dan **SHA-256** (*checksum* berkas terenkripsi, untuk memeriksa salinan di luar server). Cadangan terbaru tampil paling atas. Bila belum ada, tabel menampilkan **Belum ada cadangan**.

![Halaman Cadangan](img/19-cadangan.png)

*Gambar 19.13 — Halaman **Cadangan** sebelum ada cadangan (**Belum ada cadangan**), dengan tombol **Muat ulang** dan **Buat cadangan** di kanan atas.*

### Langkah-langkah: membuat cadangan

1. Buka **Admin → Cadangan**.
2. Klik **Buat cadangan** di header.
3. Tunggu sampai muncul pesan **Pencadangan dimulai.** dan berkas baru tampil di tabel (klik **Muat ulang** bila perlu).

Bila muncul kotak **Cadangan belum dikonfigurasi: atur backup.passphrase di konfigurasi server.**, frasa sandi cadangan belum diatur di server ([Bab 01](01-instalasi.md#cadangan-pertama)). Hanya satu cadangan atau pemulihan yang dapat berjalan sekaligus; permintaan kedua ditolak sampai yang pertama selesai.

### Langkah-langkah: mengunduh cadangan

1. Klik **Unduh** pada baris cadangan (atau menu tindakan baris → **Unduh**).
2. Simpan berkas `.tcbk` di lokasi aman di luar server. Berkas tetap terenkripsi dan hanya dapat dipulihkan dengan frasa sandi yang sama.

Setiap unduhan tercatat di log audit.

### Langkah-langkah: memulihkan cadangan

> **Perhatian:** Pemulihan **mengganti SELURUH data** semua tenant dengan isi cadangan dan tidak dapat dibatalkan. Data yang masuk setelah cadangan dibuat akan hilang. Lakukan di jadwal pemeliharaan dan buat cadangan baru dari kondisi saat ini terlebih dahulu.

1. Umumkan pemeliharaan kepada pengguna.
2. Klik **Buat cadangan** untuk menyimpan kondisi saat ini.
3. Pada baris cadangan yang ingin dipulihkan, buka menu tindakan baris → **Pulihkan**.
4. Dialog **Pulihkan cadangan?** menjelaskan: "Memulihkan "{nama}" akan mengganti SELURUH data saat ini dengan isi cadangan. Tindakan ini tidak dapat dibatalkan. Server mungkin dimulai ulang dan semua pengguna akan keluar."
5. Ketik frasa konfirmasi persis seperti yang diminta (**Ketik "RESTORE {nama}" untuk mengonfirmasi**), misalnya:

   ```
   RESTORE trackcore-20261126T020000Z.tcbk
   ```

6. Klik **Pulihkan**. Server mendekripsi dan memverifikasi seluruh berkas terlebih dahulu; bila berkas rusak atau frasa sandi salah, pemulihan ditolak dan basis data tidak tersentuh. Pemulihan berjalan dalam satu transaksi.
7. Setelah selesai, muncul pesan **Cadangan dipulihkan dalam {durasi}. Restart TrackCore sekarang.**
8. Minta administrator sistem menjalankan ulang server:

   ```sh
   docker compose restart trackcore
   ```

   Saat start, cadangan dari versi lama otomatis dimigrasikan ke skema terbaru.
9. Masuk kembali, periksa **Statistik & kesehatan** dan pastikan **Log audit** berisi entri `backup.restore`.

### Langkah-langkah: menghapus cadangan

1. Buka menu tindakan baris → **Hapus**.
2. Konfirmasi dialog **Hapus item?** ("Hapus cadangan "{nama}"? Tindakan ini tidak dapat dibatalkan.") dengan **Hapus**. Muncul pesan **Cadangan dihapus.**

## Tenant

Halaman **Tenant** menampilkan "Organisasi yang dihosting di server ini. Data setiap tenant terisolasi." Kolom tabel: **Nama**, **Status** (**Aktif** atau **Ditangguhkan**) dan **Dibuat**. Gunakan **Cari** untuk menyaring.

![Halaman Tenant](img/19-tenant.png)

*Gambar 19.14 — Halaman **Tenant**: tombol **Tambah tenant**, kolom **Cari**, dan tabel **Nama**, **Status**, **Dibuat** dengan menu tindakan di ujung baris.*

### Langkah-langkah: menambah tenant

1. Buka **Admin → Tenant**, klik **Tambah tenant**.
2. Isi formulir:

   | Isian | Keterangan |
   |---|---|
   | **Nama** | Nama organisasi, misalnya "PT Logistik Pamulang". Wajib. |
   | **Status** | **Aktif** atau **Ditangguhkan**. "Pengguna tenant yang ditangguhkan tidak dapat masuk dan perangkatnya tidak diterima." |
   | **Atribut** | Atribut tambahan (kunci–nilai), opsional. |
   | **Email administrator**, **Nama administrator**, **Kata sandi administrator** | Opsional. "Isi ketiga kolom untuk membuat administrator pertama tenant baru." Isi **ketiganya** atau kosongkan semuanya; kata sandi harus memenuhi panjang minimum server. |

3. Klik **Simpan**.

Administrator pertama tenant baru dapat masuk dan membuat pengguna lain di tenant tersebut ([Bab 18](18-pengguna-izin-tenant.md)). Bagian administrator hanya tersedia saat membuat tenant, tidak saat mengubah.

### Langkah-langkah: menangguhkan atau mengubah tenant

1. Pada baris tenant, buka menu tindakan baris → **Ubah**.
2. Ubah **Nama**, **Status** atau **Atribut**, lalu klik **Simpan**.

Menangguhkan tenant langsung memutus sesi penggunanya; alat GPS tenant tersebut tidak diterima selama ditangguhkan.

### Langkah-langkah: menghapus tenant

1. Pada baris tenant, buka menu tindakan baris → **Hapus**.
2. Pada dialog **Hapus organisasi “{nama}”?**, ketik nama tenant lalu klik **Hapus organisasi**.

> **Perhatian:** Menghapus tenant menghapus **permanen** organisasi tersebut beserta seluruh datanya: pengguna, perangkat, posisi, perjalanan, peristiwa, geofence, laporan, media, tautan berbagi dan pengaturan. Penggunanya langsung dikeluarkan. Dialog **Hapus organisasi “{nama}”?** menjelaskan data yang ikut terhapus dan baru mengizinkan **Hapus organisasi** setelah Anda mengetik nama tenant persis. Buat cadangan sebelumnya. Anda tidak dapat menghapus tenant milik akun Anda sendiri. Penghapusan tercatat di log audit (`tenant.delete`).

## Ringkasan

- Menu **Admin** hanya untuk Administrator server; **Log audit** juga untuk Administrator tenant.
- **Pengaturan server** menyimpan hanya nilai yang diubah; **Gunakan bawaan** mengembalikan nilai bawaan; rahasia bersifat hanya tulis.
- **Protokol & port** mengubah listener langsung, tetapi pemetaan port Docker dan firewall tetap harus diubah terpisah.
- **Koneksi**, **Inspeksi paket** dan **Perangkat tak dikenal** adalah alat utama untuk menyelidiki alat yang tidak tampil.
- Perubahan **Modul** berlaku setelah TrackCore dijalankan ulang dari server.
- **Cadangan** dapat dibuat, diunduh dan dipulihkan; pemulihan memerlukan frasa `RESTORE <nama>` dan start ulang.

## Lihat juga

- [Bab 01 — Instalasi & setup awal](01-instalasi.md)
- [Bab 18 — Pengguna, izin & tenant](18-pengguna-izin-tenant.md)
- [Bab 21 — Operasional](21-operasional.md)
- [Bab 24 — Pemecahan masalah](24-pemecahan-masalah.md)
- [Lampiran D — Referensi singkat konfigurasi](lampiran-d-konfigurasi.md)
