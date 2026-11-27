# Bab 08 — Aktivitas / event

Di bab ini Anda akan belajar memakai halaman **Aktivitas**: daftar semua peristiwa (*event*) kendaraan seperti alarm SOS, masuk/keluar geofence, mesin hidup/mati atau melebihi batas kecepatan. Anda juga belajar menyaring daftar, membuka detail peristiwa, memakai pemberitahuan peristiwa baru, dan memahami arti setiap jenis peristiwa beserta kapan server membuatnya.

## Apa itu peristiwa?

**Peristiwa** adalah kejadian penting yang dicatat server dari data alat GPS atau dari pemantauan server sendiri. Contoh: "Truck BSD 01 masuk geofence BSD Office pukul 08.15", "Motor Pamulang 04 mesin mati", atau "Bus Pondok Aren 06 alarm SOS".

Setiap peristiwa disimpan satu kali saja (server mencegah duplikat walaupun data alat terkirim ulang). Peristiwa adalah bahan dasar untuk:

- halaman **Aktivitas** (bab ini);
- penanda peristiwa di **Putar ulang** ([Bab 06](06-riwayat-putar-ulang.md));
- **Notifikasi** web, email, Telegram, dan lain-lain ([Bab 10](10-notifikasi.md)) — notifikasi selalu berawal dari peristiwa;
- laporan **Peristiwa**, **Gabungan** dan **Kunjungan geofence** ([Bab 15](15-laporan.md)).

> **Hak akses:** Semua peran dapat membuka **Aktivitas**, tetapi hanya melihat peristiwa dari perangkat yang ditautkan ke akunnya.

## Halaman Aktivitas

![Halaman Aktivitas](img/08-aktivitas.png)

*Gambar 8.1 — Halaman **Aktivitas** dengan rentang **7 hari terakhir**: filter **Perangkat**, **Jenis** dan **Rentang waktu** di atas, tabel peristiwa (**Waktu**, **Perangkat**, **Jenis** sebagai label berikon, **Detail**) dengan tombol putar ulang di ujung kanan setiap baris.*

Buka menu **Aktivitas** di sidebar. Secara bawaan halaman menampilkan semua peristiwa dari semua perangkat Anda selama **24 jam terakhir**, terbaru di atas.

Kolom tabel:

| Kolom | Keterangan |
|---|---|
| **Waktu** | Tanggal dan jam peristiwa (zona waktu akun Anda). |
| **Perangkat** | Nama kendaraan. |
| **Jenis** | Jenis peristiwa, dengan ikon tingkat kepentingan (lihat di bawah). |
| **Detail** | Ringkasan satu baris, misalnya subjenis alarm ("SOS"), nama geofence, nama item perawatan, kecepatan dan **Batas**, hasil perintah, isi pesan teks, ID pengemudi, atau jarak untuk peristiwa kedekatan. Bila server memakai logika perjalanan lama (`trips.newLogic: false`), peristiwa berhenti akibat celah data diberi keterangan **Tidak ada data diterima**. |

Di ujung kanan setiap baris ada tombol **Tampilkan di putar ulang** yang membuka [Putar ulang](06-riwayat-putar-ulang.md) untuk kendaraan tersebut, dengan periode 15 menit sebelum sampai 15 menit sesudah peristiwa.

**Tingkat kepentingan.** Kolom **Jenis** diberi ikon agar mudah dipindai:

| Ikon | Tingkat | Jenis peristiwa |
|---|---|---|
| Lingkaran dengan tanda seru | Alarm | **Alarm** |
| Segitiga peringatan | Peringatan | **Melebihi batas kecepatan**, **Bahan bakar turun**, **Perangkat offline**, **Perangkat tidak aktif**, **Perlu perawatan**, **Keluar geofence**, **Bergerak tanpa pendamping** |
| Huruf "i" dalam lingkaran | Informasi | Semua jenis lainnya |

Selain ikon, jenis peristiwa ditampilkan sebagai label berwarna lembut menurut kelompoknya (misalnya mulai bergerak/online, tempat dan perintah, lainnya), tetapi ikon dan teks tetap menjadi penanda utama.

Tabel memuat 100 peristiwa sekaligus. Bila masih ada data lebih lama, klik **Muat lebih banyak** di bawah tabel. Klik judul kolom untuk mengurutkan. Di bagian bawah tabel tampil jumlah baris yang dimuat dan pilihan **Kerapatan baris** (**Lega** atau **Rapat**); pilihan ini diingat oleh peramban Anda.

Di ponsel, kolom **Detail** disembunyikan; buka detail peristiwa untuk melihat isinya.

## Menyaring peristiwa

### Langkah-langkah: mencari peristiwa tertentu

1. Pada **Perangkat**, pilih satu kendaraan, atau biarkan **Semua**.
2. Pada **Jenis**, pilih satu jenis peristiwa, atau biarkan **Semua peristiwa**. Daftar jenis diurutkan menurut abjad.
3. Pada **Rentang waktu**, pilih pilihan cepat (**Hari ini**, **Kemarin**, **24 jam terakhir**, **Minggu ini**, **7 hari terakhir**, **Bulan ini**) atau isi **Dari** dan **Sampai** sendiri (**Kustom**).
4. Tabel dimuat ulang otomatis setiap kali filter berubah.

![Filter jenis peristiwa](img/08-filter-jenis.png)

*Gambar 8.2 — Filter **Jenis** dengan pilihan bawaan **Semua peristiwa**.*

Contoh penggunaan:

- Semua alarm SOS kemarin: **Jenis** = **Alarm**, **Rentang waktu** = **Kemarin**, lalu lihat kolom **Detail** yang bertuliskan "SOS".
- Kapan "Pickup Ciputat 05" keluar dari geofence selama seminggu: **Perangkat** = "Pickup Ciputat 05", **Jenis** = **Keluar geofence**, **Rentang waktu** = **7 hari terakhir**.

Bila tidak ada hasil, tampil **Tidak ada peristiwa pada periode ini** — *Peristiwa seperti alarm, lintasan geofence, dan perubahan status muncul di sini.*

> **Tips:** Filter **Jenis** di halaman ini hanya menerima satu jenis. Untuk menyaring beberapa jenis sekaligus atau untuk banyak kendaraan dan rentang panjang, gunakan laporan **Peristiwa** di [Bab 15](15-laporan.md), yang juga dapat diunduh sebagai CSV/XLSX.

## Peristiwa baru secara langsung

Selama halaman **Aktivitas** terbuka, peristiwa baru dikirim server secara langsung (lewat WebSocket). Agar tabel tidak "melompat" saat Anda sedang membaca, peristiwa baru tidak langsung disisipkan. Sebagai gantinya muncul pita pemberitahuan di atas tabel, misalnya **3 peristiwa baru**, dengan tombol **Tampilkan**.

### Langkah-langkah: menampilkan peristiwa baru

1. Saat pita **… peristiwa baru** muncul, klik **Tampilkan**.
2. Peristiwa baru disisipkan di bagian atas tabel dan pita menghilang.

Hanya peristiwa yang cocok dengan filter aktif (perangkat, jenis, dan rentang waktu) yang dihitung. Bila **Sampai** sudah lewat lebih dari 5 menit yang lalu (misalnya Anda melihat data kemarin), peristiwa baru tidak dihitung. Mengubah filter mengosongkan pita.

## Detail peristiwa

Klik sebuah baris di tabel untuk membuka jendela detail. Judul jendela adalah jenis peristiwa.

![Detail peristiwa](img/08-detail-peristiwa.png)

*Gambar 8.3 — Bagian atas jendela detail: **Waktu**, **Perangkat** dan **Posisi**.*

Isi jendela:

| Isian | Keterangan |
|---|---|
| **Waktu** | Tanggal dan jam peristiwa. |
| **Perangkat** | Nama kendaraan. |
| **Geofence** | Nama geofence (khusus peristiwa geofence). |
| **Posisi** | Posisi GPS yang memicu peristiwa: waktu fix, alamat (bila sudah diketahui), koordinat dan kecepatan. Bila posisi itu sudah terhapus (melewati masa simpan), tampil **Posisi sudah tidak tersedia**. |
| Atribut lain | Data tambahan dari peristiwa, ditampilkan sebagai nama atribut dan nilainya, misalnya `alarm` (subjenis alarm, diterjemahkan, misalnya **SOS**), `speed` dan `speedLimit` (m/detik) untuk melebihi batas kecepatan, `enterTime` dan `duration` untuk keluar geofence, `result` untuk hasil perintah, `message` untuk pesan teks, `before`/`after` untuk perubahan bahan bakar. |

Klik **Tampilkan di putar ulang** di bawah jendela untuk melihat posisi kendaraan di sekitar waktu peristiwa (±15 menit); penanda putar ulang langsung ditempatkan pada waktu posisi tersebut.

## Jenis-jenis peristiwa

Tabel berikut menjelaskan setiap jenis peristiwa dalam bahasa sehari-hari. Daftar lengkap beserta kunci teknis, subjenis alarm dan pengaturannya ada di [Lampiran B](lampiran-b-event-alarm.md).

### Status koneksi dan aktivitas

| Jenis | Kapan muncul |
|---|---|
| **Perangkat online** | Alat mulai berkomunikasi lagi. |
| **Perangkat offline** | Alat tidak mengirim data melewati batas waktu offline (bawaan 10 menit). |
| **Status tidak diketahui** | Status koneksi alat tidak dapat dipastikan. |
| **Perangkat tidak aktif** | Alat tidak mengirim data sama sekali dalam waktu lama (bawaan 7 hari, `tracking.inactiveTimeout`). Dibuat satu kali per masa tidak aktif. |

> **Catatan:** Tiga peristiwa pertama (online, offline, tidak diketahui) **tidak dibuat secara bawaan**, sama seperti Traccar. Status koneksi tetap terlihat di peta, tetapi peristiwanya baru dicatat bila administrator mengaktifkan `events.statusEnable: true`. Tanpa itu, notifikasi "perangkat offline" juga tidak akan terkirim.

### Gerak dan mesin

| Jenis | Kapan muncul |
|---|---|
| **Perangkat bergerak** | Perjalanan dimulai, menurut logika perjalanan & berhenti ([Bab 07](07-perjalanan-berhenti.md)). Waktu peristiwa adalah saat kendaraan mulai bergerak, sehingga bisa beberapa menit lebih awal daripada saat peristiwa terdeteksi. |
| **Perangkat berhenti** | Perjalanan berakhir (kendaraan tidak berpindah > 200 m selama 3 menit, bawaan), atau ada celah data panjang (lebih dari 1 jam, bawaan). |
| **Mesin hidup** / **Mesin mati** | Status kunci kontak (*ignition*) berubah. Hanya untuk alat yang melaporkan kunci kontak. |
| **Melebihi batas kecepatan** | Kecepatan melewati batas yang berlaku. Satu peristiwa per episode ngebut, bukan per posisi. Batas diambil dari geofence yang sedang dimasuki, atau batas perangkat, atau batas bawaan server (lihat [Lampiran B](lampiran-b-event-alarm.md)). |

### Geofence dan kedekatan

| Jenis | Kapan muncul |
|---|---|
| **Masuk geofence** | Kendaraan masuk ke area geofence yang ditetapkan untuknya ([Bab 09](09-geofence-poi.md)). |
| **Keluar geofence** | Kendaraan keluar dari geofence. Detail berisi waktu masuk dan lama di dalam. |
| **Berdiam di geofence** | Kendaraan berada di dalam geofence lebih lama dari batas yang ditentukan pada geofence (atribut `dwellSeconds`). Satu kali per kunjungan. |
| **Melintasi geofence** | Kendaraan melintasi geofence di antara dua posisi tanpa ada posisi yang tercatat di dalamnya (misalnya geofence kecil dan alat mengirim jarang). Harus diaktifkan administrator atau per geofence. |
| **Kendaraan berdekatan** | Kendaraan lain yang terkait mendekat dalam jarak tertentu. |
| **Kendaraan menjauh** | Kendaraan lain yang terkait menjauh melewati jarak tertentu. |
| **Bergerak tanpa pendamping** | Kendaraan mulai bergerak tanpa ada kendaraan terkait di dekatnya (misalnya trailer bergerak tanpa truk penariknya). |

Peristiwa geofence hanya dibuat saat kalender geofence (bila diisi) sedang aktif. Peristiwa kedekatan perlu pengaturan atribut jarak pada perangkat; lihat [Lampiran B](lampiran-b-event-alarm.md).

### Alarm dan data alat

| Jenis | Kapan muncul |
|---|---|
| **Alarm** | Alat melaporkan alarm, misalnya **SOS**, **Daya terputus**, **Baterai lemah**, **Pengereman mendadak**, **Diderek**. Subjenisnya tampil di kolom **Detail**. Satu peristiwa dibuat untuk setiap subjenis yang dilaporkan. |
| **Bahan bakar turun** / **Bahan bakar bertambah** | Level bahan bakar berubah sekaligus melebihi ambang (bawaan 5 satuan level BBM alat). Berguna untuk mendeteksi pencurian BBM atau pengisian. |
| **Pesan teks diterima** | Alat mengirim pesan teks (misalnya dari tombol atau terminal pengemudi). |
| **Pengemudi berganti** | ID pengemudi yang dilaporkan alat (RFID/iButton) berubah, termasuk identifikasi pertama ([Bab 12](12-pengemudi.md)). |
| **Peristiwa kustom** | Atribut boolean yang Anda daftarkan pada perangkat (atribut `customAlarms`) berubah menjadi benar, misalnya input "pintu box terbuka". |

### Perintah, perawatan dan lainnya

| Jenis | Kapan muncul |
|---|---|
| **Hasil perintah** | Alat membalas perintah yang dikirim dari TrackCore ([Bab 11](11-perintah.md)). Detail berisi teks balasan. |
| **Perintah antrean terkirim** | Perintah yang menunggu di antrean (karena alat sedang offline) akhirnya terkirim saat alat tersambung lagi. |
| **Perlu perawatan** | Jarak tempuh, jam mesin atau tanggal melewati jadwal perawatan ([Bab 13](13-perawatan.md)). Detail berisi nama item perawatan. |
| **Media diterima** | Alat GPS mengirim foto, klip video atau rekaman suara. Satu peristiwa dibuat untuk setiap berkas yang diterima dari alat (bukan untuk berkas yang diunggah pengguna); detailnya memuat jenis media (*image*/*video*/*audio*) dan nama berkas. Berkasnya dapat dilihat di **Pengaturan → Media** ([Bab 17](17-berbagi-penerusan-media.md)). Jenis ini juga dapat dipakai sebagai aturan notifikasi. |

> **Catatan:** Posisi yang datang terlambat atau terkirim ulang tetap diperiksa untuk alarm dan pesan teks, tetapi tidak memicu ulang peristiwa gerak, mesin, kecepatan, bahan bakar, pengemudi atau kedekatan. Dengan begitu riwayat peristiwa tidak berantakan saat alat mengirim data cadangan setelah kehilangan sinyal.

## Ringkasan

- Menu **Aktivitas** menampilkan peristiwa 24 jam terakhir; saring dengan **Perangkat**, **Jenis** dan **Rentang waktu**; **Muat lebih banyak** untuk data lama.
- Pita **… peristiwa baru** + **Tampilkan** menyisipkan peristiwa yang baru masuk.
- Klik baris untuk detail; **Tampilkan di putar ulang** membuka putar ulang ±15 menit.
- Ikon kolom **Jenis** membedakan alarm, peringatan dan informasi.
- Peristiwa online/offline perlu `events.statusEnable`; daftar lengkap ada di [Lampiran B](lampiran-b-event-alarm.md).

## Lihat juga

- [Lampiran B — Jenis peristiwa & alarm](lampiran-b-event-alarm.md)
- [Bab 10 — Notifikasi](10-notifikasi.md)
- [Bab 09 — Geofence & POI](09-geofence-poi.md)
- [Bab 15 — Laporan](15-laporan.md)
