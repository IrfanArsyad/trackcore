# Bab 06 — Riwayat & putar ulang

Di bab ini Anda akan belajar memutar ulang perjalanan satu kendaraan pada periode tertentu: memilih kendaraan dan rentang waktu, membaca rute yang diwarnai menurut kecepatan, melihat ringkasan jarak dan kecepatan, memakai kontrol pemutaran (putar, jeda, langkah, kecepatan putar), melompat ke titik berhenti atau peristiwa, serta mengekspor rute ke GPX, KML, CSV atau GeoJSON.

Halaman ini dibuka lewat menu **Putar ulang** di sidebar. Fungsinya mirip "rekaman CCTV" posisi kendaraan: semua posisi yang pernah dikirim alat GPS pada periode yang Anda pilih digambar di peta, lalu dapat diputar seperti video.

> **Hak akses:** Semua peran (**Administrator**, **Manajer**, **Operator**, **Pemirsa**) dapat membuka halaman ini, tetapi hanya untuk kendaraan yang ditautkan ke akunnya.

## Cara membuka halaman Putar ulang

Ada beberapa jalan masuk:

- Menu **Putar ulang** di sidebar.
- Sakelar **Langsung** / **Riwayat** di header halaman peta. Klik **Riwayat** untuk pindah ke putar ulang; bila sebuah kendaraan sedang dipilih di peta armada, kendaraan itu langsung terisi.
- Tombol **Riwayat** pada kartu detail kendaraan di **Tampilan armada** ([Bab 04](04-tampilan-armada.md)).
- Menu tindakan **Tampilkan riwayat** pada daftar **Perangkat** ([Bab 03](03-perangkat-gps.md)).
- Tombol **Putar ulang di peta** pada daftar perjalanan/pemberhentian ([Bab 07](07-perjalanan-berhenti.md)) — periode langsung diisi sesuai perjalanan tersebut.
- Tombol **Tampilkan di putar ulang** pada halaman **Aktivitas** ([Bab 08](08-aktivitas-event.md)) — periode diisi 15 menit sebelum sampai 15 menit sesudah peristiwa.

> **Tips:** Alamat halaman (URL) menyimpan kendaraan dan periode yang dipilih. Anda dapat menyalin alamat dari bilah peramban dan mengirimkannya ke rekan; rekan yang memiliki akses ke kendaraan itu akan melihat rute yang sama. Tautan **Tampilkan di putar ulang** dari detail peristiwa ([Bab 08](08-aktivitas-event.md)) juga langsung menempatkan penanda putar ulang pada waktu posisi peristiwa.

## Tampilan halaman

![Halaman Putar ulang](img/06-putar-ulang.png)

*Gambar 6.1 — Halaman **Putar ulang**: panel pilihan dan ringkasan di kiri, peta rute di kanan, kontrol pemutaran di bawah peta.*

Halaman terbagi menjadi dua bagian:

- **Panel kiri** berisi pilihan **Kendaraan**, **Rentang waktu** (dengan isian **Dari** dan **Sampai**), kotak **Ringkasan**, daftar **Berhenti** dan daftar **Peristiwa**.
- **Area peta** di kanan berisi rute berwarna, penanda titik berhenti dan peristiwa, ikon kendaraan yang bergerak saat diputar, legenda **Kecepatan** di pojok kiri bawah, dan tombol peta biasa (lapisan peta, perbesar/perkecil, lokasi saya). Di bawah peta ada bilah kontrol pemutaran dan kotak centang **Ikuti pemutaran**.
- Tombol **Ekspor** ada di header kanan atas.

Di ponsel, panel kiri pindah ke atas dan peta ke bawahnya; halaman dapat digulir.

## Memilih kendaraan dan rentang waktu

### Langkah-langkah: menampilkan rute kendaraan

1. Buka menu **Putar ulang**.
2. Pada isian **Kendaraan**, pilih kendaraan (misalnya "Car Bintaro 03"). Daftar diurutkan menurut nama.
3. Pada **Rentang waktu**, pilih salah satu pilihan cepat:

   | Pilihan | Periode |
   |---|---|
   | **Hari ini** | Pukul 00.00 hari ini sampai sekarang (pilihan bawaan) |
   | **Kemarin** | Pukul 00.00 sampai 24.00 kemarin |
   | **24 jam terakhir** | 24 jam ke belakang dari sekarang |
   | **Minggu ini** | Senin pukul 00.00 minggu ini sampai sekarang |
   | **7 hari terakhir** | 7 × 24 jam ke belakang dari sekarang |
   | **Bulan ini** | Tanggal 1 pukul 00.00 sampai sekarang |
   | **Kustom** | Isi sendiri **Dari** dan **Sampai** |

4. Untuk periode bebas, ubah isian **Dari** dan/atau **Sampai** (tanggal dan jam). Pilihan **Rentang waktu** otomatis berubah menjadi **Kustom**.
5. Rute dimuat otomatis sesaat setelah pilihan berubah; tidak perlu menekan tombol. Selama memuat, peta menampilkan **Memuat rute…**.

Pukul dan tanggal ditafsirkan dalam zona waktu akun Anda (diatur di **Pengaturan → Akun**, [Bab 02](02-akun-preferensi.md)), misalnya WIB.

> **Catatan:** Isian **Dari** dan **Sampai** mengikuti bahasa TrackCore: urutan tanggal/bulan/tahun dan jam 24 jam, misalnya `25/11/2026 21.13` (petunjuk isian kosong: `hh/bb/tttt jj.mm`). Anda dapat mengetik langsung, atau klik ikon kalender (**Buka kalender**) di ujung isian untuk memilih dari kalender peramban. Isian yang tidak sah ditandai dan tidak dipakai.

> **Perhatian:** Rentang maksimum satu kali tampilan adalah **31 hari** (bawaan; diatur administrator dengan `tracking.maxQueryRange`, lihat [Lampiran D](lampiran-d-konfigurasi.md)). Bila rentang lebih panjang, peta menampilkan **Terjadi kesalahan** beserta keterangan dari server. Bila waktu **Sampai** tidak setelah **Dari**, muncul pesan **Waktu akhir harus setelah waktu mulai.** dan rute tidak dimuat.

Pesan lain yang mungkin muncul di tengah peta:

| Pesan | Arti |
|---|---|
| **Pilih kendaraan** — *Pilih kendaraan dan rentang waktu untuk memutar ulang rutenya.* | Belum ada kendaraan yang dipilih. |
| **Tidak ada posisi pada periode ini** | Alat tidak mengirim posisi pada periode tersebut. Coba periode lebih panjang (misalnya **Kemarin**) atau kendaraan lain. |
| **Akses ditolak** | Kendaraan tidak ditautkan ke akun Anda. |
| **Terjadi kesalahan** | Permintaan gagal (misalnya rentang terlalu panjang). Klik **Coba lagi** setelah memperbaiki pilihan. |

> **Tips:** Pada server demo, kendaraan berstatus **Offline** dan datanya berasal dari hari sebelumnya. Bila **Hari ini** kosong, pilih **Kemarin** atau **24 jam terakhir**.

![Pilihan kendaraan dan rentang waktu](img/06-riwayat.png)

*Gambar 6.2 — Rute "Car Bintaro 03" untuk rentang kustom 24 jam; ikon kendaraan berada di awal rute sebelum pemutaran dimulai.*

## Membaca rute di peta

### Warna rute menurut kecepatan

Garis rute dibagi menjadi beberapa ruas, dan setiap ruas diberi warna sesuai kecepatan rata-rata antara dua posisi yang mengapitnya. Legenda **Kecepatan** di pojok kiri bawah peta menunjukkan arti setiap warna. Dengan pengaturan bawaan server ada empat pita kecepatan:

| Pita | Rentang |
|---|---|
| 1 | 0–20 km/j |
| 2 | 20–60 km/j |
| 3 | 60–90 km/j |
| 4 | ≥ 90 km/j |

Angka pada legenda mengikuti satuan kecepatan akun Anda (km/j, mph atau knot). Dengan pita ini Anda dapat langsung melihat di ruas jalan mana kendaraan melaju kencang, misalnya di jalan tol Serpong, dan di mana kendaraan merayap di kawasan padat.

### Penanda di peta

- **Titik berhenti** — lingkaran pada lokasi kendaraan berhenti. Pemberhentian dengan mesin tetap hidup (**Diam**) ditandai berbeda dari parkir dengan mesin mati.
- **Peristiwa** — lingkaran kecil pada lokasi peristiwa (misalnya alarm, masuk geofence, melebihi batas kecepatan).
- **Ikon kendaraan** — posisi kendaraan pada waktu pemutaran saat ini, diputar sesuai arah gerak. Bentuknya mengikuti pilihan **Penanda kendaraan** (**Panah arah** atau **Ikon kendaraan**) di tombol lapisan peta ([Bab 05](05-gaya-peta-ikon.md)).

Klik sebuah titik berhenti atau peristiwa di peta untuk melompatkan pemutaran ke waktu tersebut. Saat rute dimuat, peta otomatis diperbesar agar seluruh rute terlihat.

## Ringkasan

Kotak **Ringkasan** di panel kiri menampilkan:

| Isian | Keterangan |
|---|---|
| **Jarak** | Total jarak tempuh pada periode (dihitung dari jarak antartitik posisi). |
| **Durasi** | Selisih waktu antara posisi pertama dan terakhir. |
| **Kecepatan tertinggi** | Kecepatan maksimum yang tercatat. |
| **Kecepatan rata-rata** | Kecepatan rata-rata pada periode. |
| **Berhenti** | Jumlah pemberhentian, diikuti jumlah posisi yang dimuat (misalnya "22 · 1008 posisi"). |

## Kontrol pemutaran

![Bilah kontrol pemutaran](img/06-timeline.png)

*Gambar 6.3 — Bilah kontrol pemutaran: tombol titik sebelumnya, putar/jeda, titik berikutnya, penggeser posisi, waktu saat ini, dan kecepatan putar.*

| Kontrol | Fungsi |
|---|---|
| **Titik sebelumnya** (tombol kiri) | Melompat ke posisi tercatat sebelumnya. |
| **Putar** / **Jeda** (tombol bulat) | Memulai atau menghentikan sementara pemutaran. |
| **Titik berikutnya** (tombol kanan) | Melompat ke posisi tercatat berikutnya. |
| Penggeser **Posisi pemutaran** | Seret untuk melompat ke waktu mana pun di periode (*seek*). |
| Waktu saat ini | Tanggal dan jam posisi ikon kendaraan, misalnya "25 Nov 2026, 23.12.39". |
| **Kecepatan pemutaran** | Pilihan **1×**, **2×**, **4×**, **8×**, **16×**, **32×**. |

Pada **1×**, setiap detik nyata memutar **1 menit** perjalanan. Pada **32×**, satu detik nyata memutar 32 menit, sehingga perjalanan satu hari penuh selesai diputar dalam sekitar 45 detik. Di antara dua posisi tercatat, ikon kendaraan bergerak mulus (posisinya diperkirakan secara garis lurus). Pemutaran berhenti sendiri di akhir periode.

Centang **Ikuti pemutaran** agar peta terus bergeser mengikuti ikon kendaraan. Tanpa centang ini, peta diam dan Anda bebas menggeser atau memperbesar sendiri.

**Pintasan papan ketik** (saat fokus berada di bilah kontrol):

| Tombol | Fungsi |
|---|---|
| Spasi | Putar / jeda |
| Panah kiri / kanan | Titik sebelumnya / berikutnya |
| Home / End | Lompat ke awal / akhir periode |

### Langkah-langkah: memutar ulang perjalanan

1. Tampilkan rute kendaraan (lihat langkah di atas).
2. Pilih kecepatan putar, misalnya **16×**.
3. Bila ingin peta mengikuti kendaraan, centang **Ikuti pemutaran**.
4. Klik **Putar**. Amati ikon kendaraan bergerak di sepanjang rute dan waktu di bilah kontrol berubah.
5. Klik **Jeda** untuk berhenti sejenak, lalu gunakan **Titik sebelumnya** / **Titik berikutnya** untuk memeriksa posisi satu per satu.
6. Seret penggeser untuk melompat ke bagian lain perjalanan.

## Daftar Berhenti dan Peristiwa

Di bawah **Ringkasan**, panel kiri menampilkan dua daftar:

- **Berhenti** — setiap baris berbunyi misalnya "Berhenti pukul 21.46, 20 mnt", diikuti alamat (bila tersedia) atau koordinat lokasi. Bila tidak ada, tampil **Tidak ada pemberhentian pada periode ini.**
- **Peristiwa** — setiap baris berbunyi misalnya "Masuk geofence pukul 08.15". Bila tidak ada, tampil **Tidak ada peristiwa pada periode ini.**

Klik sebuah baris untuk menjeda pemutaran dan melompat ke waktu pemberhentian atau peristiwa tersebut. Ikon kendaraan langsung pindah ke lokasinya.

![Daftar titik berhenti](img/06-titik-berhenti.png)

*Gambar 6.4 — Daftar **Berhenti**: jam mulai dan lama setiap pemberhentian, dengan koordinat lokasinya di baris kedua (alamat tampil di sini bila pencarian alamat aktif).*

Data pemberhentian diambil dari perhitungan perjalanan & berhenti yang sama dengan halaman **Perjalanan & berhenti**, sehingga angkanya konsisten. Cara TrackCore menentukan kapan kendaraan dianggap berhenti dijelaskan di [Bab 07](07-perjalanan-berhenti.md). Jenis-jenis peristiwa dijelaskan di [Bab 08](08-aktivitas-event.md).

## Periode panjang dan hasil sebagian

Untuk periode yang panjang, posisi dimuat bertahap dari server (per halaman, bawaan 5.000 posisi; `tracking.maxPageSize`) lalu digabung otomatis sehingga rute tetap utuh. Bila jumlah posisi sangat besar sehingga batas pemuatan halaman terlampaui, panel kiri menampilkan pemberitahuan:

> *Hanya {jumlah} posisi pertama yang ditampilkan; pilih periode yang lebih pendek untuk melihat sisanya.*

Dalam keadaan ini rute, ringkasan dan daftar hanya mencakup bagian awal periode. Pilih periode yang lebih pendek (misalnya per hari) untuk melihat bagian sisanya.

## Mengekspor rute

![Menu Ekspor](img/06-ekspor.png)

*Gambar 6.5 — Menu **Ekspor** di header dengan empat format berkas.*

### Langkah-langkah: mengekspor rute ke berkas

1. Tampilkan rute kendaraan dan periode yang diinginkan.
2. Klik **Ekspor** di header kanan atas (tombol nonaktif bila kendaraan atau rentang waktu belum valid).
3. Pilih format:

   | Pilihan menu | Kegunaan |
   |---|---|
   | **Ekspor sebagai GPX** | Format GPS standar (GPX 1.1); dapat dibuka di aplikasi navigasi, Garmin BaseCamp, dsb. Kecepatan dan arah disertakan. |
   | **Ekspor sebagai KML** | Untuk Google Earth / Google My Maps (garis rute dan jejak bertanda waktu). |
   | **Ekspor sebagai CSV** | Tabel posisi untuk Excel / LibreOffice. |
   | **Ekspor sebagai GEOJSON** | Untuk aplikasi GIS seperti QGIS (garis rute dengan waktu dan kecepatan setiap titik). |

4. Berkas diunduh oleh peramban ke folder unduhan.

Berkas ekspor selalu berisi semua posisi asli pada periode tersebut, tidak dipotong diam-diam.

> **Perhatian:** Satu ekspor dibatasi **50.000 posisi**. Bila lebih, server menolak permintaan, tidak ada berkas yang diunduh, dan muncul pemberitahuan di layar yang meminta rentang waktu dipersempit. Bagi periode menjadi beberapa bagian, misalnya per minggu.

> **Catatan:** Berkas CSV aman dibuka di Excel: isi sel yang diawali tanda `=`, `+`, `-` atau `@` diberi awalan tanda kutip agar tidak dijalankan sebagai rumus.

## Ringkasan

- Menu **Putar ulang**: pilih **Kendaraan** dan **Rentang waktu** (maksimum 31 hari), rute dimuat otomatis.
- Warna rute menunjukkan pita kecepatan; lihat legenda **Kecepatan**.
- **Ringkasan** menampilkan jarak, durasi, kecepatan tertinggi dan rata-rata, serta jumlah pemberhentian.
- Kontrol pemutaran: **Putar**/**Jeda**, **Titik sebelumnya**/**Titik berikutnya**, penggeser posisi, kecepatan **1×–32×** (1× = 1 menit per detik), **Ikuti pemutaran**.
- Klik baris **Berhenti** atau **Peristiwa** (atau penandanya di peta) untuk melompat ke waktunya.
- **Ekspor** ke GPX, KML, CSV atau GeoJSON, maksimum 50.000 posisi per berkas.

## Lihat juga

- [Bab 04 — Tampilan armada](04-tampilan-armada.md)
- [Bab 07 — Perjalanan & berhenti](07-perjalanan-berhenti.md)
- [Bab 08 — Aktivitas / event](08-aktivitas-event.md)
- [Bab 15 — Laporan](15-laporan.md) (laporan **Rute** dan **Posisi** untuk banyak kendaraan sekaligus)
