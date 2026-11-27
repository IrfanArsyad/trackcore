# Bab 13 — Perawatan

Di bab ini Anda akan belajar membuat jadwal **perawatan** kendaraan berdasarkan **jarak tempuh**, **jam mesin**, atau **tanggal** (misalnya ganti oli setiap 5.000 km atau servis berkala setiap 250 jam mesin), menautkannya ke kendaraan, memantau **status per perangkat** (baik, segera jatuh tempo, terlambat), mencatat servis yang sudah **selesai**, dan melihat **riwayat servis**.

## Konsep dasar

Satu **item perawatan** berisi:

- **Jenis** — besaran yang dipantau: **Jarak (odometer)**, **Jam mesin**, **Tanggal**, atau **Atribut lain** (atribut posisi numerik apa pun).
- **Awal** — nilai saat servis **pertama** jatuh tempo.
- **Interval** — jarak antar-servis berikutnya.

Titik jatuh temponya adalah **Awal**, **Awal + Interval**, **Awal + 2 × Interval**, dan seterusnya. Contoh: Awal 45.000 km, Interval 5.000 km → jatuh tempo di 45.000 km, 50.000 km, 55.000 km, dst.

Setiap kali nilai kendaraan **melewati** salah satu titik itu, TrackCore membuat peristiwa **Perlu perawatan** yang bisa dijadikan notifikasi ([Bab 10](10-notifikasi.md)). Item perawatan berlaku untuk kendaraan yang **ditautkan** kepadanya, langsung atau melalui grup, sehingga satu item "Ganti oli 5.000 km" bisa dipakai untuk seluruh armada.

> **Hak akses:** Semua peran dapat melihat item dan status perawatan untuk kendaraan yang ditautkan kepadanya. Membuat, mengubah, menghapus, menautkan item, dan menandai servis selesai: Administrator, Manajer, Operator (bukan akun **Baca saja**).

## Halaman Perawatan

Buka **Operasional → Perawatan**. Halaman ini memiliki dua tab:

- **Item** — daftar item perawatan dengan kolom **Nama**, **Jenis**, **Awal**, dan **Interval** (untuk jenis **Jarak (odometer)** keduanya selalu dalam satuan jarak Anda, misalnya "0 km" dan "5.000 km"), serta tombol **Perawatan baru** di kanan atas.
- **Status per perangkat** — status jatuh tempo setiap item untuk satu kendaraan.

![Halaman Perawatan, tab Item](img/13-perawatan.png)

*Gambar 13.1 — Tab **Item** berisi dua contoh: "Contoh Manual – Ganti oli mesin" (**Jarak (odometer)**, interval 5.000 km) dan "Contoh Manual – Servis berkala" (**Jam mesin**, interval 250 jam).*

## Membuat item perawatan

### Langkah-langkah: membuat item perawatan

1. Buka **Operasional → Perawatan**, tab **Item**, lalu klik **Perawatan baru**.
2. Isi **Nama**, misalnya "Ganti oli mesin".
3. Pilih **Jenis**. Isian berikutnya menyesuaikan:
   - **Jarak (odometer)**: **Awal (km)** dan **Interval (km)**. Satuan mengikuti preferensi jarak Anda.
   - **Jam mesin**: **Awal (jam)** dan **Interval (jam)**.
   - **Tanggal**: **Tanggal jatuh tempo pertama** dan **Interval (hari)**.
   - **Atribut lain**: **Atribut posisi** (nama atribut numerik yang dipantau, misalnya `fuelUsed` atau `obdOdometer`), lalu **Awal** dan **Interval** dalam satuan mentah atribut tersebut.
4. Opsional: tambahkan **Atribut**.
5. Klik **Simpan**.
6. Tautkan item ke kendaraan (lihat langkah berikutnya). Tanpa penautan, item tidak berlaku untuk kendaraan mana pun.

![Formulir Perawatan baru](img/13-form-perawatan.png)

*Gambar 13.2 — Formulir **Perawatan baru** dengan **Jenis** **Jarak (odometer)**: isian **Awal (km)** ("Nilai saat servis pertama jatuh tempo.") dan **Interval (km)** ("Ulangi setiap nilai ini setelah awal.").*

| Jenis | Sumber nilai | Contoh |
|---|---|---|
| **Jarak (odometer)** | Jarak total kendaraan yang dihitung server dari posisi GPS. | Ganti oli: Awal 45.000 km, Interval 5.000 km. |
| **Jam mesin** | Jam mesin akumulasi kendaraan (atribut posisi `hours`). | Servis alat berat: Awal 250 jam, Interval 250 jam. |
| **Tanggal** | Tanggal kalender, diperiksa server setiap menit. | Perpanjangan STNK/KIR: tanggal pertama 1 Juli 2027, Interval 365 hari. |
| **Atribut lain** | Atribut numerik di data posisi, misalnya odometer dari CAN bus. | `obdOdometer`, Awal 100.000, Interval 10.000 (satuan sesuai alat). |

> **Tips:** Untuk kendaraan lama yang odometernya sudah tinggi, samakan dulu odometer di TrackCore dengan odometer di dasbor kendaraan melalui **Armada → Perangkat** → menu baris → **Odometer & jam mesin** ([Bab 03](03-perangkat-gps.md)). Setelah itu isi **Awal** dengan angka servis berikutnya menurut buku servis.

> **Catatan:** Untuk jenis **Tanggal**, titik jatuh tempo yang sudah lewat saat item dibuat tidak memicu peristiwa; hitungan dimulai sejak item dibuat. Mengubah **Jenis**, **Awal**, atau **Interval** sebuah item akan mengatur ulang pemantauannya.

### Langkah-langkah: menautkan item ke kendaraan atau grup

1. Di tab **Item**, klik menu tiga titik pada baris item.
2. Pilih **Tetapkan ke perangkat & grup**.
3. Centang perangkat dan/atau grup (grup mencakup subgrupnya), lalu klik **Simpan**.

Penautan juga tersedia dari **Armada → Perangkat** → menu baris → **Koneksi** → tab **Perawatan**.

## Bagaimana peristiwa Perlu perawatan dipicu

- Peristiwa muncul tepat saat nilai kendaraan **berpindah melewati** titik jatuh tempo, misalnya odometer naik dari 44.980 km ke 45.010 km.
- Data pertama dari kendaraan hanya dipakai sebagai titik awal pengamatan; tidak memicu peristiwa.
- Nilai nol dianggap "belum ada data".
- Jika beberapa titik terlewati sekaligus (misalnya alat lama offline lalu odometer melompat 12.000 km), peristiwa hanya dibuat **sekali**, untuk titik tertinggi.
- Posisi lama yang baru terkirim belakangan diabaikan.

Untuk dikabari, buat aturan notifikasi dengan **Jenis peristiwa** **Perlu perawatan** ([Bab 10](10-notifikasi.md)). Templat bawaannya berbunyi "<kendaraan> perawatan <nama item> diperlukan pada <waktu>".

## Status per perangkat

### Langkah-langkah: memeriksa status perawatan kendaraan

1. Buka tab **Status per perangkat**.
2. Pilih **Perangkat**, misalnya "Pickup Ciputat 05".
3. Tabel menampilkan semua item yang berlaku untuk kendaraan tersebut, diurutkan dari yang paling mendesak.

| Kolom | Isi |
|---|---|
| **Nama** | Nama item perawatan. |
| **Jenis** | Jenis item. |
| **Saat ini** | Nilai terkini kendaraan (odometer, jam mesin, dsb.). |
| **Jatuh tempo berikutnya** | Titik jatuh tempo yang harus dikerjakan berikutnya. |
| **Terakhir diselesaikan** | Waktu servis terakhir dicatat. |
| **Status** | Lihat tabel di bawah. |

| Status | Arti |
|---|---|
| **Terlambat** | Titik jatuh tempo sudah terlewati dan belum ada servis selesai yang mencakupnya. **Jatuh tempo berikutnya** menunjukkan titik yang terlewat itu. |
| **Segera jatuh tempo** | Sisa menuju jatuh tempo tinggal 10 % dari interval atau kurang (misalnya kurang dari 500 km untuk interval 5.000 km). |
| **Baik** | Masih jauh dari jatuh tempo. |
| **Belum ada data** | Kendaraan belum melaporkan nilai yang dibutuhkan (misalnya alat tidak mengirim jam mesin). |

Jika tabel kosong dengan pesan **Tidak ada perawatan yang ditetapkan**, berarti belum ada item yang ditautkan ke kendaraan itu atau grupnya.

## Mencatat servis selesai

Setelah bengkel menyelesaikan servis, catat di TrackCore agar status kembali **Baik** dan jadwal berikutnya dihitung.

### Langkah-langkah: menandai servis selesai

1. Buka dialog penyelesaian dengan salah satu cara:
   - di tab **Status per perangkat**, klik ikon kunci pas (**Tandai selesai**) pada baris item; atau
   - di tab **Item**, klik menu tiga titik pada baris item → **Tandai selesai**.
2. Dialog **Selesaikan “<nama item>”** terbuka. Pastikan **Perangkat** benar (terisi otomatis bila dibuka dari tab status).
3. Opsional: isi **Odometer saat servis (km)** dan/atau **Jam mesin saat servis (jam)** sesuai catatan bengkel. Kosongkan untuk memakai pembacaan terakhir dari alat.
4. Opsional: isi **Catatan**, misalnya "Oli 10W-40, bengkel BSD, nota 0457".
5. Klik **Tandai selesai**.

Servis dianggap menutup titik jatuh tempo bila nilai saat servis sama dengan atau melebihi titik tersebut. Untuk item **Tanggal**, waktu penyelesaian yang dipakai.

> **Tips:** Bila servis dikerjakan sedikit lebih awal (misalnya di 44.800 km untuk jatuh tempo 45.000 km), status tetap menunggu titik 45.000 km. Catat servis setelah titik jatuh tempo terlewati, atau sesuaikan **Awal** item untuk kendaraan tersebut.

## Riwayat servis

Di tab **Item**, klik menu tiga titik pada baris item → **Riwayat**. Dialog **Riwayat servis: <nama item>** menampilkan setiap servis yang pernah dicatat dengan kolom **Selesai**, **Perangkat**, **Nilai saat servis**, **Odometer**, **Jam mesin**, dan **Catatan**. Jika belum ada, tampil **Belum ada servis tercatat**.

Untuk rekap seluruh armada, gunakan laporan **Perawatan** di [Bab 15](15-laporan.md).

## Ringkasan

- Item perawatan = **Jenis** + **Awal** + **Interval**; jatuh tempo di Awal, Awal + Interval, dst.
- Tautkan item ke kendaraan atau grup agar berlaku.
- Peristiwa **Perlu perawatan** muncul saat titik jatuh tempo terlewati; jadikan notifikasi bila perlu.
- Tab **Status per perangkat** menunjukkan **Terlambat**, **Segera jatuh tempo**, **Baik**, atau **Belum ada data**.
- Catat servis dengan **Tandai selesai**; riwayatnya ada di menu **Riwayat**.

## Lihat juga

- [Bab 03 — Perangkat GPS](03-perangkat-gps.md) (odometer & jam mesin)
- [Bab 10 — Notifikasi](10-notifikasi.md)
- [Bab 15 — Laporan](15-laporan.md)
