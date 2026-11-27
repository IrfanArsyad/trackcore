# Bab 09 — Geofence & POI

Di bab ini Anda akan belajar membuat dan mengelola **geofence** (area virtual di peta) berbentuk lingkaran, poligon, garis atau koridor; menggambarnya langsung di peta atau mengetik koordinatnya; mengatur batas kecepatan dan kalender aktif; menetapkannya ke perangkat dan grup; melihat kunjungan kendaraan; serta mengelola **titik lokasi (POI)** seperti gudang, pelanggan dan SPBU, termasuk impor/ekspor GeoJSON. Di bagian akhir dibahas **Lapisan peta** eksternal (khusus administrator) dan cara menampilkan lapisan tambahan di peta.

## Geofence: konsep singkat

**Geofence** adalah batas wilayah virtual. Setelah geofence ditetapkan ke kendaraan, server mencatat setiap kali kendaraan **masuk**, **keluar**, **berdiam** atau (opsional) **melintasi** wilayah tersebut. Catatan ini menjadi peristiwa ([Bab 08](08-aktivitas-event.md)), dapat memicu notifikasi ([Bab 10](10-notifikasi.md)), dan muncul di laporan **Kunjungan geofence** ([Bab 15](15-laporan.md)).

Contoh pemakaian:

- Lingkaran 200 m di sekitar kantor "BSD Office" untuk mencatat jam datang dan pulang armada.
- Poligon kawasan industri di Serpong dengan batas kecepatan 30 km/j.
- Koridor sepanjang rute bus Pondok Aren – Bintaro untuk mendeteksi bus keluar jalur.

Empat jenis bentuk tersedia:

| Jenis bentuk | Cocok untuk | Kendaraan dianggap di dalam bila |
|---|---|---|
| **Lingkaran** | Kantor, depo, pelanggan | Jarak ke titik pusat ≤ **Jari-jari (m)** (1–100.000 m). |
| **Poligon** | Kawasan, kelurahan, area proyek | Posisi berada di dalam batas poligon (minimal 3 sudut, tidak boleh bersilangan, tanpa lubang). |
| **Garis** | Ruas jalan, jalur pipa | Jarak ke garis ≤ **Jarak dari garis (m)** (bawaan 25 m). |
| **Koridor** | Rute bus, rute pengiriman | Berada di dalam koridor selebar **Lebar koridor (m)** (bawaan 50 m, yaitu 25 m di kiri dan kanan garis). |

Lebar garis/koridor 1–10.000 m. Satu geofence maksimum 10.000 titik sudut.

## Halaman Geofence

![Halaman Geofence](img/09-geofence.png)

*Gambar 9.1 — Halaman **Geofence**: daftar geofence dengan kotak pencarian di kiri, peta di kanan, tombol **Tambah geofence** di kanan atas.*

Buka menu **Geofence** (kelompok **Lokasi**) di sidebar. Panel kiri berisi kotak **Cari** dan daftar geofence (nama, jenis bentuk, dan deskripsi), diurutkan menurut nama. Semua geofence digambar di peta kanan.

- Klik sebuah geofence di daftar untuk memilihnya; peta otomatis diperbesar ke geofence tersebut dan bentuknya disorot.
- Klik ganda nama geofence untuk langsung membuka formulir ubah.
- Lebar panel kiri dapat diubah dengan menyeret batasnya. Di ponsel, daftar tampil sebagai panel bawah yang dapat ditarik naik-turun.

![Geofence dipilih](img/09-geofence-dipilih.png)

*Gambar 9.2 — Geofence "Contoh Manual – Area Pamulang" dipilih dan disorot di peta.*

Tombol tiga titik di setiap baris membuka menu tindakan:

![Menu tindakan geofence](img/09-menu-geofence.png)

*Gambar 9.3 — Menu tindakan geofence: **Ubah**, **Perbesar ke geofence**, **Tetapkan ke perangkat**, **Kunjungan**, **Hapus**.*

| Menu | Fungsi |
|---|---|
| **Ubah** (atau **Lihat** untuk akun baca saja) | Membuka formulir geofence. |
| **Perbesar ke geofence** | Memperbesar peta ke geofence. |
| **Tetapkan ke perangkat** | Memilih perangkat dan grup yang dipantau untuk geofence ini. |
| **Kunjungan** | Menampilkan riwayat masuk/keluar kendaraan. |
| **Hapus** | Menghapus geofence (dengan konfirmasi; tidak dapat dibatalkan). |

> **Hak akses:** Semua peran dapat melihat geofence yang dapat diakses akunnya. Membuat, mengubah, menghapus dan menetapkan geofence memerlukan hak ubah data (**Administrator**, **Manajer**, **Operator**, bukan akun **Baca saja**). Pengguna tanpa hak ubah melihat pemberitahuan **Akses baca saja**.

## Membuat geofence

![Formulir geofence baru](img/09-geofence-baru.png)

*Gambar 9.4 — Formulir **Geofence baru**: **Nama**, **Jenis bentuk**, kotak petunjuk menggambar, **Koordinat**, **Deskripsi**, **Kalender aktif**, **Batas kecepatan**, **Atribut kustom**.*

### Langkah-langkah: menggambar geofence di peta

1. Klik **Tambah geofence** di kanan atas (atau tombol **Tambah → Geofence** di header). Formulir **Geofence baru** terbuka dengan jenis **Poligon** terpilih dan mode menggambar aktif.
2. Isi **Nama**, misalnya "Gudang Serpong".
3. Pada **Jenis bentuk**, pilih **Lingkaran**, **Poligon**, **Garis** atau **Koridor**. Bila sudah ada bentuk yang tergambar, muncul konfirmasi **Ganti jenis bentuk?** — *Mengganti jenis akan membuang bentuk saat ini.*
4. Ikuti petunjuk di kotak bentuk:
   - **Lingkaran**: *Klik peta untuk menempatkan titik pusat.* lalu *Klik sekali lagi untuk menentukan jari-jari.*
   - **Poligon**: *Klik untuk menambah sudut. Klik ganda atau tekan Enter untuk selesai, Backspace untuk urungkan, Escape untuk batal.*
   - **Garis**: *Klik untuk menambah titik. Klik ganda atau tekan Enter untuk selesai, …*
   - **Koridor**: *Klik untuk menambah titik di sepanjang rute. Klik ganda atau tekan Enter untuk selesai.*
5. Selain klik ganda atau Enter, Anda juga dapat menekan tombol **Selesai** di kotak bentuk. Tombol **Urungkan** membatalkan langkah terakhir.
6. Untuk **Garis**, sesuaikan **Jarak dari garis (m)**; untuk **Koridor**, sesuaikan **Lebar koridor (m)** di bagian **Koordinat**.
7. Isi isian lain bila perlu (lihat tabel di bawah).
8. Klik **Simpan**. Muncul pemberitahuan **Dibuat** dan geofence tampil di daftar.

Setelah bentuk selesai, kotak bentuk menampilkan **Luas** (lingkaran dan poligon, dalam m² atau km²) atau **Panjang** (garis dan koridor).

Pesan kesalahan bentuk yang mungkin muncul:

| Pesan | Penyebab |
|---|---|
| **Poligon memerlukan minimal 3 sudut yang berbeda.** | Sudut poligon kurang dari tiga. |
| **Garis memerlukan minimal 2 titik.** | Titik garis/koridor kurang dari dua. |
| **Tentukan titik pusat lingkaran.** | Pusat lingkaran belum diklik. |
| **Jari-jari harus lebih besar dari 0.** | Jari-jari kosong atau nol. |
| **Lebar atau jarak harus lebih besar dari 0.** | Lebar koridor/jarak garis kosong atau nol. |
| **Gambar bentuk terlebih dahulu.** | Belum ada bentuk. |

Server juga menolak poligon yang garis tepinya saling bersilangan.

Bila Anda menekan **Batal** pada geofence baru yang sudah diisi, muncul konfirmasi **Buang geofence yang belum disimpan?**.

### Langkah-langkah: membuat geofence dengan mengetik koordinat

Cara ini berguna bila koordinat sudah diketahui (misalnya dari survei lapangan) atau bila Anda lebih nyaman memakai papan ketik.

1. Klik **Tambah geofence** dan isi **Nama**.
2. Pilih **Jenis bentuk**.
3. Di bagian **Koordinat**:
   - **Lingkaran**: isi **Pusat · Lintang**, **Pusat · Bujur** dan **Jari-jari (m)**, misalnya pusat -6,301 / 106,652 dengan jari-jari 200.
   - **Poligon**, **Garis**, **Koridor**: klik **Tambah titik** untuk setiap titik, lalu isi kolom lintang (kiri) dan bujur (kanan) setiap baris. Titik baru ditempatkan dekat titik sebelumnya (atau di tengah peta untuk titik pertama), lalu Anda ubah angkanya. Ikon tempat sampah menghapus titik.
4. Bentuk di peta ikut berubah setiap kali angka diubah.
5. Klik **Simpan**.

Koordinat ditulis dalam derajat desimal dengan titik sebagai pemisah desimal pada isian angka (contoh: `-6.301`, `106.652`). Lintang -90 sampai 90, bujur -180 sampai 180.

### Isian lain pada formulir

| Isian | Keterangan |
|---|---|
| **Nama** | Wajib. Maksimum 200 karakter. |
| **Deskripsi** | Keterangan bebas; tampil di bawah nama pada daftar. |
| **Kalender aktif** | Opsional. *Geofence hanya berlaku saat kalender aktif.* Peristiwa masuk/keluar/berdiam/melintas dan batas kecepatan geofence hanya berlaku pada jadwal kalender tersebut (misalnya hanya jam kerja Senin–Jumat). Kunjungan tetap dicatat di luar jadwal. Kalender dibuat di **Pengaturan → Kalender** ([Bab 16](16-atribut-kalender-telemetri.md)). |
| **Batas kecepatan** | Opsional, dalam satuan kecepatan akun Anda (label menunjukkan satuannya, misalnya **Batas kecepatan (km/j)**). Saat kendaraan berada di dalam geofence ini, batas ini dipakai untuk peristiwa **Melebihi batas kecepatan**, menggantikan batas perangkat. Kosongkan bila tidak ada batas. |
| **Atribut kustom** | Pengaturan tambahan berupa pasangan kunci–nilai (klik **Tambah atribut**). Atribut yang dikenali server tercantum di bawah. |

Atribut kustom geofence yang dikenali:

| Atribut | Jenis | Fungsi |
|---|---|---|
| `dwellSeconds` | Angka (detik) | Mengaktifkan peristiwa **Berdiam di geofence** setelah kendaraan berada di dalam selama sekian detik, misalnya `1800` untuk 30 menit. |
| `segmentCrossing` | Boolean | Bila benar, mendeteksi **Melintasi geofence** untuk geofence ini. |
| `floor` / `ceiling` | Angka (meter) | Batas ketinggian bawah/atas (misalnya untuk gedung bertingkat atau area udara). `0` = tidak dipakai. |

### Mengubah geofence dan pegangan edit

![Mengubah geofence](img/09-ubah-geofence.png)

*Gambar 9.5 — Mode ubah: pegangan sudut dan pegangan titik tengah di peta, daftar **Koordinat** di panel kiri, **Luas** di kotak bentuk.*

### Langkah-langkah: mengubah bentuk geofence

1. Pada daftar, buka menu tiga titik lalu **Ubah** (atau klik ganda nama geofence). Peta diperbesar ke geofence dan pegangan edit muncul.
2. Sesuaikan bentuk:
   - **Seret pegangan sudut** untuk memindah titik.
   - **Seret pegangan titik tengah** (di antara dua sudut) untuk menyisipkan titik baru.
   - Untuk lingkaran, seret **pegangan pusat** untuk memindah lingkaran dan **pegangan jari-jari** untuk mengubah ukurannya.
   - Dengan papan ketik: fokuskan pegangan (tombol Tab), gunakan tombol panah untuk menggeser, Delete untuk menghapus titik.
3. Atau ubah angka di bagian **Koordinat**.
4. Gunakan **Urungkan** untuk membatalkan perubahan terakhir, **Gambar ulang** untuk menggambar dari awal, dan **Perbesar ke geofence** untuk memusatkan peta.
5. Klik **Simpan**. Muncul pemberitahuan **Tersimpan**.

Perubahan bentuk langsung dipakai untuk posisi berikutnya. Tombol hapus titik nonaktif bila jumlah titik sudah minimum (3 untuk poligon, 2 untuk garis/koridor).

## Menetapkan geofence ke perangkat dan grup

Geofence baru belum memantau kendaraan mana pun. Agar peristiwa tercatat, geofence harus **ditetapkan** ke perangkat atau grup.

![Dialog Tetapkan](img/09-tetapkan.png)

*Gambar 9.6 — Dialog **Tetapkan**: tab **Perangkat** dan **Grup** dengan jumlah yang dicentang, kotak pencarian, dan daftar kotak centang.*

### Langkah-langkah: menetapkan geofence

1. Pada daftar geofence, buka menu tiga titik lalu **Tetapkan ke perangkat**.
2. Dialog **Tetapkan "…"** terbuka: *Perangkat dan grup yang dicentang akan dipantau untuk geofence ini.*
3. Pada tab **Perangkat**, centang kendaraan yang dipantau. Gunakan **Cari** untuk menyaring.
4. Pada tab **Grup**, centang grup bila semua kendaraan di grup itu (termasuk subgrupnya) harus dipantau, misalnya "Tangerang Selatan > Logistics".
5. Klik **Simpan**. Muncul pemberitahuan **Penetapan disimpan**.

> **Tips:** Menetapkan ke grup lebih praktis daripada ke perangkat satu per satu: kendaraan baru yang dimasukkan ke grup otomatis ikut terpantau.

> **Catatan:** Bila penetapan dilepas saat kendaraan sedang berada di dalam geofence, server mencatat **Keluar geofence** pada posisi berikutnya.

## Bagaimana masuk dan keluar dideteksi

- **Masuk** dicatat pada posisi pertama yang berada di dalam bentuk geofence.
- **Keluar** dicatat setelah kendaraan berada di luar bentuk **lebih jauh dari jarak histeresis** (bawaan **20 m**, `events.geofenceHysteresis`). Histeresis mencegah peristiwa masuk-keluar berulang ketika kendaraan berhenti tepat di tepi geofence dan posisi GPS sedikit bergeser-geser. Histeresis hanya menunda keluar, tidak memengaruhi masuk.
- **Berdiam** dicatat satu kali per kunjungan bila atribut `dwellSeconds` diisi.
- **Melintasi** (opsional) dicatat bila garis lurus antara dua posisi berurutan memotong geofence tanpa ada posisi yang tercatat di dalamnya. Aktifkan untuk semua geofence lewat `events.geofenceSegmentCrossing: true` (administrator) atau per geofence lewat atribut `segmentCrossing`.
- Posisi yang tidak valid, usang, terlambat atau terkirim ulang tidak dievaluasi untuk geofence.

Pengaturan server terkait tercantum di [Lampiran B](lampiran-b-event-alarm.md) dan [Lampiran D](lampiran-d-konfigurasi.md).

## Melihat kunjungan

![Dialog Kunjungan](img/09-kunjungan.png)

*Gambar 9.7 — Dialog **Kunjungan ke "…"** dengan pilihan rentang waktu, perangkat, dan tombol **Terapkan**.*

### Langkah-langkah: melihat siapa saja yang datang ke geofence

1. Pada daftar geofence, buka menu tiga titik lalu **Kunjungan**.
2. Rentang waktu bawaan adalah **7 hari terakhir**. Ubah **Rentang waktu**, **Dari**/**Sampai** dan **Perangkat** (bawaan **Semua**) bila perlu, lalu klik **Terapkan**.
3. Tabel menampilkan kolom **Perangkat**, **Masuk**, **Keluar** dan **Durasi**. Kunjungan yang belum selesai bertuliskan **Masih di dalam**, dengan durasi dihitung sampai saat ini.

Bila kosong, tampil **Tidak ada kunjungan pada periode ini.** Rentang maksimum mengikuti `tracking.maxQueryRange` (bawaan 31 hari). Kunjungan dicatat sejak geofence ditetapkan; kunjungan lama tidak dihitung ulang setelah geofence dibuat.

## Titik lokasi (POI)

**Titik lokasi** (*Point of Interest*, POI) adalah penanda tempat penting, misalnya gudang, kantor pelanggan, SPBU atau bengkel rekanan. Berbeda dengan geofence, POI hanya berupa titik penanda di peta dan tidak memicu peristiwa.

![Halaman Titik lokasi](img/09-poi.png)

*Gambar 9.8 — Halaman **Titik lokasi (POI)**: kotak pencarian, tombol **Impor GeoJSON** dan **Ekspor GeoJSON**, daftar titik, dan penanda di peta.*

Buka menu **Titik lokasi (POI)** di sidebar. Setiap baris daftar menampilkan nama, kategori dan koordinat. Klik baris untuk memusatkan peta ke titik itu; klik ganda untuk membuka formulir. Menu tiga titik berisi **Ubah** (atau **Lihat**), **Tampilkan di peta** dan **Hapus**.

> **Hak akses:** Semua peran dapat melihat dan mengekspor POI. Membuat, mengubah, menghapus dan mengimpor memerlukan hak ubah data.

### Langkah-langkah: menambah titik lokasi

1. Klik **Tambah titik** di kanan atas (atau **Tambah → Titik lokasi** di header).
2. Isi formulir:

   | Isian | Keterangan |
   |---|---|
   | **Nama** | Wajib, misalnya "Gudang Serpong". |
   | **Kategori** | *Teks bebas, mis. depo, pelanggan, SPBU.* Dipakai untuk pengelompokan dan pencarian. |
   | **Lintang** / **Bujur** | Wajib. Lintang -90 sampai 90, bujur -180 sampai 180. |
   | **Deskripsi** | Keterangan bebas, misalnya jam buka atau nama kontak. |
   | **Atribut** | Pasangan kunci–nilai tambahan (klik **Tambah atribut**). |

3. Untuk mengisi koordinat dari peta, klik **Pilih di peta**. Formulir tertutup sementara dan muncul pita *Klik peta untuk menentukan lokasi. Tekan Escape untuk membatalkan.* Klik lokasi di peta; formulir terbuka kembali dengan **Lintang** dan **Bujur** terisi. Klik **Batal** pada pita atau tekan Escape untuk kembali tanpa mengubah koordinat.
4. Klik **Simpan**.

![Formulir Tambah titik](img/09-poi-baru.png)

*Gambar 9.9 — Formulir **Tambah titik** dengan tombol **Pilih di peta**.*

### Mencari titik lokasi

Ketik di kotak **Cari**. Daftar langsung disaring menurut nama, kategori dan deskripsi. Bila Anda mengetik minimal 2 huruf, TrackCore juga mencari di server di dalam **area peta yang sedang terlihat** (pesan *Mencari di server dalam area peta yang terlihat.*), lalu menggabungkan hasilnya. Bila pencarian server gagal, tampil *Pencarian server tidak tersedia; menampilkan hasil lokal.*

> **Tips:** Untuk mencari POI di wilayah tertentu, geser dan perbesar peta ke wilayah itu dulu (misalnya Ciputat), baru ketik kata kunci.

### Mengimpor POI dari GeoJSON

Anda dapat mengimpor banyak titik sekaligus dari berkas **GeoJSON FeatureCollection** berisi fitur bertipe **Point**, misalnya hasil ekspor dari QGIS atau dari TrackCore lain.

Aturan berkas:

- Maksimum **5 MiB** dan **5.000** fitur titik per berkas.
- Koordinat ditulis `[bujur, lintang]` (urutan standar GeoJSON).
- `properties.name` menjadi **Nama** (wajib), `properties.category` menjadi **Kategori**, `properties.description` menjadi **Deskripsi**. Properti lain disimpan sebagai atribut.
- Fitur selain Point (garis, poligon) dilewati.

Contoh isi berkas:

```json
{
  "type": "FeatureCollection",
  "features": [
    { "type": "Feature",
      "geometry": { "type": "Point", "coordinates": [106.6731, -6.3127] },
      "properties": { "name": "Gudang Serpong", "category": "depo" } }
  ]
}
```

![Dialog impor POI](img/09-poi-impor.png)

*Gambar 9.10 — Dialog **Impor titik lokasi**: isian **Berkas GeoJSON** dengan tombol **Pilih berkas** (belum ada berkas), serta tombol **Periksa berkas** dan **Impor** yang aktif setelah berkas dipilih.*

### Langkah-langkah: mengimpor POI

1. Klik **Impor GeoJSON**. Dialog **Impor titik lokasi** terbuka.
2. Pada **Berkas GeoJSON**, klik **Pilih berkas** lalu pilih berkas `.geojson` atau `.json` (sebelum memilih, isian bertuliskan **Belum ada berkas**). TrackCore langsung memeriksa susunannya dan menampilkan misalnya *Ditemukan 120 fitur titik (3 fitur lain akan dilewati).* Bila berkas tidak sah, tampil **Berkas bukan GeoJSON FeatureCollection yang valid.**
3. Klik **Periksa berkas** untuk uji coba (*dry run*) di server tanpa menyimpan apa pun. Hasilnya misalnya *Hasil pemeriksaan: 118 akan dibuat, 2 bermasalah.* Fitur yang bermasalah ditampilkan di tabel **Diagnostik impor** dengan kolom **Fitur** (nomor urut), **Nama**, **Status** (**Galat**) dan **Detail** (penyebab, misalnya nama kosong atau koordinat salah).
4. Perbaiki berkas bila perlu, atau lanjutkan. Klik **Impor**. Semua fitur yang sah disimpan sekaligus; fitur bermasalah dilewati.
5. Hasil akhir tampil sebagai *Dibuat: 118 · Galat: 2* dan pemberitahuan **118 titik diimpor**. Klik **Tutup**.

> **Perhatian:** Impor selalu menambah titik baru. Titik yang sudah ada tidak diperbarui, sehingga mengimpor berkas yang sama dua kali menghasilkan titik ganda.

### Mengekspor POI

Klik **Ekspor GeoJSON** untuk mengunduh semua titik lokasi yang dapat Anda lihat sebagai berkas `poi.geojson`. Berkas ini dapat dibuka di aplikasi GIS dan dapat diimpor kembali ke TrackCore.

## Menampilkan geofence, POI dan lapisan tambahan di peta

Setiap peta di TrackCore memiliki tombol **Lapisan peta** (ikon tumpukan) di kanan atas. Panel yang terbuka berisi:

- **Gaya peta** — pilihan peta dasar ([Bab 05](05-gaya-peta-ikon.md));
- **Peta abu-abu** dan **Penanda kendaraan** (di peta yang menampilkan kendaraan);
- **Lapisan tambahan** — kotak centang untuk:
  - **Geofence** dan **Titik lokasi** (di **Tampilan armada**), untuk menampilkan atau menyembunyikan geofence dan POI di peta armada;
  - lapisan peta eksternal yang disediakan administrator (lihat bagian berikut), misalnya lalu lintas atau batas kadaster.

Pilihan lapisan eksternal yang Anda centang diingat oleh peramban yang Anda pakai.

## Lapisan peta eksternal (administrator)

Administrator tenant dapat menambahkan **lapisan peta eksternal**: lapisan petak (*tile*) dari layanan lain yang ditumpuk di atas peta dasar, misalnya peta lalu lintas, batas kadaster, cuaca, atau peta internal perusahaan. Lapisan ini ditawarkan ke semua pengguna tenant di bagian **Lapisan tambahan**.

> **Hak akses:** Halaman **Pengaturan → Lapisan peta** hanya untuk **Administrator** (admin tenant) dan **Administrator server**.

![Halaman Lapisan peta](img/09-lapisan-peta.png)

*Gambar 9.11 — **Pengaturan → Lapisan peta** (menu pengaturan di kiri): bagian **Lapisan peta eksternal** yang masih kosong (**Belum ada lapisan eksternal.**), tombol **Tambah lapisan** dan **Simpan**.*

### Langkah-langkah: menambah lapisan peta eksternal

1. Buka **Pengaturan → Lapisan peta**.
2. Klik **Tambah lapisan**. Sebuah kartu lapisan baru muncul.
3. Isi kartu:

   | Isian | Keterangan |
   |---|---|
   | **Nama tampilan** | Wajib. Nama yang dilihat pengguna, misalnya "Lalu lintas". |
   | **Jenis lapisan** | **Petak (XYZ)** atau **WMS**. |
   | **Templat URL petak** | Wajib, hanya HTTPS. XYZ memerlukan `{z}`, `{x}`, `{y}` (atau `{quadkey}`), contoh `https://tiles.example.com/{z}/{x}/{y}.png`. WMS memerlukan `{bbox-epsg-3857}`. |
   | **Atribusi** | Teks hak cipta penyedia (teks biasa tanpa `<` atau `>`, maksimal 500 karakter). |
   | **Opasitas (0–1)** | Tingkat transparansi; bawaan 0,8. |
   | **Zoom minimum** / **Zoom maksimum** | Rentang zoom tampilnya lapisan (0–24, minimum ≤ maksimum). |
   | **Ditawarkan di pemilih lapisan** | Centang agar lapisan muncul di **Lapisan tambahan**. Hapus centang untuk menyembunyikan sementara tanpa menghapus. |

4. Klik **Simpan**. Muncul pemberitahuan **Lapisan peta disimpan** dan daftar lapisan peta pengguna diperbarui.

Untuk menghapus lapisan, klik ikon tempat sampah (**Hapus lapisan …**) pada kartunya, lalu klik **Simpan**. Daftar disimpan sebagai satu kesatuan: perubahan baru berlaku setelah **Simpan**.

> **Perhatian:** Maksimal **20** lapisan per tenant (pesan **Maksimal 20 lapisan.**). Demi keamanan, server menolak URL non-HTTPS, URL yang memuat nama pengguna/kata sandi, serta alamat jaringan internal (misalnya `localhost` atau IP privat), kecuali diizinkan oleh konfigurasi server. Pastikan Anda berhak memakai layanan petak tersebut dan cantumkan atribusinya.

## Ringkasan

- Geofence: **Lingkaran**, **Poligon**, **Garis**, **Koridor**; gambar di peta atau ketik **Koordinat**; ubah dengan pegangan.
- Isian penting: **Batas kecepatan** (berlaku di dalam geofence), **Kalender aktif**, atribut `dwellSeconds`/`segmentCrossing`.
- Geofence baru harus **ditetapkan** ke perangkat atau grup; histeresis 20 m menunda peristiwa keluar.
- **Kunjungan** menampilkan masuk/keluar dan durasi per kendaraan.
- POI: tambah dengan **Pilih di peta**, cari (lokal + server di area peta), **Impor GeoJSON** dengan **Periksa berkas** dulu, **Ekspor GeoJSON**.
- **Lapisan peta** (administrator) menambah lapisan XYZ/WMS ke **Lapisan tambahan** di semua peta.

## Lihat juga

- [Bab 08 — Aktivitas / event](08-aktivitas-event.md)
- [Bab 10 — Notifikasi](10-notifikasi.md)
- [Bab 15 — Laporan](15-laporan.md) (laporan **Kunjungan geofence**)
- [Bab 16 — Atribut, kalender & telemetri](16-atribut-kalender-telemetri.md)
- [Lampiran B — Jenis peristiwa & alarm](lampiran-b-event-alarm.md)
