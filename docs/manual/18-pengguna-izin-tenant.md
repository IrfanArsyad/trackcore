# Bab 18 — Pengguna, izin & tenant

Di bab ini Anda akan belajar mengelola akun anggota tim: membuat dan mengubah pengguna, memilih peran dan batasan yang tepat, memahami apa yang boleh dilakukan Manajer, serta menautkan pengguna, perangkat, dan grup ke objek lain (perangkat, geofence, notifikasi, pengemudi, dan seterusnya) lewat halaman **Izin**, dialog **Koneksi**, dan dialog **Tetapkan ke perangkat & grup**. Di bagian akhir, Administrator server belajar mengelola **Tenant** (organisasi).

Ringkasan peran dan batasan sudah dijelaskan di [Bab 00](00-pendahuluan.md#peran-pengguna-dan-hak-akses). Bab ini membahas cara mengaturnya dan aturan rinci yang dijaga server.

## Konsep dasar: siapa melihat apa

TrackCore memakai model izin yang sama dengan Traccar: **pengguna hanya melihat objek yang ditautkan kepadanya**. "Tautan" (*link*) adalah hubungan antara **pemilik** (pengguna, perangkat, atau grup) dan **objek** (perangkat, grup, geofence, notifikasi, dan lainnya).

| Siapa | Melihat |
|---|---|
| **Administrator** (tenant) | Semua objek di tenant-nya, tanpa perlu tautan. |
| **Manajer** | Objek yang ditautkan kepadanya **ditambah** objek yang ditautkan ke pengguna yang ia kelola (bertingkat). |
| **Operator**, **Pemirsa** | Hanya objek yang ditautkan kepadanya. |

Aturan tambahan:

- Menautkan sebuah **grup** ke pengguna berarti pengguna melihat grup tersebut, semua subgrupnya, dan semua perangkat di dalamnya. Perangkat baru yang dimasukkan ke grup itu otomatis terlihat.
- Menautkan geofence, notifikasi, pengemudi, atribut terhitung, perintah tersimpan, atau perawatan ke **perangkat** atau **grup** berarti objek itu **berlaku** untuk perangkat tersebut (misalnya geofence dipantau, notifikasi dikirim).
- Melepas tautan langsung mencabut akses; tidak ada penundaan.
- Objek yang tidak boleh Anda lihat diperlakukan seolah tidak ada (server menjawab "tidak ditemukan"), sehingga keberadaannya tidak bocor.

> **Catatan:** Contoh: Manajer cabang Pamulang ditautkan ke grup "Tangerang Selatan > Field Service". Ia melihat semua kendaraan di grup itu dan subgrupnya, tetapi tidak melihat kendaraan grup "Logistics" kecuali ditautkan juga.

## Halaman Pengguna

Buka **Pengaturan → Pengguna**. Halaman ini menampilkan pengguna yang boleh Anda kelola.

> **Hak akses:** **Manajer**, **Administrator**, dan **Administrator server**. Untuk menambah, mengubah, atau menghapus, akun tidak boleh **Baca saja**. Administrator melihat semua pengguna di tenant-nya; Manajer hanya melihat pengguna yang ia buat atau yang ditautkan kepadanya sebagai bawahan (termasuk bawahan dari bawahannya).

Halaman berisi tombol **Pengguna baru** (kanan atas), kotak **Cari**, dan tabel pengguna.

![Halaman Pengguna](img/18-pengguna.png)

*Gambar 18.1 — Daftar pengguna dengan kolom Peran, Pembatasan, dan Status; menu tindakan di ujung kanan setiap baris.*

Kolom tabel:

| Kolom | Keterangan |
|---|---|
| **Nama** | Nama pengguna. |
| **Email** | Email untuk masuk (disembunyikan di layar ponsel). |
| **Peran** | **Administrator**, **Manajer**, **Operator**, atau **Pemirsa**. |
| **Pembatasan** | Label **Baca saja**, **Perangkat baca saja**, dan/atau **Batasi perintah** bila aktif, serta lencana **2FA** bila pengguna memakai autentikasi dua faktor; tanda "–" bila tidak ada. |
| **Status** | **Aktif**, **Nonaktif**, atau **Kedaluwarsa** (tanggal **Akun kedaluwarsa** sudah lewat; arahkan kursor ke label untuk melihat tanggalnya). |

Gunakan kotak **Cari** untuk menyaring berdasarkan nama, email, atau peran. Klik baris untuk membuka formulir ubah. Menu tindakan di ujung baris berisi **Ubah**, **Koneksi**, **Hapus**, dan (untuk pengguna lain yang memakai 2FA) **Atur ulang autentikasi dua faktor**.

### Langkah-langkah: membuat pengguna baru

1. Buka **Pengaturan → Pengguna**, lalu klik **Pengguna baru** (atau tombol **Tambah** di header → **Pengguna**).
2. Isi formulir (penjelasan setiap isian ada di tabel berikut). Minimal: **Nama**, **Email**, **Kata sandi**, dan **Peran**.
3. Klik **Simpan**. Muncul pemberitahuan **Dibuat**.
4. Tautkan perangkat atau grup yang boleh dilihat pengguna tersebut lewat menu tindakan → **Koneksi** (lihat [Dialog Koneksi](#dialog-koneksi)). Tanpa langkah ini, pengguna non-administrator akan melihat peta kosong.
5. Sampaikan email dan kata sandi awal kepada pengguna, dan minta ia menggantinya di **Pengaturan → Akun** ([Bab 02](02-akun-preferensi.md#kata-sandi)).

![Formulir pengguna](img/18-form-pengguna.png)

*Gambar 18.2 — Formulir **Pengguna baru** seperti yang dilihat Administrator server, dengan **Peran** Operator. **Administrator server** hanya tampil untuk Administrator server; **Batas perangkat** hanya untuk Administrator; **Batas pengguna** baru muncul bila **Peran** diubah ke Manajer. Petunjuk di bawah **Kata sandi** mengikuti batas server (bawaan 10 karakter).*

Isian formulir **Pengguna baru** (urutannya sama seperti di layar):

| Isian | Keterangan |
|---|---|
| **Nama** | Wajib. |
| **Email** | Wajib, dipakai untuk masuk. Satu email hanya boleh dipakai satu akun di seluruh server (semua tenant). |
| **Telepon** | Opsional. |
| **Kata sandi** | Wajib saat membuat. Panjang minimal mengikuti server (bawaan 10 karakter, `security.passwordMinLength`). Saat mengubah pengguna, kosongkan untuk mempertahankan kata sandi saat ini. |
| **Peran** | **Administrator**, **Manajer**, **Operator**, atau **Pemirsa**. Anda hanya dapat memilih peran yang setara atau di bawah peran Anda sendiri. Bawaan: **Operator**. |
| **Akun kedaluwarsa** | Opsional. Setelah tanggal dan jam ini pengguna tidak dapat masuk. Cocok untuk pegawai kontrak atau akun pelanggan sementara. |
| **Baca saja** | Tidak dapat mengubah data apa pun, apa pun perannya. |
| **Perangkat baca saja** | Tidak dapat mengubah definisi perangkat atau grup, tetapi masih dapat mengubah data lain (geofence, notifikasi, dan sebagainya). |
| **Batasi perintah** | Tidak dapat mengirim perintah ke perangkat ([Bab 11](11-perintah.md)). |
| **Nonaktif** | Pengguna tidak dapat masuk. Data dan tautannya tetap tersimpan, sehingga akun bisa diaktifkan kembali kapan saja. |
| **Administrator server** | Hanya tampil untuk Administrator server. Memberi akses penuh ke administrasi tingkat server untuk semua tenant (menu **Admin**, [Bab 19](19-administrasi-server.md)). |
| **Batas perangkat** | Hanya tampil untuk Administrator. Jumlah perangkat yang boleh dibuat pengguna: **-1** berarti tanpa batas, **0** berarti tidak boleh membuat perangkat. Untuk pengguna baru terisi otomatis dengan **Batas perangkat bawaan** dari **Admin → Pengaturan server**. |
| **Batas pengguna** | Hanya tampil untuk Administrator dan hanya bila **Peran** = Manajer. Untuk pengguna baru terisi otomatis dengan **Batas pengguna bawaan** dari **Admin → Pengaturan server** (bawaan server **-1**). Jumlah pengguna yang boleh dibuat oleh Manajer ini: **-1** tanpa batas, **0** tidak boleh membuat pengguna. |
| **Atribut** | Pasangan kunci–nilai tambahan (jarang diperlukan; pengguna hasil impor Traccar membawa atribut berawalan `traccar.`). |

> **Catatan:** Manajer baru mendapat **Batas pengguna bawaan** server (tanpa pengaturan: **-1**, tanpa batas) kecuali Anda mengisi angka lain; isi **0** bila Manajer tersebut tidak boleh membuat pengguna. Saat mengedit akun Anda sendiri, isian **Kata sandi** tidak ditampilkan; ubah kata sandi Anda di **Pengaturan → Akun**.

> **Catatan:** **Admin → Pengaturan server** memiliki kelompok **Batas** (**Batas perangkat bawaan**, **Batas pengguna bawaan**) untuk kuota akun baru. Formulir **Pengguna baru** terisi dengan nilai tersebut; angka yang tidak Anda ubah tidak dikirim, sehingga server menerapkan bawaannya sesuai peran (akun **Administrator** selalu tanpa batas, Manajer mendapat **Batas pengguna bawaan**, peran lain tidak boleh membuat pengguna). Angka yang Anda ubah (termasuk **-1** dan **0**) dipakai apa adanya. Nilai bawaan yang sama berlaku untuk akun dari pendaftaran mandiri dan SSO.

### Langkah-langkah: mengatur ulang 2FA pengguna

1. Pada baris pengguna yang memakai 2FA (lencana **2FA**), buka menu tindakan baris → **Atur ulang autentikasi dua faktor**.
2. Konfirmasi dialog **Atur ulang autentikasi dua faktor?**. Semua sesi pengguna tersebut berakhir.
3. Pengguna masuk lagi hanya dengan kata sandi, atau langsung diminta menyiapkan 2FA baru bila server mewajibkannya.

> **Hak akses:** Administrator untuk semua pengguna tenantnya, Manajer untuk bawahannya; tidak untuk akun sendiri; Administrator server hanya oleh Administrator server. Tercatat di log audit (`user.totp_reset`).

> **Tips:** Untuk pelanggan yang hanya perlu memantau kendaraannya sendiri, buat akun **Pemirsa**, tautkan hanya perangkat atau grup milik pelanggan tersebut, dan isi **Akun kedaluwarsa** sesuai masa kontrak.

### Langkah-langkah: mengubah pengguna

1. Klik baris pengguna (atau menu tindakan → **Ubah**).
2. Ubah isian yang diperlukan. Untuk menetapkan kata sandi baru (misalnya pengguna lupa kata sandi dan email server belum diatur), isi **Kata sandi**.
3. Klik **Simpan**. Muncul pemberitahuan **Tersimpan**.

Perubahan tertentu langsung mengeluarkan **semua sesi** pengguna tersebut, sehingga ia harus masuk ulang:

- mengubah **Peran** atau **Administrator server**;
- menetapkan **Kata sandi** baru;
- mengaktifkan **Nonaktif**;
- menghapus akun.

Perubahan batasan lain (**Baca saja**, **Perangkat baca saja**, **Batasi perintah**, tautan) berlaku tanpa perlu masuk ulang; peta langsung pengguna diperbarui otomatis.

> **Catatan:** Saat Anda membuka akun Anda sendiri di halaman ini, isian **Peran** dan semua sakelar pembatasan tidak dapat diubah, dan isian **Kata sandi** tidak ditampilkan. Ganti kata sandi Anda sendiri di **Pengaturan → Akun** ([Bab 02](02-akun-preferensi.md#kata-sandi)).

### Langkah-langkah: menghapus pengguna

1. Di baris pengguna, buka menu tindakan → **Hapus**.
2. Pada dialog **Hapus item?**, klik **Hapus**.

Menghapus pengguna juga menghapus sesi, token API, dan semua tautannya. Kendaraan dan data lain tidak ikut terhapus. Bila ragu, aktifkan **Nonaktif** saja.

### Aturan yang dijaga server

Server memeriksa ulang setiap perubahan. Bila dilanggar, perubahan ditolak dan pesan kesalahan tampil dalam bahasa antarmuka (pesan server yang belum diterjemahkan tampil sebagai baris keterangan tambahan).

| Aturan | Pesan yang tampil |
|---|---|
| Tidak ada yang dapat memberi peran di atas perannya sendiri, atau mengubah/menghapus pengguna dengan peran lebih tinggi. | **Anda tidak dapat memberikan peran di atas peran Anda sendiri.** / **Anda tidak dapat mengubah pengguna dengan peran yang lebih tinggi.** / **Anda tidak dapat menghapus pengguna dengan peran yang lebih tinggi.** |
| Hanya Administrator server yang dapat memberi, mencabut, atau menghapus **Administrator server**. | **Hanya administrator server yang dapat mengubah status administrator server.** / **Hanya administrator server yang dapat menghapus administrator server.** |
| Hanya Administrator yang dapat mengubah **Batas perangkat** dan **Batas pengguna**. | **Hanya administrator yang dapat mengubah batas perangkat dan pengguna.** |
| Tanggal kedaluwarsa bawahan Manajer tidak boleh melewati tanggal kedaluwarsa Manajer. | **Tanggal kedaluwarsa tidak boleh melewati tanggal kedaluwarsa akun Anda.** |
| Anda tidak dapat mengubah peran, pembatasan, atau tanggal kedaluwarsa akun sendiri (kecuali Administrator), menonaktifkan diri sendiri, atau menghapus diri sendiri. | **Anda tidak dapat mengubah peran, pembatasan, atau masa berlaku akun Anda sendiri.** / **Anda tidak dapat menonaktifkan akun Anda sendiri.** / **Anda tidak dapat menghapus akun Anda sendiri.** |
| Administrator aktif **terakhir** di sebuah tenant tidak dapat diturunkan, dinonaktifkan, dibuat kedaluwarsa, atau dihapus. | **Administrator terakhir sebuah organisasi tidak dapat diturunkan, dinonaktifkan, atau dibuat kedaluwarsa.** / **… tidak dapat dihapus.** |
| Administrator server **terakhir** tidak dapat dicabut atau dihapus. | **Administrator server terakhir tidak dapat dihapus.** |
| Email harus unik di seluruh server (huruf besar/kecil dianggap sama). | **Pengguna dengan alamat email ini sudah ada.** |
| Manajer sudah mencapai **Batas pengguna**. | **Kuota akun Anda telah tercapai.** |

## Yang dapat dilakukan Manajer

Peran **Manajer** cocok untuk supervisor cabang atau mitra yang mengelola timnya sendiri. Aturannya (mengikuti Traccar):

- **Membuat pengguna** dengan peran **Manajer**, **Operator**, atau **Pemirsa** (tidak dapat membuat Administrator).
- Pengguna yang dibuat Manajer **otomatis menjadi bawahannya**. Manajer hanya dapat melihat, mengubah, menghapus, dan menautkan pengguna bawahannya (termasuk bawahan dari bawahannya).
- Jumlah bawahan langsung dibatasi **Batas pengguna** milik Manajer (diatur Administrator). Bila tercapai, muncul **Kuota akun Anda telah tercapai.**
- Pengguna baru mewarisi **Batas perangkat** milik Manajer dan tidak dapat membuat pengguna lagi kecuali Administrator menaikkan **Batas pengguna**-nya.
- Bila akun Manajer memiliki **Akun kedaluwarsa**, pengguna bawahannya otomatis mendapat tanggal yang sama dan tidak boleh diberi tanggal lebih lama.
- Manajer **melihat semua objek** yang ditautkan ke bawahannya, dan dapat membagikan objek yang ia lihat kepada bawahannya. Manajer tidak dapat menambah izin untuk dirinya sendiri.
- Manajer tidak dapat mengubah **Batas perangkat** / **Batas pengguna**.

> **Tips:** Administrator dapat menjadikan pengguna yang sudah ada sebagai bawahan seorang Manajer: buka **Koneksi** milik Manajer tersebut, tab **Pengguna**, lalu centang penggunanya.

## Halaman Izin

Halaman **Pengaturan → Izin** adalah tempat terpusat untuk mengatur tautan dari sudut pandang **pemilik**. Halaman ini paling praktis untuk pekerjaan massal, misalnya menautkan 40 kendaraan sekaligus ke satu pengguna.

> **Hak akses:** **Manajer**, **Administrator**, **Administrator server**. Akun **Baca saja** hanya dapat melihat (halaman menampilkan **Akses baca saja**).

![Halaman Izin](img/18-izin.png)

*Gambar 18.3 — Halaman **Izin** sebelum pemilik dipilih: Jenis pemilik, Pemilik, dan Item yang ditautkan.*

Di bagian atas ada keterangan: *Tautkan objek ke pemilik. Pengguna melihat perangkat dan grup yang ditautkan; perangkat dan grup memakai geofence, notifikasi, pengemudi, dan lainnya yang ditautkan.* Lalu tiga pilihan:

| Pilihan | Keterangan |
|---|---|
| **Jenis pemilik** | **Pengguna**, **Perangkat**, atau **Grup**. |
| **Pemilik** | Pengguna, perangkat, atau grup yang tautannya ingin diatur. |
| **Item yang ditautkan** | Jenis objek yang ditampilkan di daftar bawah. Pilihannya bergantung pada jenis pemilik (lihat tabel berikut). |

| Jenis pemilik | Item yang dapat ditautkan |
|---|---|
| **Pengguna** | **Perangkat**, **Grup**, **Geofence**, **Notifikasi**, **Kalender**, **Atribut terhitung**, **Pengemudi**, **Perintah tersimpan**, **Perawatan**, **Pengguna** (bawahan), **Pesanan**, **Titik lokasi**, **Penerusan** |
| **Perangkat** | **Geofence**, **Notifikasi**, **Atribut terhitung**, **Pengemudi**, **Perintah tersimpan**, **Perawatan** |
| **Grup** | **Geofence**, **Notifikasi**, **Atribut terhitung**, **Pengemudi**, **Perintah tersimpan**, **Perawatan** |

Arti tautan berbeda menurut pemiliknya:

- **Pengguna → objek**: pengguna boleh **melihat dan memakai** objek tersebut (misalnya Operator boleh memakai geofence "BSD Office" saat membuat laporan).
- **Perangkat/Grup → objek**: objek **berlaku** untuk perangkat atau semua perangkat di grup (misalnya geofence dipantau, notifikasi dikirim, perintah tersimpan tersedia).

### Langkah-langkah: menautkan kendaraan ke pengguna

1. Buka **Pengaturan → Izin**.
2. Pilih **Jenis pemilik**: **Pengguna**.
3. Pilih **Pemilik**, misalnya "Dispatcher Serpong". Sebelum pemilik dipilih, tertulis **Pilih pemilik untuk mengelola tautannya.**
4. Pilih **Item yang ditautkan**: **Perangkat** (atau **Grup** untuk menautkan seluruh grup sekaligus).
5. Daftar semua perangkat yang dapat Anda lihat muncul, dengan kotak centang. Di atasnya tertulis jumlah yang sudah ditautkan, misalnya **3 dari 6 ditautkan**.
6. Centang perangkat yang ingin ditautkan, atau hapus centang untuk melepas. Setiap centang **langsung tersimpan**.

Untuk pekerjaan massal:

- Ketik di kotak **Cari** untuk menyaring daftar (misalnya `Pamulang`).
- Klik **Tautkan semua yang tampil** untuk menautkan semua item yang sedang tampil sekaligus.
- Klik **Lepas semua yang tampil** untuk melepas semuanya; TrackCore meminta konfirmasi terlebih dahulu.

Muncul pemberitahuan **Izin diperbarui** setelah tindakan massal selesai. Perubahan massal bersifat semua-atau-tidak-sama-sekali: bila satu tautan gagal, tidak ada yang berubah. Satu kali tindakan massal paling banyak 1.000 tautan; bila lebih, saring dulu dengan **Cari**.

> **Tips:** Menautkan **grup** lebih mudah dirawat daripada menautkan perangkat satu per satu: kendaraan baru cukup dimasukkan ke grup, dan semua pengguna yang tertaut ke grup itu langsung melihatnya.

## Dialog Koneksi

Dialog **Koneksi** mengatur tautan langsung dari halaman objeknya, tanpa membuka halaman **Izin**. Dialog ini tersedia lewat menu tindakan baris (**Koneksi**) di:

| Halaman | Tab di dialog Koneksi |
|---|---|
| **Pengaturan → Pengguna** | **Perangkat**, **Grup**, **Geofence**, **Notifikasi**, **Kalender**, **Atribut terhitung**, **Pengemudi**, **Perintah tersimpan**, **Perawatan**, **Pengguna**, **Pesanan**, **Titik lokasi**, **Penerusan** |
| **Perangkat** ([Bab 03](03-perangkat-gps.md)) | **Geofence**, **Notifikasi**, **Pengemudi**, **Atribut terhitung**, **Perintah tersimpan**, **Perawatan**, **Kalender** |
| **Grup** ([Bab 03](03-perangkat-gps.md)) | **Geofence**, **Notifikasi**, **Pengemudi**, **Atribut terhitung**, **Perintah tersimpan**, **Perawatan** |

### Langkah-langkah: memakai dialog Koneksi

1. Di baris objek, buka menu tindakan → **Koneksi**.
2. Dialog **Koneksi untuk {nama}** terbuka dengan keterangan *Pilih item yang ditautkan ke objek ini. Perubahan langsung disimpan.*
3. Pilih tab jenis objek. Angka di setiap tab menunjukkan jumlah item yang sudah ditautkan.
4. Gunakan kotak **Cari** bila daftarnya panjang, lalu centang atau hapus centang item.
5. Setiap perubahan langsung tersimpan. Tutup dialog bila selesai.

> **Hak akses:** Koneksi pengguna: Manajer, Administrator, Administrator server (bukan akun **Baca saja**). Koneksi perangkat dan grup: pengguna yang boleh mengubah data. Akun yang tidak berhak dapat membuka dialog tetapi kotak centangnya tidak aktif.

## Tetapkan ke perangkat & grup

Dialog **Koneksi** bekerja dari sisi pemilik ("perangkat ini memakai geofence apa saja?"). Kebalikannya, dialog **Tetapkan ke perangkat & grup** bekerja dari sisi **objek** ("notifikasi ini berlaku untuk perangkat mana saja?"). Menu ini tersedia di baris objek pada halaman:

- **Pengaturan → Notifikasi** ([Bab 10](10-notifikasi.md));
- **Pengaturan → Atribut terhitung** ([Bab 16](16-atribut-kalender-telemetri.md));
- **Pengaturan → Perintah** (perintah tersimpan, [Bab 11](11-perintah.md));
- **Pengemudi** ([Bab 12](12-pengemudi.md));
- **Perawatan** ([Bab 13](13-perawatan.md)).

Untuk geofence, menu serupa bernama **Tetapkan ke perangkat** ([Bab 09](09-geofence-poi.md)).

### Langkah-langkah: menetapkan objek ke perangkat dan grup

1. Di baris objek (misalnya notifikasi "Masuk BSD Office"), buka menu tindakan → **Tetapkan ke perangkat & grup**.
2. Dialog **Tetapkan "{nama}"** terbuka dengan keterangan *Pilih perangkat dan grup tempat item ini berlaku. Grup mencakup subgrupnya.*
3. Di tab **Perangkat**, centang perangkat yang dituju. Di tab **Grup**, centang grup yang dituju. Angka di tab menunjukkan jumlah yang dicentang.
4. Klik **Simpan**. Muncul pemberitahuan **Penetapan disimpan**.

> **Perhatian:** Berbeda dengan dialog **Koneksi**, perubahan di dialog ini **baru tersimpan setelah Anda klik Simpan**. Klik **Batal** untuk membuang perubahan.

> **Hak akses:** Pengguna yang boleh mengubah data (bukan **Pemirsa** atau akun **Baca saja**). Akun lain hanya dapat melihat penetapan.

## Tenant

**Tenant** adalah organisasi yang terpisah total di satu server TrackCore, misalnya satu perusahaan pelanggan atau satu anak perusahaan. Setiap tenant memiliki pengguna, perangkat, dan datanya sendiri; data antar-tenant tidak saling terlihat.

Halaman **Admin → Tenant** dipakai untuk mengelola tenant.

> **Hak akses:** Hanya **Administrator server**.

![Halaman Tenant](img/19-tenant.png)

*Gambar 18.4 — Halaman **Tenant** di menu Admin, dengan tombol **Tambah tenant** di kanan atas.*

Keterangan di atas tabel: *Organisasi yang dihosting di server ini. Data setiap tenant terisolasi.* Kolom tabel: **Nama**, **Status** (**Aktif** atau **Ditangguhkan**), dan **Dibuat**.

### Langkah-langkah: membuat tenant baru

1. Buka **Admin → Tenant**, lalu klik **Tambah tenant**.
2. Isi **Nama**, misalnya `PT Logistik Ciputat`.
3. Biarkan **Status** pada **Aktif**.
4. Bila ingin langsung membuat administrator pertama tenant ini, isi ketiga kolom **Email administrator**, **Nama administrator**, dan **Kata sandi administrator** (minimal sesuai batas server). Ketiganya harus diisi bersamaan, atau dikosongkan semua.
5. Klik **Simpan**.

Administrator pertama tersebut masuk dengan email dan kata sandinya sendiri, lalu mengelola pengguna dan perangkat tenant-nya seperti dijelaskan di bab ini.

> **Catatan:** Halaman **Pengguna** hanya menampilkan pengguna di tenant Anda sendiri, termasuk bagi Administrator server. Untuk mengelola pengguna tenant lain, gunakan akun administrator tenant tersebut. TrackCore tidak menyediakan fitur "masuk sebagai pengguna lain" (*impersonation*). Bila tenant dibuat tanpa administrator pertama, belum ada yang dapat masuk ke tenant tersebut.

### Langkah-langkah: menangguhkan atau mengaktifkan kembali tenant

1. Klik baris tenant.
2. Ubah **Status** menjadi **Ditangguhkan** (atau kembali ke **Aktif**).
3. Klik **Simpan**.

Saat tenant **Ditangguhkan**: semua sesi penggunanya langsung berakhir, pengguna tidak dapat masuk, token API-nya ditolak, dan data dari perangkatnya tidak diterima. Data lama tetap tersimpan dan kembali dapat dipakai setelah status diubah ke **Aktif**. Anda tidak dapat menangguhkan tenant Anda sendiri.

### Menghapus tenant

Menu tindakan baris → **Hapus** menghapus tenant **beserta seluruh datanya**: pengguna, perangkat, posisi, perjalanan, peristiwa, geofence, laporan, media, tautan berbagi, dan pengaturan. Penggunanya langsung dikeluarkan. Anda tidak dapat menghapus tenant Anda sendiri.

**Langkah-langkah:**

1. Di baris tenant, buka menu tindakan → **Hapus**.
2. Dialog **Hapus organisasi "{nama}"?** menjelaskan data yang akan hilang.
3. Ketik nama tenant persis seperti yang diminta (**Ketik "{nama}" untuk mengonfirmasi**).
4. Klik **Hapus organisasi**.

> **Perhatian:** Penghapusan tenant tidak dapat dibatalkan. Buat cadangan terlebih dahulu ([Bab 19](19-administrasi-server.md), [Bab 21](21-operasional.md)) dan pertimbangkan untuk menangguhkan saja.

## Ringkasan

- Pengguna non-administrator hanya melihat objek yang ditautkan kepadanya; menautkan grup mencakup subgrup dan semua perangkatnya.
- Buat pengguna di **Pengaturan → Pengguna**, pilih peran (tidak boleh di atas peran Anda), atur batasan, lalu tautkan perangkat/grup lewat **Koneksi**.
- Manajer mengelola bawahannya sendiri, dibatasi **Batas pengguna** (bawaan dari **Batas pengguna bawaan** server, tanpa pengaturan -1 = tanpa batas; 0 = tidak boleh membuat pengguna).
- Administrator dan Manajer dapat mengatur ulang 2FA pengguna yang kehilangan autentikatornya.
- **Izin** untuk pengaturan massal dari sisi pemilik; **Koneksi** langsung tersimpan; **Tetapkan ke perangkat & grup** tersimpan setelah **Simpan**.
- **Tenant** dikelola Administrator server: buat dengan administrator pertama, tangguhkan untuk memblokir sementara, hapus hanya bila benar-benar perlu.

## Lihat juga

- [Bab 00 — Pendahuluan](00-pendahuluan.md) (ringkasan peran)
- [Bab 02 — Masuk, akun & preferensi](02-akun-preferensi.md)
- [Bab 03 — Perangkat & GPS](03-perangkat-gps.md)
- [Bab 19 — Administrasi server](19-administrasi-server.md)
