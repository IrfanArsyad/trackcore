# Bab 15 — Laporan

Di bab ini Anda akan belajar membuat laporan armada di menu **Laporan**: dua belas jenis laporan (dari rute dan perjalanan sampai statistik, pengemudi dan perawatan), arti setiap kolomnya, cara memakai filter, cara mengunduh CSV/XLSX, menjalankan laporan besar sebagai **Tugas latar belakang**, dan mengirim laporan otomatis lewat email dengan **Jadwal**.

> **Hak akses:** Semua peran, termasuk **Pemirsa** dan akun **Baca saja**, dapat menjalankan dan mengunduh laporan, tetapi hanya untuk perangkat yang ditautkan ke akunnya. Membuat, mengubah dan menghapus **Jadwal** memerlukan hak ubah data (**Administrator**, **Manajer**, **Operator**, bukan akun **Baca saja**).

## Halaman Laporan

![Halaman Laporan](img/15-laporan.png)

*Gambar 15.1 — Halaman **Laporan**, tab **Jalankan laporan**: formulir dengan isian **Laporan**, **Perangkat**, **Grup**, **Zona waktu**, **Rentang waktu**, serta pilihan **Pisahkan per hari** untuk laporan **Ringkasan**. Karena belum ada perangkat atau grup yang dipilih, tombol **Tampilkan** nonaktif dan di sampingnya tampil pesan **Pilih minimal satu perangkat atau grup.** sebagai penjelasan.*

Buka menu **Laporan** (kelompok **Operasional**) di sidebar. Halaman memiliki tiga tab:

| Tab | Isi |
|---|---|
| **Jalankan laporan** | Formulir laporan, tampilan hasil di layar, unduhan CSV/XLSX. |
| **Tugas latar belakang** | Laporan besar yang diproses server di belakang layar, siap diunduh. |
| **Jadwal** | Laporan yang dikirim otomatis lewat email harian, mingguan atau bulanan. |

## Menjalankan laporan

### Langkah-langkah: membuat laporan

1. Buka tab **Jalankan laporan**.
2. Pilih jenis pada **Laporan** (bawaan **Ringkasan**). Jenis-jenisnya dijelaskan di bagian berikut.
3. Tentukan kendaraan:
   - **Perangkat** — klik untuk membuka daftar dan centang satu atau beberapa kendaraan. Tersedia **Pilih semua** dan **Bersihkan**; bila daftar panjang, ada kotak pencarian. Isian menampilkan misalnya "3 dipilih".
   - **Grup** — centang satu atau beberapa grup (semua perangkat di grup dan subgrupnya ikut, sebatas yang boleh Anda lihat). Bawaan *Belum ada grup dipilih*.

   Minimal satu perangkat atau satu grup harus dipilih. Bila keduanya diisi, laporan mencakup gabungan keduanya.
4. Pilih **Zona waktu** laporan (bawaan zona waktu akun Anda, misalnya `Asia/Jakarta` untuk WIB). Zona waktu menentukan arti "hari ini", batas pemisahan per hari, dan jam pada berkas unduhan.
5. Pilih **Rentang waktu** (bawaan **Hari ini**; pilihan cepat sama seperti di [Bab 06](06-riwayat-putar-ulang.md)) atau isi **Dari** dan **Sampai**.
6. Isi filter khusus jenis laporan bila ada (lihat tabel filter di bawah).
7. Klik **Tampilkan**. Hasil tampil sebagai tabel di bawah formulir, dengan jumlah baris (misalnya "25 item"). Klik judul kolom untuk mengurutkan.

Bila isian belum lengkap, tombol **Tampilkan** nonaktif dan di sampingnya tampil penyebabnya:

| Pesan | Penyebab |
|---|---|
| **Waktu akhir harus setelah waktu mulai.** | Rentang waktu tidak valid. |
| **Pilih minimal satu perangkat atau grup.** | Perangkat dan grup kosong. |
| **Pilih minimal satu nilai untuk grafik.** | Laporan **Grafik** tanpa nilai yang dipilih. |
| **Pilih geofence yang akan dilaporkan.** | Laporan **Kunjungan geofence** tanpa geofence. |

Bila tidak ada data, tampil **Tidak ada data untuk laporan ini** — *Coba rentang waktu yang lebih panjang atau perangkat lain.*

### Filter tambahan per jenis laporan

| Filter | Muncul pada | Keterangan |
|---|---|---|
| **Pisahkan per hari** | **Ringkasan** | *Satu baris per perangkat dan hari lokal.* Pemisahan pada pukul 00.00 zona waktu laporan. |
| **Geofence** | **Kunjungan geofence** | Wajib. Pilih satu atau beberapa geofence (**Pilih geofence…**). |
| **Jenis peristiwa** | **Peristiwa** | Pilih satu atau beberapa jenis; kosong = **Semua peristiwa**. |
| **Nilai yang digrafikkan** | **Grafik** | Wajib. Pilih nilai dari daftar, atau ketik kunci atribut dipisah koma bila daftar tidak tersedia (*Kunci atribut dipisah koma, mis. speed, fuel.*). |

### Batas laporan

| Batas | Bawaan | Kunci konfigurasi |
|---|---|---|
| Rentang maksimum satu laporan | 93 hari | `reports.maxRange` |
| Baris maksimum untuk laporan langsung (**Tampilkan**, **CSV**, **XLSX**) | 20.000 | `reports.syncRowLimit` |
| Baris maksimum untuk tugas latar belakang dan jadwal | 1.000.000 | `reports.maxRows` |
| Lama penyimpanan berkas tugas latar belakang | 7 hari | `reports.fileRetention` |

Bila laporan langsung melebihi 20.000 baris, server menolaknya dan layar menampilkan pesan beserta batasnya, misalnya *Laporan berisi lebih dari 20.000 baris. Persempit periode atau pilihan, atau gunakan “Jalankan di latar belakang”.* Rentang yang terlalu panjang ditolak dengan *Rentang waktu terlalu panjang (maksimum 93 hari).*

## Jenis laporan dan kolomnya

Kolom di bawah adalah kolom tabel di layar. Di ponsel, sebagian kolom disembunyikan. Berkas CSV/XLSX memakai kolom dari server, yang bisa sedikit berbeda (lihat [Mengunduh CSV dan XLSX](#mengunduh-csv-dan-xlsx)).

### Gabungan

Ringkasan kejadian penting per kendaraan, seperti laporan *Combined* Traccar: **peta** dengan rute setiap kendaraan (satu warna per kendaraan, keterangan warna di pojok kiri bawah beserta jumlah peristiwa dan titik rute) dan penanda di posisi setiap peristiwa, ditambah tabel peristiwa. Peristiwa yang ditampilkan: semua peristiwa yang memiliki posisi, **kecuali** **Perangkat bergerak**. Cocok untuk laporan harian singkat "apa saja yang terjadi dan di mana".

Kolom: **Waktu**, **Perangkat**, **Jenis**, **Detail** (subjenis alarm, geofence, kecepatan, dsb.), **Koordinat**, **Alamat**. Klik baris peristiwa untuk menyorot dan memusatkan penandanya di peta; klik penanda di peta untuk menyorot barisnya. Bila tidak ada peristiwa, peta tetap menampilkan rutenya. Berkas unduhan memuat lintang, bujur, kecepatan dan alamat posisi peristiwa.

![Laporan Gabungan](img/15-laporan-combined.png)

*Gambar 15.2 — Laporan **Gabungan** untuk "Car Bintaro 03" selama 7 hari terakhir: peta rute dengan penanda peristiwa dan keterangan "70 peristiwa · 1013 titik", lalu tabel peristiwa (**Mesin mati**, **Perangkat berhenti**, dst.) dengan kolom **Koordinat** dan **Alamat**. Peristiwa **Perangkat bergerak** tidak ikut.*

### Rute

Semua posisi kendaraan pada periode, berurutan menurut waktu.

Kolom: **Waktu**, **Perangkat**, **Koordinat**, **Kecepatan**, **Arah** (derajat), **Ketinggian** (m), **Alamat**. Berkas unduhan juga memuat status valid dan jarak total.

![Laporan Rute](img/15-laporan-route.png)

*Gambar 15.3 — Laporan **Rute** untuk enam kendaraan ("6 dipilih") selama 7 hari terakhir; jumlah baris tampil di atas tabel (5888 item).*

### Posisi

Sama seperti **Rute** di layar, tetapi berkas unduhannya lebih lengkap: waktu alat, waktu server, protokol, akurasi dan seluruh atribut mentah (JSON). Gunakan untuk analisis teknis atau pemeriksaan data alat.

### Peristiwa

Daftar peristiwa ([Bab 08](08-aktivitas-event.md)) untuk banyak kendaraan sekaligus, dapat disaring dengan **Jenis peristiwa**.

Kolom: **Waktu**, **Perangkat**, **Jenis**, **Detail**.

![Laporan Peristiwa](img/15-laporan-events.png)

*Gambar 15.4 — Laporan **Peristiwa** dengan isian tambahan **Jenis peristiwa** (kosong = **Semua peristiwa**).*

### Perjalanan

Perjalanan hasil deteksi otomatis ([Bab 07](07-perjalanan-berhenti.md)).

Kolom: **Perangkat**, **Mulai**, **Selesai**, **Jarak**, **Durasi**, **Kecepatan rata-rata**, **Kecepatan maksimum**, **BBM terpakai**, **Dari** (alamat awal), **Ke** (alamat akhir), **Pengemudi**.

![Laporan Perjalanan](img/15-laporan-trips.png)

*Gambar 15.5 — Laporan **Perjalanan** untuk enam kendaraan. Kolom **Dari**, **Ke** dan **Pengemudi** berisi "–" bila alamat atau pengemudi tidak tersedia.*

### Pemberhentian

Pemberhentian hasil deteksi otomatis.

Kolom: **Perangkat**, **Mulai**, **Selesai**, **Durasi**, **Alamat**, **Jam mesin**, **BBM terpakai**. Berkas unduhan juga memuat apakah mesin hidup saat berhenti (diam).

![Laporan Pemberhentian](img/15-laporan-stops.png)

*Gambar 15.6 — Laporan **Pemberhentian**: lama setiap pemberhentian per kendaraan.*

### Ringkasan

Satu baris per kendaraan (atau per kendaraan per hari bila **Pisahkan per hari** dicentang) dengan angka total periode.

Kolom: **Perangkat**, **Mulai**, **Selesai**, **Jarak**, **Kecepatan rata-rata**, **Kecepatan maksimum**, **Jam mesin**, **BBM terpakai**, **Odometer awal**, **Odometer akhir** (dalam satuan jarak Anda; – bila perangkat tidak melaporkan odometer, sama seperti halaman **Perjalanan & berhenti**).

![Laporan Ringkasan](img/15-laporan-summary.png)

*Gambar 15.7 — Laporan **Ringkasan** untuk enam kendaraan selama 7 hari terakhir. Setelah formulir valid, tombol **CSV**, **XLSX** dan **Jalankan di latar belakang** (dengan pilihan format) muncul di samping **Tampilkan**.*

Cara perhitungannya (sama seperti Traccar):

- **Jarak** diambil dari selisih odometer alat bila tersedia di awal dan akhir periode; bila tidak, dari jarak total yang dihitung server.
- **Jam mesin** dari jam mesin yang dilaporkan alat; bila alat tidak melaporkannya, dari jumlah jam mesin perjalanan dan pemberhentian.
- **Kecepatan rata-rata** = jarak dibagi jam mesin yang dilaporkan alat. Bila alat tidak melaporkan jam mesin, kolom ini tampil kosong ("–"), bukan nol.

> **Tips:** Untuk total jarak per hari per kendaraan selama sebulan, pilih **Ringkasan**, **Rentang waktu** = **Bulan ini**, centang **Pisahkan per hari**, lalu unduh **XLSX**.

### Kunjungan geofence

Kunjungan kendaraan ke geofence yang dipilih, dibentuk dari pasangan peristiwa masuk dan keluar.

Kolom: **Perangkat**, **Geofence**, **Masuk**, **Keluar**, **Durasi**.

> **Catatan:** Filter **Geofence** wajib diisi (sama seperti Traccar: tanpa geofence, laporan kosong). Kunjungan yang belum selesai di akhir periode (belum keluar) dan peristiwa keluar tanpa pasangan masuk tidak ditampilkan. Untuk melihat kunjungan yang masih berlangsung, gunakan dialog **Kunjungan** di halaman **Geofence** ([Bab 09](09-geofence-poi.md)).

### Grafik

Grafik garis nilai tertentu terhadap waktu, misalnya kecepatan, level BBM, suhu box atau tegangan aki.

1. Pilih **Grafik** pada **Laporan**.
2. Pada **Nilai yang digrafikkan**, pilih satu atau beberapa nilai. Nilai yang dikenal tampil dengan nama Indonesia dan kuncinya, misalnya "Kecepatan (speed)". Daftar berisi `speed`, `altitude`, `course`, `accuracy` ditambah sensor numerik yang terdaftar di **Telemetri** ([Bab 16](16-atribut-kalender-telemetri.md)). Bila daftar sensor tidak tersedia, ketik kuncinya, misalnya `speed, fuel, power`.
3. Klik **Tampilkan**. Satu garis dibuat untuk setiap nilai (dan setiap kendaraan bila memilih lebih dari satu kendaraan). Di bawah grafik ada penggeser untuk memperbesar sebagian rentang waktu, serta baris ringkasan per nilai (jumlah nilai, minimum, maksimum).
4. Klik **Tampilkan tabel data** di bawah grafik untuk melihat angka mentahnya: kolom **Waktu**, **Perangkat**, **Nilai yang digrafikkan** (kunci) dan **Nilai**.

![Laporan Grafik](img/15-laporan-chart.png)

*Gambar 15.8 — Laporan **Grafik** nilai **Kecepatan (speed)** untuk "Car Bintaro 03": sumbu Y berlabel *Kecepatan (km/j)*, penggeser zoom, dan ringkasan "Kecepatan (km/j): 1013 nilai, minimum 0 km/j, maksimum 80 km/j" di bawahnya.*

> **Catatan:** Nilai grafik ditampilkan dalam satuan akun Anda: kecepatan (`speed`, `obdSpeed`) dalam satuan kecepatan akun (bawaan km/j), jarak tempuh (`odometer`, `totalDistance`, …) dalam satuan jarak, volume BBM dalam satuan volume, dan `hours` dalam jam. Ketinggian dan akurasi tetap dalam meter; sensor lain memakai satuan dari registri **Telemetri** (misalnya V, %, °C). Setiap satuan mendapat sumbu Y sendiri yang berlabel, misalnya *Kecepatan (km/j)* (paling banyak dua sumbu; bila lebih dari dua satuan, satuan ditulis di nama garis). Tabel data di bawah grafik memakai satuan yang sama.

### Statistik

Satu baris per kendaraan berisi indikator aktivitas.

Kolom: **Perangkat**, **Posisi** (jumlah posisi), **Jarak**, **Kecepatan maksimum**, **Kecepatan rata-rata**, **Perjalanan** (jumlah), **Waktu berkendara**, **Pemberhentian** (jumlah), **Waktu berhenti**, **Peristiwa** (jumlah), **Posisi pertama**, **Posisi terakhir** (waktu).

> **Tips:** Laporan **Statistik** berguna untuk menemukan alat yang jarang mengirim data: kendaraan dengan jumlah **Posisi** sangat kecil atau **Posisi terakhir** yang sudah lama perlu diperiksa.

### Pengemudi

Perjalanan dikelompokkan per pengemudi yang teridentifikasi (RFID/iButton, [Bab 12](12-pengemudi.md)).

Kolom: **Pengemudi**, **ID pengemudi**, **Perangkat** (kendaraan yang dikemudikan), **Perjalanan**, **Jarak**, **Durasi**, **Kecepatan rata-rata**, **Kecepatan maksimum**, **BBM terpakai**.

Perjalanan tanpa pengemudi teridentifikasi tidak dihitung dalam laporan ini.

### Perawatan

Status jadwal perawatan ([Bab 13](13-perawatan.md)) per kendaraan pada akhir periode.

Kolom: **Perangkat**, **Perawatan** (nama item), **Jenis**, **Saat ini** (nilai saat ini, misalnya odometer), **Jatuh tempo berikutnya**, **Sisa**, **Status**, **Peristiwa** (jumlah peristiwa **Perlu perawatan** pada periode).

**Status** bernilai **Segera jatuh tempo** bila sisa ≤ 10 % dari interval perawatan, selain itu **Baik**.

## Mengunduh CSV dan XLSX

Setelah formulir valid, di samping tombol **Tampilkan** muncul tombol **CSV** dan **XLSX**. Klik salah satunya untuk mengunduh laporan dengan filter yang sedang terisi (tidak perlu menekan **Tampilkan** dulu). Nama berkas berbentuk `jenis-tanggalawal-tanggalakhir`, misalnya `summary-20261126-20261127.xlsx`.

Isi berkas:

- Judul kolom dalam bahasa akun Anda (Indonesia atau Inggris).
- Kecepatan, jarak dan volume dalam satuan akun Anda (bawaan km/j, km, liter); durasi dalam format jam:menit:detik.
- Waktu dalam **Zona waktu** yang dipilih di formulir.
- Angka tetap tersimpan sebagai angka (dapat langsung dijumlahkan di Excel); teks yang diawali `=`, `+`, `-` atau `@` diberi awalan tanda kutip agar tidak dijalankan sebagai rumus.

> **Perhatian:** Unduhan langsung tunduk pada batas 20.000 baris dan 93 hari. Bila batas terlampaui, tidak ada berkas yang diunduh; muncul pemberitahuan dengan alasan dan batasnya (misalnya *Laporan berisi lebih dari 20.000 baris …*). Untuk laporan besar, gunakan **Jalankan di latar belakang**.

## Tugas latar belakang

Laporan besar (misalnya posisi seluruh armada selama sebulan) sebaiknya diproses server di belakang layar. Anda dapat tetap bekerja atau menutup halaman; berkas menunggu di tab **Tugas latar belakang**.

### Langkah-langkah: menjalankan laporan di latar belakang

1. Isi formulir di tab **Jalankan laporan** seperti biasa.
2. Klik **Jalankan di latar belakang** lalu pilih formatnya: **Antrekan sebagai XLSX** atau **Antrekan sebagai CSV**. Muncul pemberitahuan *Tugas laporan masuk antrean. Lihat di Tugas latar belakang.* dan halaman pindah ke tab **Tugas latar belakang**.
3. Tunggu sampai **Status** berubah dari **Sedang diproses** menjadi **Siap**. Selama ada tugas yang diproses, daftar diperbarui otomatis setiap beberapa detik; Anda juga dapat menekan **Muat ulang**.
4. Klik **Unduh** pada baris tugas untuk mengunduh berkasnya.

Kolom tabel tugas: **Dibuat**, **Laporan**, **Format**, **Status** (**Sedang diproses**, **Siap**, atau **Gagal** beserta pesan kesalahan; persentase kemajuan tampil saat diproses), **Baris**, **Selesai**.

![Tugas latar belakang](img/15-tugas-latar.png)

*Gambar 15.9 — Tab **Tugas latar belakang** dengan dua tugas berstatus **Siap** (satu XLSX, satu CSV) dan tombol **Unduh** di setiap baris.*

Hal yang perlu diketahui:

- Pesan **Gagal** ditampilkan dalam bahasa akun Anda, termasuk batas baris (misalnya *Laporan melebihi batas 1.000.000 baris …*). Tugas yang sudah kedaluwarsa tidak diunduh sebagai berkas kesalahan; muncul pemberitahuan dan daftar dimuat ulang.
- Setiap pengguna dapat memiliki paling banyak **5** tugas yang sedang antre atau diproses sekaligus.
- Berkas disimpan selama **7 hari** (bawaan), lalu dihapus otomatis. Unduh sebelum kedaluwarsa.
- Anda melihat tugas milik Anda sendiri; **Administrator** tenant juga dapat melihat tugas pengguna lain di tenant-nya.
- Bila server dimulai ulang saat tugas diproses, tugas otomatis dilanjutkan. Tugas yang gagal tiga kali ditandai **Gagal**.
- Hak akses perangkat diperiksa ulang saat tugas dijalankan.

## Jadwal: laporan otomatis lewat email

**Jadwal** mengirim laporan sebagai lampiran email secara berkala, misalnya ringkasan harian ke manajer armada setiap pagi.

> **Catatan:** Pengiriman email memerlukan server email (SMTP) yang sudah dikonfigurasi administrator ([Bab 10](10-notifikasi.md), [Lampiran D](lampiran-d-konfigurasi.md)). Tanpa itu, jadwal tetap berjalan tetapi gagal mengirim, dan kolom **Jalan terakhir** menampilkan pesan kesalahannya.

### Langkah-langkah: membuat jadwal laporan

1. Buka tab **Jadwal** dan klik **Jadwal baru** di kanan atas.
2. Isi formulir:

   ![Formulir Jadwal baru](img/15-form-jadwal.png)

   *Gambar 15.10 — Formulir **Jadwal baru** untuk laporan **Ringkasan**: **Perangkat** dan **Grup** berupa daftar pilihan ganda, sakelar **Pisahkan per hari** khusus Ringkasan, dan **Penerima** yang sudah berisi email Anda.*


   | Isian | Keterangan |
   |---|---|
   | **Nama** | Wajib, misalnya "Ringkasan harian Logistics". |
   | **Laporan** | Jenis laporan (semua jenis, termasuk **Grafik**). |
   | **Frekuensi** | **Harian**, **Mingguan** atau **Bulanan**. |
   | **Format** | **XLSX** atau **CSV**. |
   | **Zona waktu** | Zona waktu untuk menentukan periode dan jam di berkas (bawaan zona waktu akun Anda). |
   | **Perangkat** | Satu atau beberapa perangkat (daftar centang dengan pencarian). *Kosongkan untuk hanya memakai grup.* |
   | **Grup** | Satu atau beberapa grup (termasuk subgrupnya). Perangkat atau grup wajib diisi minimal satu (seperti laporan terjadwal Traccar yang ditautkan ke perangkat dan grup). |
   | **Geofence** | Hanya untuk **Kunjungan geofence**; wajib. |
   | **Jenis peristiwa** | Hanya untuk **Peristiwa**; kosong = semua peristiwa. |
   | **Nilai yang digrafikkan** | Hanya untuk **Grafik**; wajib. Berkas berisi satu kolom per nilai. |
   | **Pisahkan per hari** | Hanya untuk **Ringkasan**. |
   | **Kalender** | Opsional. *Hanya kirim saat kalender ini aktif.* |
   | **Penerima** | Wajib. *Alamat email dipisahkan koma.* Bawaan berisi email Anda. Alamat yang salah ditandai dengan pesan **Alamat email tidak valid: …**. |
   | **Aktif** | Matikan untuk menghentikan sementara pengiriman tanpa menghapus jadwal. |

3. Klik **Simpan**. Jadwal tampil di daftar.

### Periode yang dikirim

Setiap jadwal selalu mengirim **periode terakhir yang sudah selesai**, dihitung dalam **Zona waktu** jadwal:

| Frekuensi | Periode laporan | Dikirim |
|---|---|---|
| **Harian** | Kemarin, pukul 00.00–24.00 | Tak lama setelah tengah malam |
| **Mingguan** | Minggu lalu, Senin 00.00 sampai Senin 00.00 | Tak lama setelah Senin pukul 00.00 |
| **Bulanan** | Bulan lalu, tanggal 1 sampai tanggal 1 | Tak lama setelah tanggal 1 pukul 00.00 |

Server memeriksa jadwal yang jatuh tempo setiap 15 menit, sehingga email tiba paling lambat sekitar 15 menit setelah pergantian periode. Bila server sempat mati melewati beberapa periode, hanya periode terakhir yang dikirim (tidak ada email ganda).

Bila **Kalender** diisi dan kalender tidak aktif pada awal periode, pengiriman periode itu dilewati (kolom **Jalan terakhir** menampilkan *Dilewati*). Contoh: jadwal harian dengan kalender "Hari kerja" tidak mengirim laporan untuk hari Sabtu dan Minggu.

> **Perhatian:** Menghapus kalender **tidak** menghapus jadwal yang memakainya. Jadwal tersebut tetap ada, isian **Kalender**-nya dikosongkan otomatis, dan sejak itu dikirim **setiap periode tanpa pembatasan** (berbeda dengan Traccar, yang ikut menghapus laporan terjadwalnya). Sebelum menghapus, halaman **Pengaturan → Kalender** menampilkan peringatan berisi daftar **Laporan terjadwal** yang masih memakai kalender itu ([Bab 16](16-atribut-kalender-telemetri.md)). Periksa jadwal tersebut setelah menghapus kalender.

### Daftar jadwal

![Daftar jadwal](img/15-jadwal.png)

*Gambar 15.11 — Tab **Jadwal**: kotak **Cari**, satu jadwal harian "Contoh Manual – Ringkasan harian" dengan **Jalan berikutnya** pukul 00.00, dan tombol **Jadwal baru** di kanan atas.*

Kolom daftar: **Nama**, **Laporan**, **Frekuensi**, **Format**, **Perangkat / grup**, **Penerima**, **Jalan berikutnya** (atau **Nonaktif**), **Jalan terakhir** (status dan pesan kesalahan bila ada). Gunakan kotak **Cari** untuk menyaring menurut nama, jenis laporan atau frekuensi, dan menu tiga titik pada baris untuk mengubah atau menghapus jadwal.

Batasan jadwal:

- Laporan dilampirkan langsung ke email (Traccar mengirim tautan). Lampiran lebih dari **20 MiB** gagal dikirim; persempit perangkat/grup atau gunakan tugas latar belakang.
- Jadwal dijalankan dengan hak akses pemiliknya; pengguna lain yang mengubah jadwal tidak menambah hak akses tersebut.

## Ringkasan

- Tab **Jalankan laporan**: pilih **Laporan**, **Perangkat**/**Grup**, **Zona waktu**, **Rentang waktu** (maks. 93 hari), lalu **Tampilkan**, **CSV** atau **XLSX** (maks. 20.000 baris).
- 12 jenis: **Gabungan**, **Rute**, **Posisi**, **Peristiwa**, **Perjalanan**, **Pemberhentian**, **Ringkasan**, **Kunjungan geofence**, **Grafik**, **Statistik**, **Pengemudi**, **Perawatan**.
- **Jalankan di latar belakang** (XLSX atau CSV) untuk laporan besar; unduh di **Tugas latar belakang** dalam 7 hari.
- **Jadwal** mengirim periode terakhir yang selesai lewat email **Harian**/**Mingguan**/**Bulanan**, opsional dibatasi **Kalender**.

## Lihat juga

- [Bab 07 — Perjalanan & berhenti](07-perjalanan-berhenti.md)
- [Bab 08 — Aktivitas / event](08-aktivitas-event.md)
- [Bab 09 — Geofence & POI](09-geofence-poi.md)
- [Bab 13 — Perawatan](13-perawatan.md)
- [Lampiran D — Konfigurasi](lampiran-d-konfigurasi.md)
