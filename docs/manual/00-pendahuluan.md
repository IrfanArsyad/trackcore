# Bab 00 — Pendahuluan

Di bab ini Anda mengenal TrackCore secara umum: apa fungsinya, bagaimana bagian-bagiannya saling terhubung, siapa saja penggunanya dan apa yang boleh mereka lakukan, serta cara membaca status kendaraan di layar. Bab ini cocok dibaca pertama kali oleh semua anggota tim, baik operator, dispatcher, manajer armada, maupun administrator sistem.

## Apa itu TrackCore?

TrackCore adalah platform pelacakan GPS yang dipasang di server milik Anda sendiri (*self-hosted*). Alat GPS di kendaraan mengirim posisi ke server TrackCore; tim Anda memantau semuanya lewat peramban (Chrome, Edge, Firefox, Safari) di komputer maupun ponsel.

TrackCore dibuat untuk menggantikan **Traccar 6.17.0**. Perilakunya mengikuti Traccar (protokol alat, laporan, peristiwa, notifikasi, perintah), sehingga alat GPS yang sudah terhubung ke Traccar umumnya cukup diarahkan ke server TrackCore. Aplikasi Traccar Manager dan Traccar Client juga tetap dapat dipakai (lihat [Bab 20](20-migrasi-traccar.md)).

Fitur utama yang akan Anda temui di manual ini:

| Kelompok | Fitur | Bab |
|---|---|---|
| Pemantauan | Peta armada langsung, riwayat & putar ulang, perjalanan & berhenti, aktivitas/peristiwa | [04](04-tampilan-armada.md), [06](06-riwayat-putar-ulang.md), [07](07-perjalanan-berhenti.md), [08](08-aktivitas-event.md) |
| Peta | 9 gaya peta (termasuk satelit dan gaya navigasi), ikon kendaraan per kategori | [05](05-gaya-peta-ikon.md) |
| Armada | Perangkat, grup bertingkat, pengemudi (RFID/iButton), perawatan, pesanan | [03](03-perangkat-gps.md), [12](12-pengemudi.md), [13](13-perawatan.md), [14](14-pesanan.md) |
| Lokasi | Geofence (lingkaran, poligon, garis, koridor), titik lokasi (POI) | [09](09-geofence-poi.md) |
| Peringatan | Notifikasi web, push, email, Telegram, SMS, webhook, dan lainnya | [10](10-notifikasi.md) |
| Kendali | Perintah ke perangkat, dengan persetujuan untuk perintah berisiko | [11](11-perintah.md) |
| Analisis | 12 jenis laporan (JSON/CSV/XLSX), laporan latar belakang dan terjadwal | [15](15-laporan.md) |
| Integrasi | Atribut terhitung, kalender, berbagi lokasi, penerusan data, media | [16](16-atribut-kalender-telemetri.md), [17](17-berbagi-penerusan-media.md) |
| Sistem | Pengguna & izin, tenant, administrasi server, cadangan, migrasi dari Traccar | [18](18-pengguna-izin-tenant.md)–[21](21-operasional.md) |

## Arsitektur sederhana

TrackCore hanya terdiri dari **dua komponen**:

1. **Server TrackCore** — satu program (ditulis dengan bahasa Go) yang sekaligus:
   - menerima data dari alat GPS lewat port TCP/UDP/HTTP (satu port per protokol),
   - menyimpan dan mengolah posisi, perjalanan, peristiwa dan notifikasi,
   - menyajikan aplikasi web (antarmuka pengguna sudah tertanam di dalam program, tidak perlu server web terpisah),
   - mengirim pembaruan peta secara langsung ke peramban melalui **WebSocket** (sambungan dua arah yang tetap terbuka, sehingga posisi baru muncul tanpa memuat ulang halaman).
2. **Basis data PostgreSQL + PostGIS** — tempat semua data disimpan. PostGIS adalah tambahan PostgreSQL untuk perhitungan geografis (misalnya apakah sebuah titik berada di dalam geofence).

```
 Alat GPS di kendaraan ──(TCP/UDP/HTTP, port per protokol)──┐
 HP dengan Traccar Client / OsmAnd ──(HTTP)─────────────────┤
                                                            ▼
                                             ┌──────────────────────────┐
 Peramban tim Anda ◄──(HTTPS + WebSocket)──► │  Server TrackCore (Go)   │
                                             │  + antarmuka web         │
                                             └────────────┬─────────────┘
                                                          ▼
                                             ┌──────────────────────────┐
                                             │ PostgreSQL + PostGIS     │
                                             └──────────────────────────┘
```

Tidak ada layanan tambahan yang wajib (tanpa Redis, tanpa antrean pesan terpisah). Layanan luar seperti ubin peta, pencarian alamat (*geocoder*), email atau Telegram bersifat opsional: bila salah satunya tidak terjangkau, hanya fitur itu yang terganggu, pelacakan tetap berjalan (lihat [Bab 21](21-operasional.md)).

### Tenant (organisasi)

Satu server TrackCore dapat melayani beberapa organisasi yang terpisah total, disebut **Tenant**. Data satu tenant tidak dapat dilihat oleh tenant lain (pemisahan dijaga langsung di basis data). Server demo yang dipakai untuk gambar di manual ini memiliki tenant "Demo Fleet Tangerang Selatan".

## Tampilan utama

![Tampilan utama TrackCore](img/00-tampilan-utama.png)

*Gambar 0.1 — Tampilan utama: sidebar navigasi di kiri, daftar kendaraan, dan peta armada.*

Bagian-bagian layar:

- **Sidebar** (kiri) berisi logo TrackCore, tombol **Tambah**, lalu menu yang dikelompokkan:
  - tanpa judul: **Tampilan armada**, **Perjalanan & berhenti**, **Putar ulang**, **Aktivitas**;
  - **Armada**: **Perangkat**, **Grup**, **Pengemudi**;
  - **Lokasi**: **Geofence**, **Titik lokasi (POI)**;
  - **Operasional**: **Perawatan**, **Pesanan**, **Laporan**;
  - **Sistem**: **Pengaturan**, **Admin** (hanya untuk administrator) dan **Panduan** (buku manual ini, untuk semua pengguna).
  Bila administrator mengaktifkan Asisten AI, menu asisten juga tampil di sidebar ([Bab 23](23-asisten-ai.md)). Di bagian paling bawah sidebar terdapat **menu akun** (nama organisasi atau nama Anda, beserta peran Anda) untuk membuka **Pengaturan akun**, mengganti **Tema** dan **Bahasa**, serta **Keluar**. Sidebar dapat diciutkan dengan tombol **Ciutkan sidebar**. Menu yang tidak boleh Anda buka otomatis disembunyikan.
- **Header** (atas) berisi judul halaman, sakelar **Langsung** / **Riwayat** di halaman peta, **lonceng notifikasi** dengan daftar notifikasi terbaru ([Bab 10](10-notifikasi.md)), dan tombol **Asisten AI** bila asisten diaktifkan ([Bab 23](23-asisten-ai.md)).
- **Area kerja** — isi halaman yang sedang dibuka.

Tombol **Tambah** di sidebar adalah jalan pintas untuk membuat data baru: **Perangkat**, **Grup**, **Geofence**, **Titik lokasi**, **Pengemudi**, **Pesanan**, **Notifikasi** dan **Pengguna**. Pilihan yang tampil menyesuaikan hak akses Anda.

![Menu tombol Tambah](img/00-tombol-tambah.png)

*Gambar 0.2 — Menu cepat tombol **Tambah**.*

> **Tips:** Di ponsel, sidebar disembunyikan. Ketuk ikon menu (**Buka navigasi**) di kiri atas untuk membukanya. Lihat [Bab 04](04-tampilan-armada.md) bagian tampilan ponsel.

### Membaca panduan di aplikasi

Buku manual ini juga tersedia langsung di TrackCore lewat menu **Sistem → Panduan**, tanpa koneksi internet. Isinya selalu sesuai dengan versi server yang terpasang.

- Kolom kiri berisi **Daftar isi** dan seluruh bab, dikelompokkan per bagian seperti di [daftar isi buku](README.md). Di layar sempit, daftar bab tampil sebagai pilihan tarik-turun.
- Kolom kanan **Di halaman ini** (layar lebar) berisi subjudul bab yang sedang dibuka; klik untuk melompat ke bagian tersebut.
- Tautan antar-bab langsung membuka bab tujuan, dan tombol **Sebelumnya** / **Berikutnya** di bawah setiap bab mengikuti urutan buku. Klik gambar layar untuk membukanya dalam ukuran penuh di tab baru.

![Halaman Panduan di aplikasi](img/00-panduan.png)

*Gambar 0.3 — Menu **Panduan**: daftar bab per bagian di kiri, isi bab di tengah, dan **Di halaman ini** di kanan.*

**Mencari di panduan:** ketik minimal 2 karakter di kolom **Cari di panduan**. Daftar bab berganti menjadi hasil pencarian: bab yang judulnya cocok tampil paling atas, disertai jumlah kecocokan dan cuplikan teks. Klik hasil untuk membuka bab tersebut; setiap kata yang dicari ditandai dan halaman bergulir ke kecocokan pertama. Tekan **Esc** atau tombol silang untuk kembali ke daftar bab.

![Pencarian di halaman Panduan](img/00-panduan-cari.png)

*Gambar 0.4 — Hasil pencarian "telegram": bab yang cocok beserta jumlah kecocokan dan cuplikan teks; kata yang dicari ditandai di dalam bab.*

> **Catatan:** Panduan ditulis dalam Bahasa Indonesia. Bila bahasa antarmuka Anda English, halaman **Panduan** menampilkan catatan tersebut di atas isi bab.

### Arti warna di layar

Warna di TrackCore selalu membawa makna, dan status selalu ditampilkan dengan **ikon dan teks** sekaligus (tidak pernah warna saja):

| Warna | Arti | Contoh |
|---|---|---|
| Hijau toska | Bergerak, berhasil, online | Lencana **Bergerak**, **Online**, pesan "tersimpan" |
| Kuning/amber | Diam dengan mesin hidup, peringatan | Lencana **Diam (mesin hidup)**, peringatan perintah berisiko |
| Abu-abu kebiruan (slate) | Berhenti, offline, netral | Lencana **Berhenti**, **Offline**, **Data lama** |
| Merah | Alarm, bahaya, tindakan menghapus | Lencana **Alarm**, tombol **Hapus**, peristiwa SOS |
| Biru | Informasi, lokasi, tautan, perintah | Geofence/POI, tautan, kotak informasi |
| Ungu | Asisten AI | Tombol dan panel **Asisten AI** |
| Oranye | Tindakan utama | Tombol **Tambah**, **Simpan**, **Tampilkan**; baris terpilih di tabel |

Di halaman **Aktivitas**, lencana jenis peristiwa diwarnai menurut tingkat kepentingannya lebih dulu (alarm merah, peringatan amber), lalu menurut kategori.

### Kredit

Di bawah blok organisasi pada sidebar, dan di halaman masuk, tampil tautan **Didukung oleh studiolab.id** — kredit pengembang TrackCore. Tautan ini membuka situs studiolab.id di tab baru dan disembunyikan saat sidebar diciutkan.

![Kredit studiolab.id di sidebar](img/00-kredit.png)

*Gambar 0.5 — Tautan kredit **Didukung oleh studiolab.id**.*

## Peran pengguna dan hak akses

Setiap pengguna memiliki satu **peran** di dalam tenant-nya. Peran menentukan apa yang boleh dilakukan; server selalu memeriksa ulang setiap tindakan, jadi menyembunyikan tombol di layar bukan satu-satunya pengaman.

| Peran (label di UI) | Untuk siapa | Yang boleh dilakukan |
|---|---|---|
| **Administrator** | Kepala operasional / admin tenant | Semua fitur tenant: perangkat, pengguna, izin, penerusan data, lapisan peta, log audit tenant. |
| **Manajer** | Supervisor / manajer armada | Seperti Operator, ditambah mengelola pengguna di bawahnya dan izin (**Pengguna**, **Izin**). |
| **Operator** | Dispatcher, staf kontrol | Memantau, membuat dan mengubah data operasional (geofence, notifikasi, pengemudi, pesanan, dll.), mengirim perintah. |
| **Pemirsa** | Pelanggan, pimpinan, pihak luar | Hanya melihat. Tidak dapat mengubah data atau mengirim perintah. |

Di luar peran tenant ada tanda khusus **Administrator server**. Pemegangnya mengelola server secara keseluruhan: protokol & port, koneksi alat, perangkat tak dikenal, modul, cadangan, tenant, dan pengaturan server (menu **Admin**, lihat [Bab 19](19-administrasi-server.md)).

Selain peran, setiap akun dapat diberi batasan tambahan (diatur di **Pengaturan → Pengguna**, lihat [Bab 18](18-pengguna-izin-tenant.md)):

| Batasan | Akibatnya |
|---|---|
| **Baca saja** (*read-only*) | Pengguna hanya dapat melihat, apa pun perannya. Halaman menampilkan pemberitahuan **Akses baca saja**. |
| **Perangkat baca saja** (*device read-only*) | Pengguna tidak dapat menambah, mengubah atau menghapus perangkat dan grup, tetapi tetap dapat mengubah data lain. |
| **Batasi perintah** (*limit commands*) | Pengguna tidak dapat mengirim perintah ke perangkat. |
| **Batas perangkat** / **Batas pengguna** | Jumlah maksimum perangkat atau pengguna yang boleh dibuat akun tersebut. |
| **Akun kedaluwarsa** | Setelah tanggal ini akun tidak dapat masuk. |
| **Nonaktif** | Pengguna tidak dapat masuk sama sekali. |

> **Catatan:** Pengguna hanya melihat perangkat yang **ditautkan** kepadanya (langsung atau melalui grup). Administrator tenant melihat semua perangkat di tenant. Cara menautkan dijelaskan di [Bab 18](18-pengguna-izin-tenant.md).

Ringkasan hak akses yang dipakai di seluruh manual (catatan **Hak akses** di setiap prosedur merujuk ke tabel ini):

| Kemampuan | Siapa |
|---|---|
| Melihat data | Semua peran, untuk perangkat yang ditautkan |
| Mengubah data (geofence, notifikasi, pengemudi, dsb.) | Administrator, Manajer, Operator — kecuali akun **Baca saja** |
| Mengubah perangkat dan grup | Seperti di atas, dan bukan akun **Perangkat baca saja** |
| Mengirim perintah | Administrator, Manajer, Operator — bukan akun **Baca saja** atau **Batasi perintah** |
| **Pengguna**, **Izin** | Manajer, Administrator, Administrator server |
| **Penerusan data**, **Lapisan peta** | Administrator, Administrator server |
| Menu **Admin** | Administrator server (halaman **Log audit** juga untuk Administrator tenant) |

## Status kendaraan: koneksi dan gerak

TrackCore sengaja memisahkan dua hal yang sering tercampur:

**1. Status koneksi** — apakah alat sedang berkomunikasi dengan server.

| Label | Arti |
|---|---|
| **Online** | Alat mengirim data baru-baru ini. |
| **Offline** | Tidak ada data selama batas waktu tertentu (bawaan **10 menit**, diatur administrator dengan `tracking.offlineTimeout`). |
| **Tidak diketahui** | Server belum bisa memastikan (misalnya alat baru, atau koneksi terakhir tidak jelas). |

**2. Status gerak** — apa yang dilakukan kendaraan menurut posisi terakhir.

| Label | Arti |
|---|---|
| **Bergerak** | Kecepatan di atas ambang (bawaan 0,5 m/detik ≈ 1,8 km/j) atau alat melaporkan sedang bergerak. |
| **Diam (mesin hidup)** | Tidak bergerak tetapi kunci kontak/mesin hidup — misalnya menunggu dengan mesin menyala (*idle*). |
| **Berhenti** | Tidak bergerak dan mesin mati. |
| **Data lama** | Posisi terakhir sudah tidak menggambarkan keadaan sekarang: alat **Offline**, atau posisi terakhir lebih lama dari `tracking.offlineTimeout` (bawaan 10 menit). Kecepatan hanya ditampilkan sebagai **Kecepatan terakhir** dan tidak ada perjalanan yang dianggap sedang berjalan. |

Status lain yang mungkin tampil: **Alarm** (ada alarm aktif, misalnya SOS), **Nonaktif** (perangkat dinonaktifkan di data perangkat) dan **Tanpa posisi** (alat terdaftar tetapi belum pernah mengirim posisi).

Contoh: truk yang alatnya kehilangan sinyal di basement parkir akan tampil **Offline** dengan status gerak **Data lama**. Artinya server tidak menerima data lagi; penanda tetap di posisi terakhir yang diketahui, dan kecepatan saat itu tampil sebagai **Kecepatan terakhir** di kartu detail — kendaraan tidak lagi ditampilkan **Bergerak** meskipun data terakhirnya diterima saat melaju. Status tampil berupa teks dan ikon, tidak hanya warna, sehingga tetap terbaca oleh pengguna yang sulit membedakan warna.

> **Tips:** Jika banyak kendaraan mendadak **Offline** bersamaan, kemungkinan masalahnya ada di jaringan atau server, bukan di kendaraan. Lihat [Bab 24](24-pemecahan-masalah.md).

## Bahasa dan satuan

Antarmuka tersedia dalam **Bahasa Indonesia** dan **English**. Bahasa, zona waktu, satuan kecepatan/jarak/volume, format koordinat, tema dan gaya peta diatur per pengguna di **Pengaturan → Akun** ([Bab 02](02-akun-preferensi.md)). Di dalam server semua data disimpan dalam satuan metrik (meter, meter per detik) dan waktu UTC; tampilan di layar dikonversi sesuai preferensi Anda. Manual ini memakai km, km/j dan WIB.

## Batasan yang perlu diketahui

Supaya ekspektasi tim tepat, berikut catatan jujur dari hasil pengujian TrackCore saat manual ini ditulis:

- **Protokol alat** (42 protokol) sudah diuji terhadap seluruh contoh data uji resmi dari proyek Traccar, tetapi **belum diverifikasi dengan alat fisik**. Uji coba dengan unit nyata Anda tetap disarankan sebelum migrasi penuh ([Bab 03](03-perangkat-gps.md), [Lampiran A](lampiran-a-protokol.md)).
- **Kapasitas**: pada server uji laboratorium, target latensi (posisi tampil di layar < 1 detik untuk 95 % data) **tercapai untuk 100, 1.000 dan 5.000 perangkat**, tetapi **belum tercapai untuk 10.000 perangkat**. Untuk armada di atas ±5.000 unit diperlukan server basis data terpisah yang disetel khusus ([Bab 21](21-operasional.md)).
- Ada **10 endpoint API Traccar** yang tidak didukung; daftarnya ada di [Bab 20](20-migrasi-traccar.md).

## Cara membaca manual ini

- Label tombol dan menu ditulis **tebal**, persis seperti di layar berbahasa Indonesia.
- Prosedur ditulis sebagai **Langkah-langkah** bernomor.
- Kotak **Tips** memberi jalan pintas, **Perhatian** memperingatkan risiko, **Hak akses** menjelaskan siapa yang boleh melakukannya.
- Istilah teknis dijelaskan di [Lampiran C — Glosarium](lampiran-c-glosarium.md).

## Lihat juga

- [Bab 01 — Instalasi & setup awal](01-instalasi.md) (untuk administrator sistem)
- [Bab 02 — Masuk, akun & preferensi](02-akun-preferensi.md) (untuk semua pengguna)
- [Bab 04 — Tampilan armada](04-tampilan-armada.md) (pekerjaan sehari-hari)
