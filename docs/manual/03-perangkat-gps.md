# Bab 03 — Menghubungkan perangkat GPS

Di bab ini Anda akan belajar mendaftarkan alat GPS (perangkat) di TrackCore, mengisi data kendaraannya, memilih ikon, mengelompokkan perangkat ke dalam grup bertingkat, memakai atribut kustom, mengatur odometer dan jam mesin, mengimpor dan mengekspor daftar perangkat lewat berkas CSV, lalu mengarahkan alat fisik atau ponsel agar mengirim posisi ke server Anda. Di akhir bab dijelaskan apa yang terjadi bila ada alat tak dikenal yang mencoba terhubung.

Alur singkatnya selalu sama:

1. Administrator server memastikan **protokol** alat Anda aktif dan port-nya terbuka (lihat [Bab 19](19-administrasi-server.md)).
2. Anda mendaftarkan perangkat di halaman **Perangkat** dengan **pengenal** (biasanya IMEI) yang persis sama dengan yang dikirim alat.
3. Alat diatur supaya mengirim data ke alamat IP/domain dan port server TrackCore.
4. Begitu data pertama diterima, perangkat tampil **Online** dan muncul di peta.

## Halaman Perangkat

Buka menu **Perangkat** di kelompok **Armada** pada sidebar.

![Halaman Perangkat](img/03-perangkat.png)

*Gambar 3.1 — Halaman **Perangkat**: kotak **Cari**, filter **Semua status** dan **Semua grup**, tombol **Impor CSV**/**Ekspor CSV**, lalu tabel enam perangkat demo (semuanya **Offline**, protokol `gt06`) dengan jumlah baris dan pengatur kerapatan di bawahnya; tombol **Tambah perangkat** di kanan atas.*

Bagian-bagian halaman:

- **Kotak pencarian** (bertuliskan **Cari**) — ketik sebagian nama atau IMEI; tabel tersaring otomatis.
- **Filter status koneksi** (**Semua status**, **Online**, **Offline**, **Tidak diketahui**) dan **filter grup** (**Semua grup** atau grup tertentu).
- Tombol **Impor CSV** dan **Ekspor CSV** di kanan (lihat [Impor dan ekspor CSV](#impor-dan-ekspor-csv)).
- **Tabel perangkat** dengan kolom **Nama**, **Pengenal (IMEI)**, **Status**, **Grup**, **Model**, **Telepon / SIM**, **Kategori** (dengan ikon kendaraannya), **Protokol** (misalnya `gt06`; tanda "–" bila alat belum pernah terhubung) dan **Pembaruan terakhir** (misalnya "3 jam lalu"; arahkan kursor untuk melihat tanggal dan jam lengkap). Klik judul kolom untuk mengurutkan. Di layar ponsel, kolom Grup, Model, Telepon / SIM, Kategori dan Protokol disembunyikan.
- Di bawah tabel tertulis jumlah baris (misalnya "6 baris") dan dua tombol **Kerapatan baris** untuk memilih tampilan **Lega** atau **Rapat**.
- Di samping nama dapat muncul label **Nonaktif** (perangkat dimatikan) atau **Kedaluwarsa** (waktu kedaluwarsa sudah lewat).

Klik sebuah baris untuk membuka formulir perangkat. Tombol **⋮** di ujung kanan baris membuka menu tindakan:

![Menu tindakan perangkat](img/03-menu-perangkat.png)

*Gambar 3.2 — Menu tindakan perangkat "Bus Pondok Aren 06": **Ubah**, **Tampilkan di peta**, **Tampilkan riwayat**, **Koneksi**, **Atribut efektif**, **Odometer & jam mesin** dan **Hapus**.*

| Tindakan | Fungsi |
|---|---|
| **Ubah** (atau **Lihat** bila Anda tidak boleh mengubah) | Membuka formulir perangkat. |
| **Tampilkan di peta** | Membuka **Tampilan armada** dan memusatkan peta ke perangkat ini ([Bab 04](04-tampilan-armada.md)). |
| **Tampilkan riwayat** | Membuka riwayat/putar ulang perangkat ini ([Bab 06](06-riwayat-putar-ulang.md)). |
| **Koneksi** | Menautkan perangkat ke geofence, notifikasi, pengemudi, atribut terhitung, perintah tersimpan, perawatan dan kalender. Perubahan langsung disimpan. |
| **Atribut efektif** | Menampilkan gabungan atribut dari server, grup dan perangkat (lihat [Atribut efektif](#atribut-efektif)). |
| **Odometer & jam mesin** | Menyetel ulang odometer dan jam mesin (lihat [Odometer dan jam mesin](#odometer-dan-jam-mesin)). |
| **Hapus** | Menghapus perangkat setelah konfirmasi. Tindakan ini tidak dapat dibatalkan. |

> **Catatan:** Anda hanya melihat perangkat yang ditautkan ke akun Anda, langsung atau melalui grup. Perangkat yang Anda buat sendiri otomatis ditautkan ke akun Anda. Administrator tenant melihat semua perangkat di tenant.

## Menambah perangkat

> **Hak akses:** Administrator, Manajer dan Operator, kecuali akun **Baca saja** atau **Perangkat baca saja**. Isian **Waktu kedaluwarsa** hanya boleh diisi atau diubah oleh **Administrator**. Bila akun Anda memiliki **Batas perangkat**, perangkat baru ditolak setelah batas tercapai (pesan "Kuota akun Anda telah tercapai.").

### Langkah-langkah: mendaftarkan perangkat baru

1. Buka **Perangkat**, lalu klik **Tambah perangkat** di header. Cara lain: tombol **Tambah** di header → **Perangkat**.
2. Isi **Nama**, misalnya "Truk BSD 07" atau nomor polisi "B 1234 TJS".
3. Isi **Pengenal (IMEI)** dengan pengenal unik yang dikirim alat (lihat penjelasan di bawah).
4. Lengkapi isian lain bila perlu (tabel berikut), pilih **Kategori** (ikon kendaraan).
5. Klik **Simpan**. Muncul pemberitahuan **Dibuat** dan perangkat tampil di tabel dengan status **Tidak diketahui** atau **Offline** sampai alat mengirim data.

![Formulir Tambah perangkat](img/03-form-perangkat.png)

*Gambar 3.3 — Formulir **Tambah perangkat**: isian data perangkat dua kolom, editor **Atribut**, dan tombol **Kategori** di bagian bawah yang menampilkan kategori terpilih.*

| Isian | Keterangan |
|---|---|
| **Nama** (wajib) | Nama yang tampil di peta, daftar dan laporan. Maksimal 200 karakter. |
| **Pengenal (IMEI)** (wajib) | Pengenal unik yang dikirim oleh pelacak; tanpa spasi, maksimal 128 karakter. Untuk kebanyakan alat GPS ini adalah IMEI 15 digit; untuk ponsel dengan Traccar Client ini adalah **Device identifier** di aplikasi. |
| **Grup** | Grup tempat perangkat berada (**Tidak ada** bila tanpa grup). Perangkat mewarisi atribut, geofence dan notifikasi grupnya. |
| **Model** | Tipe alat, misalnya "GT06N" atau "FMB920". Sebagai catatan, dan pada beberapa protokol juga dipakai untuk menyesuaikan cara membaca data alat. |
| **Telepon / SIM** | Nomor kartu SIM di dalam alat, misalnya 081234567890. Diperlukan bila Anda mengirim perintah lewat SMS ([Bab 11](11-perintah.md)). |
| **Kontak** | Penanggung jawab atau catatan kontak, misalnya "Pak Budi – Pool Serpong". |
| **Kalender** | Kalender yang dikaitkan dengan perangkat (lihat [Bab 16](16-atribut-kalender-telemetri.md)). |
| **Waktu kedaluwarsa** | Setelah waktu ini perangkat dianggap kedaluwarsa dan datanya ditolak. Kosongkan bila tidak dipakai. Hanya Administrator. |
| **Nonaktif** | Sakelar untuk menghentikan pelacakan: perangkat nonaktif tidak dilacak. |
| **Atribut** | Pasangan kunci–nilai bebas (lihat [Atribut kustom](#atribut-kustom)). |
| **Kategori** | Ikon kendaraan di peta dan daftar. |

> **Perhatian:** Pengenal harus unik di **seluruh server**, bukan hanya di tenant Anda. Bila pengenal sudah dipakai perangkat lain (termasuk di tenant lain), penyimpanan ditolak dengan pesan bahwa pengenal sudah terdaftar. Hubungi administrator server bila Anda yakin alat itu milik Anda.

> **Tips:** Tidak yakin pengenal mana yang dikirim alat? Arahkan dulu alat ke server, lalu minta administrator server membuka halaman **Admin → Perangkat tak dikenal**. Pengenal yang dikirim alat tercatat persis di sana dan dapat langsung didaftarkan (lihat [Perangkat tak dikenal](#perangkat-tak-dikenal)).

> **Catatan:** Protokol tidak dipilih di formulir. TrackCore mengenali protokol secara otomatis dari port tempat alat terhubung, lalu mencatatnya pada perangkat. Protokol tampil di kolom **Protokol** pada tabel dan, saat mengubah perangkat, sebagai baris "Protokol: …" di formulir. Sebelum alat pertama kali terhubung, tertulis **belum dilaporkan (diisi saat koneksi pertama)**.

### Memilih ikon kendaraan (Kategori)

Bagian **Kategori** di bawah formulir menampilkan ikon dan nama kategori yang sedang dipilih (bawaan: **Bawaan**). Klik tombol itu untuk membuka kotak-kotak ikon, lalu klik salah satu untuk memilih; kotak yang terpilih diberi bingkai dan nama di tombol ikut berubah. Klik tombol lagi untuk menutup kotak ikon. Ikon ditampilkan di peta dan daftar, diputar sesuai arah perjalanan. Pemilih ini juga dapat dipakai dengan papan ketik: tombol panah untuk berpindah dan memilih, **Home**/**End** untuk ke awal/akhir.

![Pemilih Kategori di formulir perangkat](img/03-form-perangkat-ikon.png)

*Gambar 3.4 — Bagian **Kategori** setelah tombolnya diklik: kotak-kotak ikon terbuka di formulir perangkat.*

![Daftar ikon kendaraan](img/03-pilih-ikon.png)

*Gambar 3.5 — Ke-22 pilihan ikon kendaraan.*

Daftar kategori yang tersedia (kode di kolom kedua dipakai di berkas CSV):

| Label di pemilih | Kode CSV | Label di pemilih | Kode CSV |
|---|---|---|---|
| Bawaan | `default` | Orang | `person` |
| Hewan | `animal` | Pikap | `pickup` |
| Sepeda | `bicycle` | Pesawat | `plane` |
| Perahu | `boat` | Kapal | `ship` |
| Bus | `bus` | Traktor | `tractor` |
| Mobil | `car` | Kereta | `train` |
| Karavan | `camper` | Trem | `tram` |
| Derek | `crane` | Bus listrik troli | `trolleybus` |
| Helikopter | `helicopter` | Truk | `truck` |
| Sepeda motor | `motorcycle` | Van | `van` |
| Kendaraan off-road | `offroad` | Skuter | `scooter` |

Gaya penanda di peta (ikon kendaraan atau panah arah) diatur per pengguna; lihat [Bab 05](05-gaya-peta-ikon.md).

### Mengubah dan menghapus perangkat

- Klik baris perangkat (atau **⋮** → **Ubah**), ubah isian, lalu klik **Simpan**. Muncul pemberitahuan **Tersimpan**.
- Untuk menghapus: **⋮** → **Hapus**, lalu konfirmasi pada dialog **Hapus item?**.

> **Hak akses:** sama seperti menambah perangkat. Pengguna tanpa hak ubah tetap dapat membuka formulir dalam mode lihat (**Lihat**) dan melihat pemberitahuan **Akses baca saja**.

### Menonaktifkan perangkat dan waktu kedaluwarsa

Gunakan sakelar **Nonaktif** untuk alat yang dilepas sementara, kendaraan yang dijual, atau kontrak pelanggan yang dihentikan. Gunakan **Waktu kedaluwarsa** bila masa layanan berakhir pada tanggal tertentu.

Akibat keduanya sama: bila alat mencoba mengirim data, server menolak sambungannya dan **tidak menyimpan** posisinya. Di tabel muncul label **Nonaktif** atau **Kedaluwarsa** di samping nama. Riwayat yang sudah tersimpan tetap ada. Untuk mengaktifkan kembali, matikan sakelar **Nonaktif** atau kosongkan/undur **Waktu kedaluwarsa**.

## Atribut kustom

Bagian **Atribut** pada formulir perangkat (dan grup) menyimpan data tambahan berupa pasangan kunci–nilai.

1. Klik **Tambah atribut**.
2. Isi kunci (kolom bertuliskan *atribut*), pilih jenis nilai **Teks**, **Angka** atau **Boolean**, lalu isi nilainya (untuk Boolean pilih **Benar** atau **Salah**).
3. Ulangi untuk atribut lain. Hapus baris dengan ikon tempat sampah.
4. Klik **Simpan** pada formulir.

Contoh pemakaian: kunci `nopol` bernilai "B 1234 TJS", atau `pool` bernilai "Serpong". Kunci yang sama tidak boleh dipakai dua kali (muncul pesan **Kunci duplikat**). Beberapa fitur TrackCore membaca atribut dengan kunci tertentu, misalnya pengaturan batas kecepatan atau perjalanan; kunci-kunci tersebut dijelaskan di bab fiturnya masing-masing ([Bab 10](10-notifikasi.md), [Bab 16](16-atribut-kalender-telemetri.md)).

> **Catatan:** Atribut kustom berbeda dengan **Atribut terhitung** (rumus yang menghitung nilai baru dari data posisi). Atribut terhitung ditautkan lewat **Koneksi** dan dibahas di [Bab 16](16-atribut-kalender-telemetri.md).

### Atribut efektif

Atribut dapat diisi di beberapa tingkat. TrackCore menggabungkannya dengan urutan berikut; nilai yang lebih bawah menimpa yang di atasnya:

1. nilai bawaan server (diatur administrator server),
2. grup paling atas, lalu subgrup di bawahnya, sampai grup tempat perangkat berada,
3. atribut perangkat itu sendiri (selalu diutamakan).

Untuk melihat hasil akhirnya, pilih **⋮** → **Atribut efektif** pada perangkat.

![Dialog Atribut efektif](img/03-atribut-efektif.png)

*Gambar 3.6 — Dialog **Atribut efektif** untuk "Bus Pondok Aren 06": daftar kunci dan nilai hasil penggabungan.*

Bila tidak ada atribut sama sekali, dialog menampilkan **Tidak ada atribut untuk perangkat ini atau grupnya.**

> **Hak akses:** semua peran dapat membuka dialog ini untuk perangkat yang ditautkan kepadanya.

## Odometer dan jam mesin

Odometer (total jarak) dan jam mesin akumulasi dipakai oleh laporan dan jadwal perawatan. Saat memasang alat di kendaraan lama, samakan nilainya dengan odometer di dasbor kendaraan.

### Langkah-langkah: menyetel odometer dan jam mesin

1. Pada perangkat, pilih **⋮** → **Odometer & jam mesin**.
2. Dialog terbuka dengan nilai saat ini dari posisi terakhir. Isi **Odometer** (dalam satuan jarak preferensi Anda, misalnya km) dan **Jam mesin (jam)**. Nilai desimal diperbolehkan (hingga dua angka di belakang koma).
3. Klik **Simpan**. Muncul pemberitahuan **Akumulator diperbarui**.

Nilai baru berlaku untuk perhitungan berikutnya; riwayat sebelumnya tetap menyimpan nilai lama.

> **Perhatian:** Perangkat harus sudah pernah mengirim posisi. Bila belum, dialog menampilkan pesan **Perangkat ini belum mengirim posisi, sehingga odometer dan jam mesin belum dapat diatur.** Tunggu sampai data pertama masuk.

> **Hak akses:** Administrator, Manajer dan Operator, kecuali akun **Baca saja** atau **Perangkat baca saja**. Menu ini tidak tampil untuk akun tersebut maupun untuk Pemirsa.

## Grup bertingkat

Grup mengelompokkan perangkat, misalnya per wilayah lalu per divisi. Grup dapat bersarang (grup di dalam grup). Atribut, geofence dan notifikasi yang ditautkan ke sebuah grup turun ke semua anggotanya, termasuk anggota subgrup.

Buka **Grup** di kelompok **Armada** pada sidebar.

![Halaman Grup](img/03-grup.png)

*Gambar 3.7 — Halaman **Grup**: hierarki "Tangerang Selatan" (6 perangkat) dengan subgrup "Field Service" (3 perangkat) dan "Logistics" (2 perangkat); panel kanan menunggu grup dipilih.*

- Di kiri tampil **Hierarki grup** berbentuk pohon. Di samping setiap grup tertulis jumlah perangkat ("3 perangkat"), termasuk perangkat di subgrupnya. Kotak **Cari** di atas menyaring pohon berdasarkan nama grup.
- Klik sebuah grup untuk melihat **Detail grup** di panel kanan: **Jalur** (misalnya "Tangerang Selatan / Logistics"), jumlah **Perangkat** ("2 langsung · 2 total"), jumlah **Subgrup**, dan **Atribut** bila ada. Panel ini juga berisi tombol **Ubah**, **Tambah subgrup**, **Koneksi** dan **Hapus**. Di layar sempit panel ini berada di bawah pohon.
- Klik dua kali sebuah grup (atau tekan **Enter**) untuk langsung membuka formulirnya. Dengan papan ketik: panah atas/bawah untuk berpindah, panah kanan/kiri untuk membentangkan atau menciutkan.

> **Hak akses:** membuat, mengubah dan menghapus grup: Administrator, Manajer dan Operator, kecuali akun **Baca saja** atau **Perangkat baca saja**. Mengubah **Koneksi** grup: bukan akun **Baca saja**/Pemirsa.

### Langkah-langkah: membuat grup dan subgrup

1. Klik **Tambah grup** di header (atau **Tambah** → **Grup**). Untuk subgrup, pilih dulu grup induknya di pohon lalu klik **Tambah subgrup** di panel detail; **Grup induk** langsung terisi.
2. Isi **Nama**, misalnya "Logistics".
3. Pilih **Grup induk**. Pilih **Tidak ada (tingkat atas)** untuk grup paling atas. Daftar grup induk ditampilkan lengkap dengan jalurnya.
4. Tambahkan **Atribut** bila perlu.
5. Klik **Simpan**.

![Formulir Tambah grup](img/03-form-grup.png)

*Gambar 3.8 — Formulir **Tambah grup** dengan isian **Nama**, **Grup induk** dan **Atribut**.*

Untuk memindahkan grup, ubah **Grup induk**-nya. Grup tidak dapat dipindahkan ke dirinya sendiri atau ke salah satu subgrupnya.

Untuk memasukkan perangkat ke grup, buka formulir perangkat lalu pilih isian **Grup**. Satu perangkat berada di satu grup.

### Menautkan geofence, notifikasi, dan lainnya ke grup

Klik **Koneksi** di panel detail grup. Anda dapat menautkan **Geofence**, **Notifikasi**, **Pengemudi**, **Atribut terhitung**, **Perintah tersimpan** dan **Perawatan**. Semua perangkat di grup tersebut dan subgrupnya ikut memakai tautan ini. Perubahan langsung disimpan.

### Menghapus grup

Pilih grup, klik **Hapus**, lalu konfirmasi. Subgrup dan perangkat di dalamnya **tidak ikut terhapus**; semuanya dipindahkan ke grup induk dari grup yang dihapus (atau menjadi tanpa grup bila grup itu berada di tingkat atas).

## Impor dan ekspor CSV

Untuk mendaftarkan puluhan atau ratusan alat sekaligus, gunakan berkas CSV (bisa dibuat dengan Excel, LibreOffice atau Google Sheets lalu disimpan sebagai CSV berpemisah koma).

> **Hak akses:** **Impor CSV**: Administrator, Manajer dan Operator, kecuali akun **Baca saja** atau **Perangkat baca saja**. **Ekspor CSV**: semua pengguna, untuk perangkat yang terlihat olehnya.

### Format berkas

Baris pertama wajib berupa header dan minimal berisi kolom `uniqueId`. Kolom yang dikenali:

| Kolom | Isi |
|---|---|
| `uniqueId` | Pengenal (IMEI). Wajib. Dipakai sebagai kunci pencocokan. |
| `name` | Nama perangkat. Wajib untuk perangkat baru. |
| `groupId` | **ID** grup (kode panjang seperti `ce5672d3-9f1c-…`, seperti di hasil **Ekspor CSV**) atau **nama** grup persis (huruf besar/kecil tidak dibedakan). Bila ada beberapa grup dengan nama yang sama, gunakan ID-nya. |
| `phone` | Telepon / SIM. |
| `model` | Model. |
| `contact` | Kontak. |
| `category` | Kode kategori (lihat tabel kategori di atas), misalnya `truck`. |
| `disabled` | `true` atau `false`. |
| `expirationTime` | Waktu kedaluwarsa dalam format ISO-8601, misalnya `2027-06-30T17:00:00Z` (= 1 Juli 2027 pukul 00.00 WIB). Hanya Administrator. |
| `attributes` | Atribut dalam format JSON, misalnya `{"nopol":"B 1234 TJS"}`. |

Kolom lain di luar daftar ini diabaikan (dialog akan memberi tahu: **Kolom tak dikenal akan diabaikan: …**). Satu kali impor maksimal 10.000 baris.

Contoh berkas:

```csv
uniqueId,name,phone,model,contact,category,attributes
868120300000011,Truk BSD 07,081234567890,GT06N,Pak Budi,truck,"{""nopol"":""B 9012 TJS""}"
868120300000029,Van Serpong 08,081298765432,GT06N,Bu Sari,van,{}
868120300000037,Motor Pamulang 09,,GT06N,,motorcycle,{}
```

> **Tips:** Sel yang berisi koma atau tanda kutip (seperti JSON atribut) harus diapit tanda kutip ganda, dan tanda kutip di dalamnya ditulis dua kali (`""`). Program spreadsheet melakukan ini otomatis saat menyimpan sebagai CSV.

> **Perhatian:** Untuk perangkat yang sudah ada, hanya kolom yang ada di header yang diubah. Namun bila kolom ada di header dan **selnya kosong**, nilainya akan **dikosongkan**; misalnya sel `groupId` kosong melepas perangkat dari grupnya. Hapus kolom dari header bila Anda tidak ingin mengubahnya.

### Langkah-langkah: impor perangkat

1. Di halaman **Perangkat**, klik **Impor CSV**. Dialog **Impor perangkat dari CSV** terbuka.
2. Klik **Pilih berkas** di bagian **Berkas CSV**, atau tempel isi CSV di kotak **Atau tempel CSV**. Klik **Unduh templat** bila Anda ingin contoh berkas kosong dengan header lengkap.
3. Klik **Validasi (uji coba)**. Server memeriksa setiap baris **tanpa menyimpan apa pun**.
4. Periksa **Hasil uji coba — belum ada yang disimpan** (penjelasan di bawah). Perbaiki berkas bila ada galat, lalu validasi ulang.
5. Klik **Impor**. Bila masih ada baris bergalat, tombolnya bertuliskan **Impor baris yang valid**: baris yang benar disimpan, baris bergalat dilewati.
6. Setelah selesai tampil **Impor selesai** beserta ringkasannya, dan pemberitahuan "Perangkat diimpor: … dibuat, … diperbarui, … tidak berubah". Klik **Tutup**.

![Dialog Impor perangkat dari CSV](img/03-impor-csv.png)

*Gambar 3.9 — Dialog **Impor perangkat dari CSV**: pilihan berkas dan **Unduh templat** di kiri, kotak tempel CSV di kanan, tombol **Validasi (uji coba)** dan **Impor** di bawah.*

> **Catatan:** Tombol **Impor** baru dapat diklik setelah validasi berhasil dan ada minimal satu baris yang akan dibuat atau diperbarui. Bila Anda mengubah isi CSV setelah validasi, hasilnya dibuang dan Anda perlu memvalidasi ulang.

**Membaca laporan hasil.** Bagian atas laporan berisi kotak ringkasan **Baris**, **Dibuat**, **Diperbarui**, **Tidak berubah** dan **Galat**. Di bawahnya ada tabel per baris dengan kolom **Baris**, **Pengenal (IMEI)**, **Status** (**Dibuat**, **Diperbarui**, **Tidak berubah** atau **Galat**) dan **Pesan**. Baris bergalat selalu ditampilkan paling atas; centang **Hanya tampilkan galat** untuk menyembunyikan baris lain.

- Nomor **Baris** sama dengan nomor baris di spreadsheet (header adalah baris 1, data pertama baris 2).
- Pengenal yang sudah terdaftar dan terlihat oleh Anda dihitung sebagai **Diperbarui** bila ada kolom yang berubah, atau **Tidak berubah** bila semua kolom sama (baris itu tidak ditulis ulang).
- Pengenal yang sudah dipakai perangkat yang tidak terlihat oleh Anda (pengguna lain atau tenant lain) tampil sebagai **Galat** sejak uji coba, tanpa menampilkan pemilik atau nama perangkat tersebut.
- Pesan galat berasal dari server dan berbahasa Inggris. Contoh yang sering muncul:

| Pesan | Arti dan perbaikan |
|---|---|
| `name: required` | Perangkat baru wajib punya nama. Isi kolom `name`. |
| `uniqueId: must not contain whitespace` | Pengenal mengandung spasi. Hapus spasinya. |
| `groupId: group not found …` | Isi `groupId` bukan ID atau nama grup yang terlihat oleh Anda. |
| `groupId: several groups have this name, use the group id` | Nama grup tidak unik. Gunakan ID grup. |
| `category: unknown category` | Kode kategori salah. Gunakan kode dari tabel kategori. |
| `disabled: must be true or false` | Isi `true` atau `false`. |
| `expirationTime: must be ISO-8601` | Gunakan format seperti `2027-06-30T17:00:00Z`. |
| `attributes: must be a JSON object` | JSON atribut tidak valid. Periksa tanda kutip dan kurung kurawal. |
| `a device with this identifier is already registered` | Pengenal sudah dipakai perangkat yang tidak terlihat oleh Anda (misalnya di tenant lain). |
| `malformed CSV row` | Baris rusak, biasanya tanda kutip tidak tertutup. |

### Ekspor CSV

Klik **Ekspor CSV** untuk mengunduh semua perangkat yang terlihat oleh Anda sebagai berkas `devices-TTTTBBHH.csv`. Kolomnya sama dengan format impor, sehingga berkas ini cocok sebagai cadangan sederhana, untuk diedit massal, lalu diimpor kembali.

> **Catatan:** Demi keamanan saat dibuka di Excel, nilai yang diawali `=`, `+`, `-` atau `@` diberi awalan tanda kutip tunggal (`'`) di berkas ekspor; nomor telepon berformat `+62…` tertulis `'+62…`. Saat diimpor ulang, tanda kutip pelindung itu dibuang otomatis, sehingga berkas ekspor dapat langsung diimpor kembali (baris yang tidak diubah tampil **Tidak berubah**).

## Mengaktifkan protokol dan port

Setiap merek/keluarga alat GPS berbicara dengan "bahasa" (protokol) masing-masing, dan setiap protokol mendengarkan di port tersendiri di server. Alat GT06 misalnya mengirim ke port 5023, Teltonika ke port 5027.

> **Hak akses:** mengaktifkan protokol dan membuka port adalah tugas **Administrator server** (menu **Admin → Protokol & port**, [Bab 19](19-administrasi-server.md)) dan administrator sistem (firewall, `compose.yaml`, [Bab 01](01-instalasi.md)).

Hal yang perlu diketahui:

- Pada instalasi dengan wizard setup, protokol **GT06 (5023/TCP)**, **Teltonika (5027/TCP dan UDP)** dan **OsmAnd/Traccar Client (5055/HTTP)** diaktifkan secara bawaan. Protokol lain harus diaktifkan dulu.
- Port protokol harus dapat dijangkau langsung dari internet (dibuka di firewall dan dipetakan di `compose.yaml`). Port ini **tidak** melewati reverse proxy web (Caddy/nginx).
- Mengubah port lewat halaman Admin langsung memulai ulang listener-nya, tetapi pemetaan port Docker di `compose.yaml` dan firewall tetap harus disesuaikan secara manual.

![Halaman Protokol & port](img/19-protokol.png)

*Gambar 3.10 — **Admin → Protokol & port** (khusus Administrator server): daftar 42 protokol (filter **Diimplementasikan**) dengan kolom **Protokol**, **Port**, **Transport**, **Aktif**, **Listener**, **Sesi** dan **Sumber**, serta tombol pensil untuk mengubah. Baris-baris teratas yang tampil di sini semuanya **Nonaktif** dengan sumber **Bawaan**.*

Untuk mengaktifkan atau memindahkan port sebuah protokol, Administrator server mengklik ikon pensil di baris protokol tersebut, lalu mengatur sakelar **Aktif**, isian **Port** dan pilihan **Transport**, kemudian **Simpan**.

![Dialog Ubah protokol](img/19-ubah-protokol.png)

*Gambar 3.11 — Dialog **Ubah GT06**: peringatan bahwa listener akan dimulai ulang, sakelar **Aktif**, isian **Port** (5023), pilihan **Transport** (TCP), dan catatan teknis protokol di bawahnya.*

> **Catatan:** Catatan teknis di bagian bawah dialog berasal dari manifest protokol dan ditulis dalam bahasa Inggris (hasil uji, perbedaan dengan Traccar). Isinya untuk administrator; ringkasannya dalam bahasa Indonesia ada di [Lampiran A](lampiran-a-protokol.md).

Ringkasan protokol yang paling umum dipakai:

| Protokol | Port bawaan | Transport | Contoh alat |
|---|---|---|---|
| `gt06` | 5023 | TCP | Concox/Jimi keluarga GT06 |
| `teltonika` | 5027 | TCP, UDP | Teltonika FMxxx |
| `osmand` | 5055 | HTTP | Ponsel dengan Traccar Client atau OsmAnd |
| `h02` | 5013 | TCP, UDP | Alat berprotokol H02 |
| `gps103` | 5001 | TCP, UDP | GPS103, TK103-2, Coban |
| `tk103` | 5002 | TCP, UDP | TK103, Coban |
| `gl200` | 5004 | TCP, UDP | Queclink GL/GV/GT |
| `jt808` | 5015 | TCP | Alat standar JT/T 808 |
| `meitrack` | 5020 | TCP, UDP | Meitrack MVT/T/TC/P |
| `suntech` | 5011 | TCP | Suntech ST-series |
| `ruptela` | 5046 | TCP | Ruptela FM-Eco/FM-Pro |
| `wialon` | 5039 | TCP, UDP | Alat berprotokol Wialon IPS |

Daftar lengkap ke-42 protokol beserta perintah yang didukung ada di [Lampiran A](lampiran-a-protokol.md).

> **Perhatian:** Semua protokol telah diuji terhadap contoh data uji resmi proyek Traccar, tetapi **belum diverifikasi dengan alat fisik**. Sebelum memindahkan seluruh armada, uji dulu satu atau dua unit nyata dari setiap tipe alat Anda.

## Mengarahkan alat GPS fisik ke server

Alat GPS diatur agar mengirim data ke **alamat server** (IP publik atau nama domain) dan **port protokolnya**. Caranya berbeda per merek: lewat SMS, aplikasi konfigurasi dari vendor, atau kabel USB. Selalu ikuti manual alat Anda.

### Langkah-langkah: menghubungkan alat GPS

1. Pastikan protokol alat aktif dan port-nya terbuka (tanyakan ke administrator server).
2. Daftarkan perangkat di **Perangkat** dengan **Pengenal (IMEI)** yang benar (IMEI biasanya tertera di stiker alat atau di dusnya).
3. Pasang kartu SIM berpaket data di alat dan pastikan APN operator sudah benar.
4. Atur alamat server dan port di alat (lihat contoh di bawah).
5. Tunggu beberapa menit, lalu periksa halaman **Perangkat**: status berubah menjadi **Online** dan kolom **Pembaruan terakhir** terisi. Buka **⋮** → **Tampilkan di peta** untuk melihat posisinya.

### Contoh: pengaturan lewat SMS untuk alat tipe GT06

> **Perhatian:** Perintah di bawah hanya **contoh umum** untuk alat keluarga GT06 (Concox dan sejenisnya). Format perintah, kebutuhan kata sandi, dan balasan alat **berbeda per vendor, model dan versi firmware**. Selalu cocokkan dengan manual alat Anda sebelum mengirim.

Misalkan server Anda beralamat `203.0.113.10` (atau domain `track.contoh.co.id`), protokol GT06 di port 5023, dan kartu SIM memakai APN `internet`. Kirim SMS berikut ke nomor SIM di dalam alat, satu per satu, dan tunggu balasan alat setiap kali:

```text
APN,internet#
SERVER,0,203.0.113.10,5023,0#
```

atau, bila memakai nama domain:

```text
SERVER,1,track.contoh.co.id,5023,0#
```

Pada banyak alat jenis ini, perintah seperti `PARAM#` atau `STATUS#` meminta alat membalas dengan pengaturannya saat ini, sehingga Anda dapat memeriksa apakah alamat server sudah tersimpan. Sebagian alat mewajibkan kata sandi di depan perintah atau memerlukan restart agar pengaturan berlaku.

> **Tips:** Bila posisi tampil bergeser beberapa jam dari waktu sebenarnya, kemungkinan alat mengirim waktu lokal, bukan UTC. Administrator dapat mengatur zona waktu protokol GT06 di konfigurasi server (`protocols.gt06.options.timezone`). Lihat [Lampiran D](lampiran-d-konfigurasi.md).

### Alat Teltonika dan merek lain

Alat Teltonika biasanya diatur dengan aplikasi konfigurasi dari vendornya (alamat server, port 5027, protokol TCP atau UDP). Untuk merek lain, cari protokolnya di [Lampiran A](lampiran-a-protokol.md), lalu atur alat ke port yang tertera di sana.

### Bila perangkat tidak kunjung Online

| Gejala | Kemungkinan penyebab |
|---|---|
| Pengenal alat muncul di **Admin → Perangkat tak dikenal** | Pengenal di TrackCore tidak sama persis dengan yang dikirim alat. Perbaiki **Pengenal (IMEI)** atau daftarkan dari halaman tersebut. |
| Tidak ada apa pun di **Admin → Koneksi** maupun **Admin → Perangkat tak dikenal** | Data tidak sampai ke server: alamat/port di alat salah, port belum dibuka di firewall, protokol belum aktif, atau kartu SIM tidak punya kuota/APN salah. |
| Perangkat berlabel **Nonaktif** atau **Kedaluwarsa** | Server menolak data. Aktifkan kembali perangkat. |
| Alat terhubung ke port protokol yang salah | Data tidak dapat dibaca. Periksa protokol alat di [Lampiran A](lampiran-a-protokol.md). |

Administrator server juga dapat melihat paket mentah di **Admin → Inspeksi paket**. Panduan lengkap ada di [Bab 19](19-administrasi-server.md) dan [Bab 24](24-pemecahan-masalah.md).

## Ponsel sebagai pelacak: Traccar Client dan OsmAnd

Ponsel Android atau iPhone dapat dipakai sebagai pelacak, misalnya untuk kurir motor atau petugas lapangan. TrackCore menerima data dari aplikasi **Traccar Client** dan dari aplikasi navigasi **OsmAnd** (fitur pelacakan daring) melalui protokol `osmand`, yaitu permintaan HTTP ke port **5055**.

### Langkah-langkah: memakai Traccar Client

1. Pasang aplikasi Traccar Client dari Play Store atau App Store.
2. Buka pengaturan aplikasi. Catat **Device identifier** (pengenal perangkat) yang tertera, atau ganti dengan pengenal pilihan Anda, misalnya `kurir-ciputat-01`.
3. Isi **Server URL** dengan alamat server dan port 5055, misalnya `http://track.contoh.co.id:5055`.
4. Di TrackCore, tambahkan perangkat dengan **Pengenal (IMEI)** sama persis dengan Device identifier tadi, dan pilih kategori misalnya **Sepeda motor** atau **Orang**.
5. Aktifkan layanan pelacakan di aplikasi. Izinkan akses lokasi "selalu" agar pelacakan tetap berjalan saat layar mati.

Nama menu di aplikasi dapat sedikit berbeda antarversi; yang penting adalah pengenal dan alamat server.

### Memakai OsmAnd

Di OsmAnd, aktifkan fitur pelacakan daring (*online tracking*) dan isi alamat web dengan format berikut, mengganti `PENGENAL` dengan pengenal perangkat yang Anda daftarkan:

```text
http://track.contoh.co.id:5055/?id=PENGENAL&lat={0}&lon={1}&timestamp={2}&hdop={3}&altitude={4}&speed={5}
```

> **Catatan:** Secara bawaan, kecepatan pada format ini dibaca dalam **knot**. Bila kecepatan di TrackCore tampak tidak wajar, administrator dapat mengubah satuannya lewat opsi `protocols.osmand.options.speed` (`kn`, `kmh`, `mps` atau `mph`).

> **Catatan:** Ponsel tidak menerima perintah secara langsung. Perintah **Kustom** yang dikirim ke ponsel disimpan dan diserahkan sebagai jawaban atas laporan posisi berikutnya dari aplikasi ([Bab 11](11-perintah.md)).

> **Perhatian:** Port 5055 adalah port HTTP terpisah, bukan alamat web TrackCore. Bila Anda ingin sambungan terenkripsi (HTTPS) untuk ponsel, administrator perlu mengaktifkan TLS khusus untuk protokol ini (`protocols.osmand.tls`).

## Perangkat tak dikenal

Bila sebuah alat terhubung dengan pengenal yang belum terdaftar di TrackCore, data dari alat itu **tidak disimpan** dan sambungannya ditutup. Upaya tersebut dicatat di halaman **Admin → Perangkat tak dikenal**, lengkap dengan **Identitas** (pengenal), **Protokol**, **Alamat remote**, jumlah **Percobaan**, **Pertama terlihat** dan **Terakhir terlihat**.

> **Hak akses:** halaman **Perangkat tak dikenal** hanya untuk **Administrator server**.

![Halaman Perangkat tak dikenal](img/19-perangkat-tak-dikenal.png)

*Gambar 3.12 — **Admin → Perangkat tak dikenal** dalam keadaan kosong (**Tidak ada perangkat tak dikenal**), dengan teks pengantar tentang karantina di atasnya. Bila ada upaya koneksi, setiap pengenal tampil sebagai baris dengan tombol **Daftarkan**.*

Dari halaman itu administrator server dapat:

- **Daftarkan** — memilih **Tenant** tujuan dan mengisi **Nama perangkat** (bila dikosongkan, pengenal dipakai sebagai nama). Perangkat langsung dibuat di tenant itu, terlihat oleh administrator tenant tersebut, dan dihapus dari daftar. Setelahnya, lengkapi data perangkat (grup, kategori, dsb.) di halaman **Perangkat** dan tautkan ke pengguna yang perlu melihatnya ([Bab 18](18-pengguna-izin-tenant.md)). Alat diterima pada koneksi berikutnya.
- **Hapus** dari daftar — catatan dibuang; bila alat terhubung lagi, ia akan muncul kembali.

Supaya server tidak terbebani alat liar, pengenal yang terus mencoba (bawaan: setelah 20 kali), atau alamat asal yang mencoba banyak pengenal, **dikarantina** selama 15 menit dan ditandai **Dikarantina** di daftar. Mendaftarkan atau menghapus perangkat dari daftar langsung mencabut karantinanya. Catatan yang tidak terlihat lagi selama 30 hari dihapus otomatis.

**Pendaftaran otomatis.** Administrator sistem dapat mengaktifkan `tracking.registerUnknown` beserta `tracking.defaultTenant` di konfigurasi server. Dengan pengaturan ini, setiap pengenal baru langsung dibuat sebagai perangkat di tenant bawaan tersebut dengan nama sama dengan pengenalnya. Pengaturan ini **mati secara bawaan**; aktifkan hanya bila Anda memang ingin setiap alat yang menemukan server Anda langsung terdaftar.

Penjelasan lengkap halaman ini ada di [Bab 19](19-administrasi-server.md).

## Ringkasan

- Daftarkan perangkat di **Perangkat** → **Tambah perangkat** dengan **Nama** dan **Pengenal (IMEI)** yang sama persis dengan yang dikirim alat; pengenal harus unik di seluruh server.
- Pilih **Kategori** untuk ikon kendaraan; gunakan **Grup** bertingkat untuk mengelompokkan dan menurunkan atribut, geofence serta notifikasi.
- **Atribut efektif** menampilkan gabungan atribut server, grup dan perangkat; **Odometer & jam mesin** menyamakan akumulator dengan kendaraan.
- Untuk banyak alat sekaligus, gunakan **Impor CSV**: selalu **Validasi (uji coba)** dulu, baru **Impor**.
- Alat fisik diarahkan ke alamat server dan port protokolnya; ponsel memakai Traccar Client/OsmAnd ke port 5055.
- Alat dengan pengenal belum terdaftar muncul di **Admin → Perangkat tak dikenal**.

## Lihat juga

- [Bab 04 — Tampilan armada](04-tampilan-armada.md)
- [Bab 05 — Gaya peta & ikon kendaraan](05-gaya-peta-ikon.md)
- [Bab 11 — Perintah ke perangkat](11-perintah.md)
- [Bab 19 — Administrasi server](19-administrasi-server.md)
- [Bab 22 — Simulator & uji coba tanpa alat](22-simulator.md)
- [Lampiran A — Daftar protokol & port lengkap](lampiran-a-protokol.md)
