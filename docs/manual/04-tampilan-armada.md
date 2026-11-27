# Bab 04 — Tampilan armada (Fleet live)

Halaman **Tampilan armada** adalah layar kerja utama dispatcher dan operator: semua kendaraan yang boleh Anda lihat tampil di daftar dan di peta, dengan posisi yang diperbarui secara langsung. Di bab ini Anda belajar membaca daftar kendaraan, mencari dan memfilter, membuka detail kendaraan, mengikuti kendaraan di peta, serta memakai tampilan ponsel.

> **Hak akses:** Semua peran dapat membuka **Tampilan armada**. Yang tampil hanya perangkat yang ditautkan ke akun Anda (Administrator tenant melihat semuanya). Tombol **Perintah** dan **Bagikan** di kartu detail hanya aktif bagi akun yang berhak (lihat [Bab 11](11-perintah.md) dan [Bab 17](17-berbagi-penerusan-media.md)).

## Membuka halaman

Klik **Tampilan armada** di sidebar (menu paling atas). Halaman ini juga terbuka otomatis setelah Anda masuk.

![Tampilan armada](img/04-fleet.png)

*Gambar 4.1 — Tampilan armada di komputer: daftar kendaraan di kiri, peta di kanan.*

Layar terbagi dua:

- **Daftar kendaraan** (kiri) — berisi kotak pencarian, filter status, pengurutan dan baris-baris kendaraan. Batas antara daftar dan peta dapat digeser untuk melebarkan salah satunya.
- **Peta** (kanan) — penanda setiap kendaraan, legenda, dan tombol kontrol peta di kanan atas.

Di header terdapat sakelar **Langsung** / **Riwayat**, tombol **Tambah perangkat** (bagi yang berhak), lonceng notifikasi ([Bab 10](10-notifikasi.md)), dan tombol **Asisten AI** bila asisten diaktifkan ([Bab 23](23-asisten-ai.md)). **Langsung** adalah tampilan ini; **Riwayat** membuka halaman **Putar ulang** ([Bab 06](06-riwayat-putar-ulang.md)). Jika ada kendaraan yang sedang dipilih, kendaraan itu langsung terpilih juga di halaman riwayat.

## Data langsung (WebSocket)

Posisi baru dikirim server ke peramban melalui sambungan WebSocket, sehingga Anda tidak perlu memuat ulang halaman. Status sambungan ditampilkan sebagai indikator di atas daftar kendaraan:

| Status | Arti |
|---|---|
| **Langsung** | Tersambung; posisi baru muncul dalam hitungan detik. |
| **Menghubungkan…** / **Menyinkronkan…** | Sedang membuka sambungan atau memuat data awal. |
| **Menghubungkan ulang…** | Sambungan terputus (misalnya Wi-Fi putus); peramban mencoba lagi otomatis. |
| **Terputus** | Sambungan ditutup. Muat ulang halaman bila tidak pulih sendiri. |
| **Sesi berakhir** | Sesi login Anda habis. Masuk kembali. |

Bila Anda curiga data tidak segar, gunakan tombol **Muat ulang data langsung**: aplikasi meminta salinan lengkap terbaru dari server. Server juga mengirim ulang data lengkap secara otomatis bila ada pembaruan yang terlewat, dan secara berkala memeriksa ulang sesi serta izin Anda (bawaan setiap 60 detik). Bila izin Anda dicabut, kendaraan yang tidak lagi boleh dilihat hilang dari daftar.

> **Catatan:** Peta tetap bisa dipakai saat internet kantor terganggu sebagian. Bila server ubin peta tidak terjangkau, latar peta kosong tetapi penanda kendaraan, riwayat dan laporan tetap berfungsi ([Bab 21](21-operasional.md)).

## Membaca daftar kendaraan

![Daftar kendaraan](img/04-daftar-kendaraan.png)

*Gambar 4.2 — Daftar kendaraan dengan pencarian, filter status dan pengurutan.*

Bagian atas daftar menampilkan judul **Semua kendaraan** beserta jumlahnya. Setiap baris kendaraan berisi:

- **Ikon kendaraan** — panah arah atau ikon sesuai kategori (lihat [Bab 05](05-gaya-peta-ikon.md)); diputar sesuai arah gerak.
- **Nama kendaraan** dan **kecepatan** terakhir.
- **Status gerak** (**Bergerak**, **Diam (mesin hidup)**, **Berhenti**) dan **status koneksi** (**Online**, **Offline**, **Tidak diketahui**) — lihat penjelasan di [Bab 00](00-pendahuluan.md#status-kendaraan-koneksi-dan-gerak).
- Model alat (misalnya GT06N) dan **Pengemudi** bila alat melaporkan identitas pengemudi (RFID/iButton, [Bab 12](12-pengemudi.md)): nama pengemudi yang terdaftar dengan kode kartu tersebut, diikuti kodenya dalam warna lebih pudar. Kode yang belum terdaftar ditampilkan apa adanya.
- **Alamat** posisi terakhir (atau **Alamat tidak tersedia** bila pencarian alamat tidak aktif) dan waktu pembaruan relatif, misalnya "5 menit yang lalu". Kendaraan yang belum pernah mengirim posisi bertuliskan **Belum ada posisi yang diterima**.
- Tombol bintang untuk **Tambahkan ke favorit** / **Hapus dari favorit**.

![Baris kendaraan dengan status Data lama](img/04-data-lama.png)

*Gambar 4.3 — Baris kendaraan yang alatnya **Offline**: status gerak tampil sebagai **Data lama** (bukan **Bergerak**), dengan waktu pembaruan terakhir di kanan.*

### Langkah-langkah: mencari kendaraan

1. Klik kotak **Cari kendaraan** (atau tekan tombol **/** pada papan ketik dari mana saja di halaman).
2. Ketik sebagian nama, misalnya `Bus` atau `Pamulang`.
3. Daftar langsung menyaring kendaraan yang cocok.

![Hasil pencarian kendaraan](img/04-cari-kendaraan.png)

*Gambar 4.4 — Mencari kendaraan dengan kata "Bus".*

### Langkah-langkah: memfilter berdasarkan status

1. Pada **Filter status**, pilih salah satu: **Semua**, **Bergerak**, **Diam (mesin hidup)**, **Berhenti**, **Offline**, **Alarm** atau **Favorit**.
2. Daftar dan peta hanya menampilkan kendaraan dengan status tersebut.
3. Untuk kembali, pilih **Semua**, atau klik **Hapus filter** bila muncul pesan **Tidak ada kendaraan yang cocok**.

### Langkah-langkah: mengurutkan daftar

1. Buka pilihan **Urutkan**.
2. Pilih **Nama**, **Pembaruan terakhir**, **Kecepatan** atau **Status**.

> **Tips:** Pilihan filter status, pengurutan, dan lapisan geofence/POI di peta diingat oleh peramban Anda, sehingga tetap sama saat Anda membuka halaman ini lagi di komputer yang sama.

### Favorit

Tandai kendaraan yang paling sering Anda pantau dengan bintang. Favorit disimpan per pengguna di server, jadi ikut terbawa saat Anda masuk dari komputer lain. Filter **Favorit** menampilkan hanya kendaraan bertanda bintang. Akun **Pemirsa** dan akun **Baca saja** pun dapat memakai favorit karena ini hanya pengaturan tampilan pribadi.

> **Tips:** Daftar dapat dipakai sepenuhnya dengan papan ketik: tombol panah untuk berpindah baris, **Enter** untuk memilih, **F** untuk menandai favorit.

## Kartu detail kendaraan

Klik baris kendaraan di daftar, atau klik penandanya di peta. Peta bergeser ke kendaraan tersebut dan kartu detail muncul di pojok kiri atas peta. Alamat halaman berubah menjadi `/fleet?device=<id>`; alamat ini dapat disalin dan dikirim ke rekan kerja supaya mereka langsung membuka kendaraan yang sama (asalkan mereka berhak melihatnya).

![Detail kendaraan](img/04-detail-kendaraan.png)

*Gambar 4.5 — Kendaraan terpilih dengan kartu detail di atas peta.*

![Kartu detail kendaraan](img/04-kartu-detail.png)

*Gambar 4.6 — Isi kartu detail: status, tombol tindakan, perjalanan saat ini, dan sensor langsung.*

Isi kartu dari atas ke bawah:

| Bagian | Isi |
|---|---|
| Judul | Nama kendaraan, tombol **Kembali ke daftar** (ponsel) dan **Tutup detail**. |
| **Gerak** | Status gerak dan kecepatan saat ini. |
| **Koneksi** | Status koneksi. |
| **Pembaruan terakhir** | Waktu relatif dan tanggal-jam lengkap data terakhir. |
| Tombol tindakan | **Ikuti**, **Riwayat**, **Perintah**, **Bagikan**, dan bintang favorit. |
| **Perjalanan saat ini** | Bila kendaraan sedang dalam perjalanan (**Sedang berjalan**): waktu **Mulai**, posisi **Sekarang**, **Berlalu**, **Jarak** dan **Kecepatan tertinggi**. Bila sedang parkir: **Parkir sejak** jam tertentu. **Belum ada perjalanan hari ini.** bila belum ada perjalanan. |
| **Sensor langsung** | Nilai sensor dari posisi terakhir, misalnya **Kunci kontak**, **Satelit**, **Jam mesin**, **Level baterai**, **Bahan bakar**, **Odometer**, **Suhu**, **Pintu**, **Mesin diblokir**. Yang tampil hanya sensor yang memang dikirim alat Anda. |
| **Alamat** dan koordinat | Alamat posisi terakhir dan koordinat dalam format pilihan Anda ([Bab 02](02-akun-preferensi.md)). Koordinat dapat diseleksi dan disalin. |

Fungsi tombol tindakan:

- **Ikuti** — peta terus memusatkan kendaraan ini setiap kali posisinya berubah (tombol berubah menjadi **Mengikuti**). Klik lagi untuk berhenti. Mengikuti otomatis berhenti bila Anda memilih kendaraan lain.
- **Riwayat** — membuka **Putar ulang** untuk kendaraan ini ([Bab 06](06-riwayat-putar-ulang.md)).
- **Perintah** — membuka dialog kirim perintah ([Bab 11](11-perintah.md)). Bila akun Anda tidak boleh mengirim perintah, tombol tidak aktif dengan keterangan **Akun Anda tidak dapat mengirim perintah.**
- **Bagikan** — membuat tautan lokasi publik untuk kendaraan ini ([Bab 17](17-berbagi-penerusan-media.md)).

![Mengikuti kendaraan](img/04-ikuti-kendaraan.png)

*Gambar 4.7 — Mode **Mengikuti**: peta selalu berpusat pada kendaraan.*

### Langkah-langkah: memantau satu kendaraan dalam perjalanan

1. Cari kendaraan di daftar, lalu klik barisnya.
2. Pada kartu detail, klik **Ikuti**.
3. Pantau bagian **Perjalanan saat ini** untuk melihat jarak dan waktu sejak berangkat.
4. Setelah selesai, klik **Mengikuti** untuk berhenti, lalu **Tutup detail**.

## Kontrol peta

Tombol di kanan atas peta:

| Tombol | Fungsi |
|---|---|
| **Lapisan peta** | Memilih **Gaya peta**, **Peta abu-abu**, **Penanda kendaraan**, dan **Lapisan tambahan** (**Geofence**, **Titik lokasi**). Dijelaskan lengkap di [Bab 05](05-gaya-peta-ikon.md). |
| **Perbesar** / **Perkecil** | Zoom in / zoom out. |
| **Tampilkan lokasi saya** | Memusatkan peta ke lokasi perangkat Anda (peramban akan meminta izin lokasi). Bila gagal muncul pesan **Lokasi Anda tidak tersedia.** |
| **Tampilkan semua kendaraan** | Mengatur zoom agar semua kendaraan yang tampil muat di layar (*fit all*). |

Peta juga dapat digeser dengan menyeret mouse, di-zoom dengan roda mouse, atau dengan papan ketik (tombol panah untuk menggeser, **+**/**-** untuk zoom) setelah peta difokuskan. Peta dibuka tegak menghadap utara dan datar (2D). Peta dapat diputar dengan klik kanan + seret (atau dua jari di layar sentuh) dan, pada gaya peta vektor, dimiringkan dengan tombol **Tampilan 3D** atau **Shift** + panah atas/bawah (**Shift** + panah kiri/kanan memutar). Bila peta diputar atau dimiringkan, muncul tombol kompas **Kembali ke utara dan tampilan datar**.

### Pengelompokan (cluster)

Bila banyak kendaraan berdekatan dan peta diperkecil, penandanya digabung menjadi satu lingkaran berisi angka jumlah kendaraan. Klik lingkaran itu untuk memperbesar ke area tersebut. Pada zoom yang cukup dekat (di atas zoom 14) semua kendaraan tampil satu per satu. Administrator dapat mematikan pengelompokan lewat pengaturan **Kelompokkan penanda** (`map.clustering`) di **Admin → Pengaturan server** ([Bab 05](05-gaya-peta-ikon.md)).

### Legenda

![Legenda peta](img/04-legenda.png)

*Gambar 4.8 — Legenda peta dengan jumlah kendaraan per status.*

Legenda di pojok peta menampilkan jumlah kendaraan per status gerak (**Bergerak**, **Diam (mesin hidup)**, **Berhenti**), jumlah kendaraan **Offline**, dan — bila ada — kendaraan online dengan posisi **Data lama**. Gunakan sebagai ringkasan cepat kondisi armada pagi hari.

> **Catatan:** Jumlah per status gerak hanya menghitung kendaraan dengan posisi terkini. Kendaraan **Offline** dihitung sebagai **Offline** saja, dan kendaraan online yang posisinya lebih lama dari batas `tracking.offlineTimeout` dihitung sebagai **Data lama** — keduanya tidak pernah dihitung **Bergerak**, meskipun data terakhir diterima saat kendaraan melaju. Kecepatan saat itu tetap terlihat sebagai **Kecepatan terakhir** di kartu detail; perhatikan selalu **Pembaruan terakhir**.

### Geofence dan titik lokasi di peta

Buka **Lapisan peta**, lalu nyalakan **Geofence** dan/atau **Titik lokasi** di bagian **Lapisan tambahan** untuk menampilkan zona dan POI di atas peta armada. Lapisan overlay dari penyedia luar yang dikonfigurasi administrator juga tampil di sini ([Bab 09](09-geofence-poi.md)).

## Tampilan di ponsel

Di layar kecil (ponsel), peta memenuhi layar dan daftar kendaraan berada di **panel bawah** (*bottom sheet*) yang dapat ditarik naik-turun.

![Panel bawah ringkas](img/04-mobile-ringkas.png)

*Gambar 4.9 — Panel bawah dalam posisi ringkas: jumlah kendaraan per status dan kotak pencarian.*

Panel memiliki tiga posisi:

1. **Ringkas** — hanya ringkasan jumlah **Bergerak**, **Diam (mesin hidup)**, **Berhenti**, **Offline**, dan kotak **Cari kendaraan**.
2. **Setengah** — daftar kendaraan lengkap dengan filter, terbuka otomatis saat Anda mulai mengetik pencarian atau memilih kendaraan.
3. **Penuh** — daftar memenuhi layar.

Tarik pegangan di atas panel (**Ubah ukuran panel**) atau ketuk untuk berpindah posisi.

![Daftar di panel bawah](img/04-mobile-daftar.png)

*Gambar 4.10 — Panel bawah dibentangkan: daftar kendaraan.*

Saat Anda mengetuk kendaraan, kartu detail tampil di dalam panel bawah. Ketuk **Kembali ke daftar** untuk kembali.

![Detail kendaraan di ponsel](img/04-mobile-detail.png)

*Gambar 4.11 — Kartu detail kendaraan di ponsel.*

Menu navigasi lain dibuka dengan tombol menu di kiri atas (**Buka navigasi**).

![Menu navigasi di ponsel](img/04-mobile-menu.png)

*Gambar 4.12 — Menu navigasi di ponsel.*

> **Tips:** Untuk dispatcher lapangan, simpan alamat TrackCore sebagai pintasan di layar utama ponsel (menu peramban **Tambahkan ke layar utama**) agar dapat dibuka seperti aplikasi.

## Daftar kosong?

- **Belum ada kendaraan** — belum ada perangkat yang ditautkan ke akun Anda. Bila Anda berhak, klik **Tambah perangkat** ([Bab 03](03-perangkat-gps.md)); bila tidak, minta administrator menautkan perangkat ([Bab 18](18-pengguna-izin-tenant.md)).
- **Tidak ada kendaraan yang cocok** — filter atau pencarian terlalu sempit. Klik **Hapus filter**.
- Kendaraan ada di daftar tetapi tidak di peta — kendaraan belum pernah mengirim posisi (**Belum ada posisi yang diterima**). Periksa konfigurasi alat ([Bab 03](03-perangkat-gps.md), [Bab 24](24-pemecahan-masalah.md)).

## Ringkasan

- **Tampilan armada** menampilkan semua kendaraan Anda secara langsung lewat WebSocket.
- Gunakan **Cari kendaraan** (tombol **/**), **Filter status**, **Urutkan** dan **Favorit** untuk menemukan kendaraan dengan cepat.
- Kartu detail berisi status, perjalanan saat ini, sensor, serta tombol **Ikuti**, **Riwayat**, **Perintah**, **Bagikan**.
- Di ponsel, daftar ada di panel bawah yang dapat ditarik.

## Lihat juga

- [Bab 05 — Gaya peta & ikon kendaraan](05-gaya-peta-ikon.md)
- [Bab 06 — Riwayat & putar ulang](06-riwayat-putar-ulang.md)
- [Bab 08 — Aktivitas / event](08-aktivitas-event.md)
