# Bab 07 — Perjalanan & berhenti

Di bab ini Anda akan belajar bagaimana TrackCore memotong data posisi menjadi **perjalanan** (*trip*) dan **pemberhentian** (*stop*), parameter apa saja yang memengaruhinya, beda antara berhenti dengan mesin hidup (diam) dan parkir, cara membaca perjalanan yang masih berlangsung, cara memakai halaman **Perjalanan & berhenti** beserta tab **Ringkasan**, cara menghitung ulang (khusus administrator), dan cara mengekspor tabel ke CSV.

## Konsep dasar

- **Perjalanan** adalah rentang waktu ketika kendaraan bergerak dari satu tempat ke tempat lain, misalnya dari gudang di Serpong ke pelanggan di Bintaro.
- **Pemberhentian** adalah rentang waktu di antara dua perjalanan ketika kendaraan tidak berpindah tempat, misalnya saat bongkar muat.

Perjalanan dan pemberhentian dihitung **otomatis oleh server** setiap kali posisi baru masuk, lalu disimpan. Karena itu halaman ini, daftar **Berhenti** di **Putar ulang** ([Bab 06](06-riwayat-putar-ulang.md)), peristiwa **Perangkat bergerak** / **Perangkat berhenti** ([Bab 08](08-aktivitas-event.md)) dan laporan **Perjalanan**, **Pemberhentian** serta **Ringkasan** ([Bab 15](15-laporan.md)) memakai angka yang sama.

Bila posisi datang terlambat (misalnya alat menyimpan data saat tidak ada sinyal lalu mengirimnya belakangan), server menghitung ulang bagian yang terdampak secara otomatis.

## Cara TrackCore mendeteksi perjalanan dan pemberhentian

TrackCore memakai logika yang sama dengan Traccar 6.17.0 ("logika baru", bawaan `trips.newLogic: true`). Secara sederhana:

1. **Apakah kendaraan bergerak?** Untuk setiap posisi, server menentukan status gerak:
   - bila opsi **pakai kunci kontak** aktif (`trips.useIgnition: true`) dan alat melaporkan kunci kontak (*ignition*), status gerak = kunci kontak hidup/mati;
   - selain itu, bila alat melaporkan status gerak (atribut `motion`), nilai itu yang dipakai;
   - selain itu, kendaraan dianggap bergerak bila kecepatannya di atas **ambang kecepatan** (bawaan 0,5 m/detik ≈ 1,8 km/j, `trips.speedThreshold`).
2. **Kapan perjalanan berakhir (mulai berhenti)?** Saat semua posisi dalam jendela waktu **durasi minimum** terakhir (bawaan **3 menit**, `trips.minDuration`) berada dalam radius **jarak minimum** (bawaan **200 m**, `trips.minDistance`) satu sama lain. Dengan kata lain, kendaraan tidak berpindah lebih dari 200 m selama 3 menit.
3. **Kapan perjalanan dimulai?** Saat kendaraan sudah menjauh lebih dari **jarak minimum** (200 m) dari titik berhentinya. Awal perjalanan ditarik mundur ke posisi ketika kendaraan benar-benar mulai bergerak, sehingga jam berangkat akurat.
4. **Celah data (*gap*).** Bila tidak ada data lebih lama dari **celah berhenti** (bawaan **1 jam**, `trips.stopGap`) dan kendaraan muncul lagi cukup jauh dari posisi terakhir dengan kecepatan rata-rata yang masuk akal, TrackCore menganggap kendaraan sempat berhenti di posisi terakhir sebelum celah. Perjalanan dipotong di sana, tidak disambung menjadi satu perjalanan panjang.
5. **Kunci kontak.** Bila **pakai kunci kontak** aktif dan alat melaporkan kunci kontak, perjalanan dimulai/berakhir tepat pada posisi ketika kunci kontak berubah.

> **Catatan:** Dengan logika bawaan, tidak ada penyaringan "perjalanan terlalu pendek". Setiap gerakan yang memenuhi aturan di atas tercatat sebagai perjalanan.

Posisi yang tidak valid (alat melaporkan GPS belum *fix*) atau yang ditandai usang dilewati dalam perhitungan, kecuali administrator mengaktifkan `trips.processInvalidPositions`.

### Parameter dan tempat mengubahnya

Parameter server diatur administrator di berkas konfigurasi (bagian `trips:`, lihat [Lampiran D](lampiran-d-konfigurasi.md)):

| Parameter | Bawaan | Arti |
|---|---|---|
| `trips.newLogic` | `true` | Memakai logika baru (dijelaskan di atas). `false` = logika lama Traccar. |
| `trips.minDistance` | 200 m | Jarak minimum untuk memulai perjalanan / radius untuk mendeteksi berhenti. |
| `trips.minDuration` | 180 s (3 menit) | Lama minimum kendaraan diam di radius tersebut agar dianggap berhenti. |
| `trips.stopGap` | 1 jam | Celah tanpa data yang memotong perjalanan. |
| `trips.speedThreshold` | 0,5 m/detik | Ambang kecepatan bila alat tidak melaporkan status gerak. |
| `trips.useIgnition` | `false` | Pakai kunci kontak sebagai penentu gerak. |
| `trips.processInvalidPositions` | `false` | Ikut memproses posisi tidak valid. |
| `trips.minimalTripDuration` | 5 menit | Hanya logika lama: durasi minimum perjalanan. |
| `trips.minimalTripDistance` | 500 m | Hanya logika lama: jarak minimum perjalanan. |
| `trips.minimalParkingDuration` | 5 menit | Hanya logika lama: durasi minimum parkir. |
| `trips.minimalNoDataDuration` | 60 menit | Hanya logika lama: celah tanpa data yang mengakhiri perjalanan. |

Nilai-nilai ini dapat ditimpa **per perangkat atau per grup** dengan atribut (nama sama seperti di Traccar), misalnya `report.trip.minDistance` (meter), `report.trip.minDuration` (detik), `report.trip.stopGap` (detik), `report.trip.useIgnition` dan `report.trip.speedThreshold` (m/detik). Contoh: untuk motor kurir di Pamulang yang sering berhenti sebentar, Anda dapat memberi grup "Motor" atribut `report.trip.minDuration` = `120`. Cara menambah atribut dijelaskan di [Bab 03](03-perangkat-gps.md) dan [Bab 16](16-atribut-kalender-telemetri.md).

> **Perhatian:** Mengubah parameter tidak otomatis mengubah perjalanan yang sudah tersimpan. Perubahan berlaku untuk data baru. Untuk menerapkannya ke data lama, administrator perlu menjalankan **Hitung ulang** (lihat di bawah).

## Diam (mesin hidup) dan Parkir

Setiap pemberhentian diberi **Jenis**:

| Jenis | Arti |
|---|---|
| **Diam (mesin hidup)** | Kendaraan berhenti tetapi mesin hidup paling sedikit separuh dari lama pemberhentian, misalnya menunggu penumpang dengan AC menyala (*idle*). |
| **Parkir** | Kendaraan berhenti dengan mesin mati (atau lama mesin hidup kurang dari separuh lama berhenti). |

Lama mesin hidup diambil dari jam mesin yang dilaporkan alat (atribut `hours`) atau, bila alat tidak mengirimnya, dari akumulasi waktu kunci kontak hidup. Bila alat tidak melaporkan kunci kontak sama sekali, semua pemberhentian akan tampil sebagai **Parkir**.

> **Tips:** **Waktu diam** yang besar pada tab **Ringkasan** berarti banyak bahan bakar terbuang saat kendaraan tidak bergerak. Ini indikator yang baik untuk evaluasi kebiasaan pengemudi.

## Perjalanan yang sedang berlangsung

Perjalanan atau pemberhentian terakhir yang belum selesai (kendaraan masih bergerak, atau masih berhenti) tetap ditampilkan. Pada kolom **Selesai** baris ini bertuliskan **Sedang berlangsung**. Angka jarak dan durasinya akan terus bertambah sampai segmen itu ditutup.

## Halaman Perjalanan & berhenti

![Halaman Perjalanan & berhenti](img/07-perjalanan.png)

*Gambar 7.1 — Halaman **Perjalanan & berhenti** untuk "Car Bintaro 03" dengan rentang **Kustom** 24 jam: tab **Perjalanan** (23 baris), **Pemberhentian** dan **Ringkasan**, serta tabel perjalanan dengan kolom **Odometer awal**. Tombol **Hitung ulang** dan **Ekspor CSV** ada di kanan atas.*

> **Hak akses:** Semua peran dapat membuka halaman ini untuk perangkat yang ditautkan ke akunnya. Tombol **Hitung ulang** hanya tampil untuk **Administrator** dan **Administrator server**.

### Langkah-langkah: melihat perjalanan satu kendaraan

1. Buka menu **Perjalanan & berhenti** di sidebar.
2. Pilih **Perangkat** (wajib), misalnya "Car Bintaro 03".
3. Pilih **Rentang waktu** (bawaan **Hari ini**; bila halaman dibuka dari tautan yang sudah membawa rentang, pilihan menunjukkan **Kustom**; pilihan cepat sama seperti di [Bab 06](06-riwayat-putar-ulang.md)), atau isi **Dari** dan **Sampai**. Rentang maksimum 31 hari (`tracking.maxQueryRange`).
4. Data dimuat otomatis. Pilih tab:
   - **Perjalanan** — daftar perjalanan;
   - **Pemberhentian** — daftar pemberhentian;
   - **Ringkasan** — angka total periode.

   Tab **Perjalanan** dan **Pemberhentian** menampilkan jumlah baris di sampingnya setelah datanya dimuat (tab yang belum dibuka tidak menampilkan angka).
5. Klik judul kolom yang dapat diurutkan untuk mengurutkan tabel.

Bila perangkat belum dipilih, tampil **Pilih perangkat** — *Pilih perangkat dan rentang waktu untuk melihat perjalanan dan pemberhentiannya.* Bila tidak ada data, tampil **Tidak ada perjalanan pada periode ini** atau **Tidak ada pemberhentian pada periode ini**.

> **Catatan:** Satu perjalanan yang bersinggungan dengan awal atau akhir periode tetap ditampilkan utuh (misalnya perjalanan yang dimulai pukul 23.40 kemarin dan berakhir 00.20 hari ini muncul di **Hari ini**).

### Kolom tab Perjalanan

| Kolom | Keterangan |
|---|---|
| **Mulai** | Tanggal dan jam berangkat. |
| **Dari** | Alamat (bila geocoder aktif) atau koordinat titik berangkat. |
| **Selesai** | Jam tiba, atau **Sedang berlangsung**. |
| **Ke** | Alamat atau koordinat titik tiba. |
| **Jarak** | Jarak tempuh perjalanan. |
| **Durasi** | Lama perjalanan. |
| **Kecepatan rata-rata** | Jarak dibagi durasi. |
| **Kecepatan maksimum** | Kecepatan tertinggi selama perjalanan. |
| **BBM terpakai** | Bahan bakar terpakai, bila alat melaporkan data BBM. |
| **Jam mesin** | Lama mesin hidup selama perjalanan. |
| **Odometer awal** | Odometer pada awal perjalanan (– bila perangkat tidak melaporkan odometer). |
| **Odometer akhir** | Odometer pada akhir perjalanan (– untuk perjalanan yang masih berlangsung). |
| **Pengemudi** | Nama pengemudi (atau ID-nya) bila teridentifikasi lewat RFID/iButton ([Bab 12](12-pengemudi.md)). |

Di ujung kanan setiap baris ada tombol **Putar ulang di peta** untuk membuka [Putar ulang](06-riwayat-putar-ulang.md) dengan periode perjalanan tersebut.

Di ponsel, beberapa kolom (alamat, kecepatan rata-rata, BBM, jam mesin, odometer, pengemudi) disembunyikan agar tabel tetap terbaca.

### Kolom tab Pemberhentian

| Kolom | Keterangan |
|---|---|
| **Mulai** | Jam mulai berhenti. |
| **Selesai** | Jam berangkat lagi, atau **Sedang berlangsung**. |
| **Durasi** | Lama berhenti. |
| **Jenis** | **Diam (mesin hidup)** atau **Parkir**. |
| **Alamat** | Alamat atau koordinat lokasi berhenti. |
| **Jam mesin** | Lama mesin hidup selama berhenti. |
| **BBM terpakai** | Bahan bakar terpakai selama berhenti. |

Tombol **Putar ulang di peta** juga tersedia untuk setiap pemberhentian.

![Tab Pemberhentian](img/07-pemberhentian.png)

*Gambar 7.2 — Tab **Pemberhentian** (22 baris): jam mulai dan selesai, **Durasi**, **Jenis** (di sini semuanya **Parkir**), lokasi, **Jam mesin**, **BBM terpakai**, dan tombol **Putar ulang di peta** di ujung kanan.*

### Tab Ringkasan

Tab **Ringkasan** menampilkan kartu-kartu angka untuk perangkat dan periode yang dipilih:

| Kartu | Keterangan |
|---|---|
| **Jarak** | Total jarak tempuh. |
| **Waktu berkendara** | Total durasi semua perjalanan. |
| **Waktu berhenti** | Total durasi semua pemberhentian. |
| **Waktu diam** | Total waktu mesin hidup saat berhenti. |
| **Kecepatan rata-rata** | Jarak dibagi waktu berkendara. |
| **Kecepatan maksimum** | Kecepatan tertinggi pada periode. |
| **Jam mesin** | Total lama mesin hidup. |
| **BBM terpakai** | Total bahan bakar terpakai (bila tersedia). |
| **Perjalanan** | Jumlah perjalanan. |
| **Pemberhentian** | Jumlah pemberhentian. |

![Tab Ringkasan](img/07-ringkasan.png)

*Gambar 7.3 — Tab **Ringkasan**: kartu jarak, waktu berkendara/berhenti/diam, kecepatan, jam mesin, BBM, serta jumlah perjalanan dan pemberhentian. Tombol **Ekspor CSV** nonaktif di tab ini.*

> **Catatan:** **BBM terpakai** dihitung dari data BBM alat (konsumsi atau level tangki). Pengisian atau pengurasan tangki tidak dikurangkan secara terpisah, sehingga angka ini sebaiknya dibaca sebagai perkiraan.

## Mengekspor ke CSV

### Langkah-langkah: mengekspor tabel perjalanan atau pemberhentian

1. Tampilkan data pada tab **Perjalanan** atau **Pemberhentian**.
2. Klik **Ekspor CSV** di kanan atas.
3. Peramban mengunduh berkas bernama misalnya `trips-Car_Bintaro_03-2026-11-26.csv` (atau `stops-…` untuk pemberhentian).

Isi CSV sama persis dengan tabel di layar: judul kolom dalam bahasa antarmuka, dan nilai sudah diformat dalam satuan dan zona waktu Anda (apa yang terlihat itulah yang diekspor). Berkas memakai UTF-8 sehingga huruf terbaca benar di Excel.

Tombol **Ekspor CSV** nonaktif bila tabel kosong dan pada tab **Ringkasan**. Untuk laporan banyak kendaraan sekaligus atau format XLSX, gunakan menu **Laporan** ([Bab 15](15-laporan.md)).

## Menghitung ulang perjalanan (administrator)

**Hitung ulang** memerintahkan server menghitung kembali perjalanan dan pemberhentian sebuah perangkat dari data posisi yang tersimpan. Gunakan setelah administrator mengubah parameter perjalanan (di konfigurasi atau atribut perangkat/grup), atau bila Anda menduga hasilnya tidak sesuai.

> **Hak akses:** Hanya **Administrator** (admin tenant) dan **Administrator server**. Tindakan ini dicatat di **Log audit**.

### Langkah-langkah: menghitung ulang

1. Di halaman **Perjalanan & berhenti**, pilih **Perangkat** dan **Rentang waktu** yang ingin diperbaiki.
2. Klik **Hitung ulang** di kanan atas.
3. Baca konfirmasi: *Hitung ulang perjalanan dan pemberhentian untuk perangkat dan periode ini? Hasil lama diganti dengan versi baru.* Klik **Hitung ulang**.
4. Tunggu hingga muncul pemberitahuan, misalnya **Dihitung ulang: 12 perjalanan dan 11 pemberhentian.** atau **Dihitung ulang: tidak ada perubahan.** Tabel dimuat ulang otomatis.

> **Catatan:** Perhitungan ulang dimulai dari segmen sebelum waktu **Dari** dan mencakup rentang sampai **Sampai**. Dengan logika bawaan (logika baru), server berhenti tepat setelah **Sampai** begitu hasil perhitungan menyambung kembali dengan perjalanan yang sudah tersimpan, sehingga perjalanan sesudah rentang tidak diubah. Bila hasilnya tidak pernah menyambung (misalnya setelah parameter diubah) atau perangkat memakai logika lama, perhitungan diteruskan sampai posisi terbaru agar data tetap bersambung. Pemberitahuan menampilkan rentang yang benar-benar dihitung ulang (*Dihitung ulang … – …*).

## Batasan yang perlu diketahui

- Satu permintaan menampilkan paling banyak 10.000 baris per perangkat; gunakan rentang yang lebih pendek bila data sangat padat.
- Penghapusan posisi lama oleh kebijakan retensi (`tracking.retentionDays`) tidak menghapus perjalanan yang sudah tersimpan.
- Perjalanan dihitung atas seluruh riwayat perangkat. Hasilnya bisa sedikit berbeda dengan laporan Traccar yang menghitung ulang hanya di dalam rentang laporan, terutama untuk perjalanan yang terpotong tepat di batas rentang.

## Ringkasan

- Perjalanan dan pemberhentian dihitung otomatis oleh server dan dipakai bersama oleh putar ulang, peristiwa dan laporan.
- Logika bawaan: berhenti bila tidak berpindah > 200 m selama 3 menit; mulai jalan bila menjauh > 200 m; celah data > 1 jam memotong perjalanan; opsional pakai kunci kontak.
- Pemberhentian berjenis **Diam (mesin hidup)** atau **Parkir**; segmen yang belum selesai bertuliskan **Sedang berlangsung**.
- Tab **Perjalanan**, **Pemberhentian**, **Ringkasan**; tombol **Putar ulang di peta** per baris; **Ekspor CSV** untuk tabel.
- **Hitung ulang** (administrator) setelah parameter berubah.

## Lihat juga

- [Bab 06 — Riwayat & putar ulang](06-riwayat-putar-ulang.md)
- [Bab 08 — Aktivitas / event](08-aktivitas-event.md) (peristiwa **Perangkat bergerak** / **Perangkat berhenti**)
- [Bab 15 — Laporan](15-laporan.md) (laporan **Perjalanan**, **Pemberhentian**, **Ringkasan**, **Pengemudi**)
- [Lampiran D — Konfigurasi](lampiran-d-konfigurasi.md)
