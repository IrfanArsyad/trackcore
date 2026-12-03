# Bab 16 — Atribut terhitung, kalender & telemetri

Di bab ini Anda akan belajar tiga fitur lanjutan yang mengolah dan membatasi data: **atribut terhitung** (membuat nilai baru dari data alat dengan rumus CEL, termasuk mengonversi rumus JEXL dari Traccar), **kalender** (jadwal iCalendar untuk membatasi geofence, notifikasi, dan laporan ke jam tertentu), serta **sensor telemetri dan kalibrasi** (misalnya mengubah tegangan sensor tangki menjadi liter).

Bab ini ditujukan untuk administrator dan staf teknis yang sudah memahami data yang dikirim alat GPS. Istilah *atribut posisi* berarti nilai tambahan yang menyertai setiap posisi, misalnya `ignition`, `power`, `adc1`, atau `fuel` (lihat [Lampiran C](lampiran-c-glosarium.md)).

## Atribut terhitung

**Atribut terhitung** adalah rumus yang dijalankan server untuk **setiap posisi baru** dari kendaraan yang ditautkan. Hasilnya disimpan sebagai atribut posisi, sehingga bisa tampil di kartu kendaraan, dipakai di laporan dan grafik, atau diteruskan ke sistem lain. Contoh pemakaian:

- mengubah nilai input analog `adc1` menjadi liter bahan bakar,
- menandai "aki lemah" bila tegangan di bawah 11,5 V,
- memberi label teks "Mesin hidup" / "Mesin mati".

Rumus ditulis dalam bahasa **CEL** (*Common Expression Language*). Traccar memakai bahasa lain, **JEXL**; TrackCore menyediakan alat konversi otomatis (lihat bagian Konversi dari JEXL).

> **Hak akses:** Semua peran dapat melihat atribut terhitung yang tertaut kepadanya dan menguji ekspresi pada perangkat yang dapat dilihatnya. Membuat, mengubah, menghapus, dan menautkan: Administrator, Manajer, Operator (bukan akun **Baca saja**).

### Halaman Atribut terhitung

Buka **Pengaturan → Atribut terhitung**. Daftar memiliki kolom **Deskripsi**, **Kunci atribut**, **Ekspresi (CEL)**, **Jenis hasil**, dan **Prioritas**, serta tombol **Atribut terhitung baru**.

![Halaman Atribut terhitung](img/16-atribut-terhitung.png)

*Gambar 16.1 — Daftar atribut terhitung. Contoh: "Contoh Manual – Kecepatan km/j" dengan **Kunci atribut** `speedKmh`, ekspresi `speed * 3.6`, **Jenis hasil** **Angka**, dan **Prioritas** 0.*

### Langkah-langkah: membuat atribut terhitung

1. Buka **Pengaturan → Atribut terhitung**, lalu klik **Atribut terhitung baru**.
2. Isi **Deskripsi**, misalnya "Bahan bakar dari ADC1".
3. Isi **Kunci atribut**, yaitu nama atribut yang menerima hasil, misalnya `fuel`. Harus diawali huruf; boleh huruf, angka, `_`, `.`, atau `-` (maks. 128 karakter).
4. Pilih **Jenis hasil**: **Angka**, **Boolean**, atau **Teks**.
5. Isi **Prioritas** (bilangan bulat, bawaan 0). Atribut dengan prioritas lebih tinggi dievaluasi lebih dulu.
6. Tulis **Ekspresi (CEL)**, misalnya `attributes.adc1 * 0.25`.
7. Uji ekspresi di bagian **Alat ekspresi** (lihat di bawah) sebelum menyimpan.
8. Klik **Simpan**. Server memeriksa sintaks dan jenis hasil; ekspresi yang salah ditolak dengan lokasi galatnya (baris:kolom).
9. Tautkan atribut ke kendaraan: menu tiga titik pada baris → **Tetapkan ke perangkat & grup** → centang perangkat/grup → **Simpan**. Tanpa penautan, atribut tidak dijalankan untuk kendaraan mana pun.

![Formulir Atribut terhitung baru](img/16-form-atribut.png)

*Gambar 16.2 — Formulir **Atribut terhitung baru**: **Deskripsi**, **Kunci atribut**, **Jenis hasil**, **Prioritas**, **Ekspresi (CEL)**, dan panel **Alat ekspresi** di bagian bawah.*

| Isian | Keterangan |
|---|---|
| **Deskripsi** | Nama yang mudah dipahami. Wajib. |
| **Kunci atribut** | Atribut posisi yang menerima hasil, mis. `fuel` atau `driverAlarm`. Boleh juga kolom posisi `valid` (Boolean), `latitude`, `longitude`, `altitude`, `speed`, `course`, `accuracy` (Angka), atau `address` (Teks), dengan jenis hasil yang sesuai. |
| **Jenis hasil** | **Angka**, **Boolean**, atau **Teks**. Hasil dikonversi ke jenis ini; jika tidak bisa, atribut dilewati. |
| **Prioritas** | Urutan evaluasi: lebih tinggi lebih dulu. Hasil atribut yang dievaluasi lebih dulu bisa dipakai atribut berikutnya. |
| **Ekspresi (CEL)** | Rumus. Maksimal 4.096 karakter. |

### Variabel yang tersedia dalam ekspresi

| Variabel | Isi |
|---|---|
| `speed`, `course`, `altitude`, `accuracy`, `latitude`, `longitude` | Kolom posisi. **Kecepatan dalam m/detik**, jarak dalam meter. |
| `valid`, `outdated`, `address`, `protocol` | Status fix GNSS, posisi usang, alamat (teks kosong bila tidak ada), nama protokol. |
| `fixTime`, `deviceTime`, `serverTime` | Waktu posisi. |
| `distance`, `totalDistance` | Jarak dari posisi sebelumnya dan jarak total (meter). |
| `attributes.<nama>` | Atribut posisi dari alat, mis. `attributes.ignition`, `attributes.adc1`. Untuk nama yang mengandung karakter khusus gunakan `attributes['nama-atribut']`. |
| `device.<nama>` | Atribut perangkat efektif (gabungan server, grup, dan perangkat), mis. `device.fuelCapacity`. |
| `last.<nama>` | Kolom dan atribut posisi **sebelumnya**, mis. `last.speed`, `last.fuel`. Kosong untuk posisi pertama. |

Tersedia juga fungsi teks (mis. `contains`, `startsWith`, `lowerAscii`, `trim`) dan fungsi matematika (mis. `math.abs`, `math.round`, `math.greatest`, `math.least`).

### Contoh ekspresi

| Tujuan | Kunci atribut / Jenis | Ekspresi |
|---|---|---|
| Liter bahan bakar dari ADC (0,25 L per satuan) | `fuel` / Angka | `attributes.adc1 * 0.25` |
| Persentase tangki dari kapasitas di atribut perangkat | `fuelLevel` / Angka | `attributes.fuel / device.fuelCapacity * 100.0` |
| Kecepatan dalam km/j | `speedKmh` / Angka | `speed * 3.6` |
| Kecepatan di atas 80 km/j (22,22 m/detik) | `ngebut` / Boolean | `speed > 22.22` |
| Aki lemah (di bawah 11,5 V) | `akiLemah` / Boolean | `has(attributes.power) ? attributes.power < 11.5 : false` |
| Label status mesin | `statusMesin` / Teks | `has(attributes.ignition) && attributes.ignition ? 'Mesin hidup' : 'Mesin mati'` |
| Perubahan bahan bakar sejak posisi sebelumnya | `fuelDelta` / Angka | `has(last.fuel) && has(attributes.fuel) ? attributes.fuel - last.fuel : 0.0` |

> **Tips:** Atribut yang tidak dikirim alat pada suatu posisi membuat ekspresi galat, dan atribut terhitung itu dilewati untuk posisi tersebut. Gunakan `has(attributes.nama) ? ... : ...` bila alat tidak selalu mengirim atribut yang Anda pakai. Tulis angka desimal dengan titik (`0.25`, `11.5`), bukan koma.

> **Catatan:** Jika ekspresi menghasilkan `null`, atribut dihapus dari posisi. Jika ekspresi galat atau melampaui batas (waktu eksekusi 10 milidetik, kompleksitas tertentu, hasil teks maksimal 4.096 karakter), hanya atribut itu yang dilewati; posisinya tetap tersimpan.

### Menguji ekspresi terhadap perangkat

Di bagian bawah formulir ada panel **Alat ekspresi**.

![Panel Alat ekspresi](img/16-alat-ekspresi.png)

*Gambar 16.3 — Panel **Alat ekspresi**: **Perangkat uji** dan tombol **Uji ekspresi** di atas, isian **Ekspresi JEXL** dan tombol **Konversi** di bawah.*

1. Pilih **Perangkat uji**, misalnya "Car Bintaro 03".
2. Klik **Uji ekspresi**.
3. Server mengevaluasi ekspresi yang sedang Anda tulis terhadap **posisi terakhir** perangkat tersebut (beserta posisi sebelumnya dan atribut perangkatnya). Tidak ada yang disimpan.
4. Hasil tampil sebagai **Hasil: <nilai>** disertai keterangan tipe keluaran, biaya evaluasi, durasi (md), dan nomor posisi yang dipakai. Galat ditampilkan dengan lokasi baris:kolom.

Perangkat uji harus sudah pernah mengirim posisi. Jika belum memilih perangkat atau ekspresi masih kosong, muncul **Pilih perangkat dan isi ekspresi terlebih dahulu.**

### Urutan dan prioritas

- Untuk satu **Kunci atribut** yang sama, hanya atribut dari tingkat penautan **paling spesifik** yang dipakai: tautan langsung ke perangkat mengalahkan tautan ke grup perangkat, dan grup mengalahkan grup induknya. Ini memungkinkan rumus umum di grup "Tangerang Selatan" dan rumus khusus untuk satu kendaraan.
- Atribut yang tersisa dijalankan dari **prioritas tertinggi** ke terendah, sehingga hasil atribut berprioritas tinggi bisa dipakai atribut berprioritas rendah (mis. `fuel` dengan prioritas 10, lalu `fuelLevel` yang memakai `attributes.fuel` dengan prioritas 0).
- Atribut terhitung dijalankan **setelah** kalibrasi telemetri (lihat bagian akhir bab ini), jadi ekspresi dapat memakai nilai hasil kalibrasi.

> **Catatan:** Perubahan atribut perangkat (misalnya `fuelCapacity`) dapat memerlukan hingga sekitar 30 detik sebelum terbaca oleh atribut terhitung.

### Konversi dari JEXL (Traccar)

Jika Anda bermigrasi dari Traccar, rumus lama dalam JEXL dapat dikonversi otomatis.

1. Di formulir atribut terhitung, pada panel **Alat ekspresi**, tempel rumus JEXL di **Ekspresi JEXL**.
2. Klik **Konversi**.
3. Periksa **Ekspresi CEL hasil konversi** dan daftar **Diagnostik** (**Galat**, **Peringatan**, **Catatan**, dengan posisi karakter). Jika tampil **Dikonversi tanpa peringatan.**, hasil konversi setara.
4. Klik **Gunakan ekspresi hasil konversi** untuk memindahkannya ke isian **Ekspresi (CEL)**.
5. Uji dengan **Uji ekspresi**, lalu **Simpan**.

Jika muncul **Ekspresi JEXL ini tidak dapat dikonversi otomatis. Periksa galat di bawah.**, tulis ulang rumus secara manual.

Perbedaan penting yang harus Anda periksa setelah konversi:

| Hal | Traccar (JEXL) | TrackCore (CEL) |
|---|---|---|
| Satuan kecepatan | knot | **m/detik**. Konverter menyesuaikannya otomatis: `speed > 50` menjadi `knots(speed) > 50.0`, dan rumus yang mengisi atribut `speed` dibungkus `fromKnots(...)`. Rumus yang Anda tulis langsung dalam CEL tetap memakai m/detik. Rumus yang **sudah** diimpor atau dikonversi sebelum versi ini tidak berubah; periksa angka batasnya. |
| Atribut perangkat | nama langsung, mis. `fuelCapacity` | harus ditulis `device.fuelCapacity`. Konverter selalu menganggap nama langsung sebagai atribut posisi (`attributes.fuelCapacity`), jadi ubah manual. |
| Nilai posisi sebelumnya | `lastSpeed`, `lastFuel` | `knots(last.speed)`, `last.fuel` |
| Pembagian | bilangan bulat bisa menghasilkan pembagian bulat | selalu pembagian desimal |
| `math:round` | Java `Math.round` | `math.round` membulatkan setengah menjauhi nol (beda untuk angka negatif) |
| Prioritas negatif | dijalankan di tahap awal | dijalankan paling akhir (satu tahap saja) |

Konstruksi JEXL berikut **tidak didukung** dan harus ditulis ulang: variabel lokal (`var`), perulangan (`for`, `while`), pernyataan `if/else` dan `return` (ganti dengan `kondisi ? a : b`), beberapa pernyataan dipisah `;`, fungsi `math:pow`, `math:log`, `math:sin` dan sejenisnya, serta pembuatan objek `new(...)`.

## Kalender

**Kalender** adalah jadwal dalam format iCalendar (standar yang sama dengan Google Calendar dan Outlook). Kalender dipakai untuk membatasi kapan sesuatu berlaku:

| Tempat | Isian | Efek |
|---|---|---|
| Aturan notifikasi ([Bab 10](10-notifikasi.md)) | **Kalender** | Notifikasi hanya dikirim saat kalender aktif. |
| Geofence ([Bab 09](09-geofence-poi.md)) | **Kalender aktif** | Geofence hanya berlaku saat kalender aktif. |
| Jadwal laporan ([Bab 15](15-laporan.md)) | **Kalender** | Laporan terjadwal hanya dikirim saat kalender aktif. |
| Perangkat ([Bab 03](03-perangkat-gps.md)) | **Kalender** | Kalender milik perangkat. |

Tanpa kalender (pilihan **Tidak ada**), fitur tersebut selalu berlaku.

> **Hak akses:** Semua peran dapat melihat kalender yang dapat diaksesnya dan memeriksa waktu. Membuat, mengubah, dan menghapus kalender: Administrator, Manajer, Operator (bukan akun **Baca saja**).

### Halaman Kalender

Buka **Pengaturan → Kalender**. Daftar memiliki kolom **Nama** dan **Acara** (jumlah acara di dalam kalender), serta tombol **Kalender baru**. Server demo memiliki contoh "Contoh Manual – Jam kerja" (Senin–Jumat 08.00–17.00 WIB).

![Halaman Kalender](img/16-kalender.png)

*Gambar 16.4 — Daftar kalender dengan kolom **Nama** dan **Acara**. Contoh: "Contoh Manual – Jam kerja" berisi 1 acara.*

### Langkah-langkah: membuat kalender jam kerja dengan pembuat jadwal

1. Buka **Pengaturan → Kalender**, lalu klik **Kalender baru**.
2. Isi **Nama**, misalnya "Jam kerja kantor BSD".
3. Di bagian **Pembuat jadwal mingguan**, centang **Hari** (bawaan **Sen**–**Jum**), isi **Jam mulai** (mis. 08:00), **Jam selesai** (mis. 17:00), dan **Mulai tanggal**.
4. Klik **Buat jadwal**. Isian **Data iCalendar** terisi otomatis dan muncul pesan **Jadwal dibuat**. Zona waktu yang dipakai adalah zona waktu di preferensi Anda (mis. Asia/Jakarta).
5. Klik **Simpan**.

![Formulir Kalender baru](img/16-form-kalender.png)

*Gambar 16.5 — Formulir **Kalender baru**: **Nama**, **Data iCalendar**, **Atribut**, tombol **Impor berkas .ics** dengan keterangan "Berkas .ics, maksimal 256 KB.", dan bagian **Pembuat jadwal mingguan** (**Hari** Sen–Jum tercentang, **Jam mulai** 08.00, **Jam selesai** 17.00, **Mulai tanggal**, tombol **Buat jadwal**).*

> **Perhatian:** **Buat jadwal** menggantikan seluruh isi **Data iCalendar** yang sudah ada.

> **Tips:** Jika **Jam selesai** lebih awal dari **Jam mulai** (mis. 22:00 sampai 06:00), jadwal otomatis dianggap melewati tengah malam, cocok untuk shift malam.

### Langkah-langkah: mengimpor berkas .ics

1. Di formulir kalender, klik **Impor berkas .ics** dan pilih berkas dari komputer (mis. ekspor dari Google Calendar). Ukuran maksimal berkas 256 KB (keterangan di bawah tombol); berkas yang lebih besar ditolak dengan pesan "Berkas lebih besar dari ...".
2. Jika berkas valid, isian **Data iCalendar** terisi dan muncul **Berkas kalender diimpor**.
3. Isi **Nama**, lalu klik **Simpan**.

### Menulis data iCalendar sendiri

Isian **Data iCalendar** menerima teks RFC 5545 (`BEGIN:VCALENDAR` … `END:VCALENDAR`). Contoh kalender "Di luar jam kerja" (malam hari kerja dan akhir pekan, WIB):

```
BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//Contoh//Kalender//ID
BEGIN:VEVENT
UID:malam-hari-kerja
DTSTART;TZID=Asia/Jakarta:20270104T170000
DTEND;TZID=Asia/Jakarta:20270105T080000
RRULE:FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR
SUMMARY:Malam hari kerja
END:VEVENT
BEGIN:VEVENT
UID:akhir-pekan
DTSTART;TZID=Asia/Jakarta:20270102T000000
DTEND;TZID=Asia/Jakarta:20270104T000000
RRULE:FREQ=WEEKLY;BYDAY=SA
SUMMARY:Akhir pekan
END:VEVENT
END:VCALENDAR
```

Yang didukung: aturan pengulangan (`RRULE`, `EXRULE`), pengecualian tanggal (`EXDATE`, misalnya untuk hari libur nasional), tanggal tambahan (`RDATE`), acara yang dipindah atau dibatalkan (`RECURRENCE-ID`), zona waktu IANA (`Asia/Jakarta`) maupun nama zona Windows, serta `DTEND` atau `DURATION`.

Batasan:

- Setiap acara dengan jam wajib memiliki `DTEND` atau `DURATION`.
- Pengulangan per detik/per menit (`FREQ=SECONDLY`/`MINUTELY`) ditolak.
- Maksimal 1.000 acara dan 256 KiB data per kalender.
- Waktu mulai termasuk dalam periode, waktu selesai tidak (08:00–17:00 berarti aktif dari 08:00:00 sampai sebelum 17:00:00).

> **Tips:** Untuk acara sepanjang hari, gunakan jam dengan `TZID` seperti contoh "Akhir pekan" di atas, bukan nilai tanggal saja (`VALUE=DATE`). Nilai tanggal saja dihitung dalam UTC, sehingga di WIB bergeser 7 jam.

### Langkah-langkah: memeriksa apakah kalender aktif pada waktu tertentu

1. Di daftar kalender, klik menu tiga titik pada baris kalender → **Periksa waktu**.
2. Dialog **Periksa “<nama>”** terbuka dengan isian **Waktu** (dalam zona waktu Anda) yang terisi waktu sekarang.
3. Ubah waktunya bila perlu, misalnya Sabtu pukul 10.00, lalu klik **Periksa**.
4. Hasil tampil sebagai **Aktif pada waktu ini** atau **Tidak aktif pada waktu ini**, beserta periode aktif yang mencakup waktu tersebut (nama acara, jam mulai–selesai).

### Menghapus kalender

Pilih **Hapus** pada menu baris kalender. Jika kalender masih dipakai, konfirmasi penghapusan mencantumkan pemakainya, misalnya "Kalender ini masih dipakai oleh:" diikuti daftar **Perangkat**, **Geofence**, **Notifikasi**, dan **Laporan terjadwal** beserta namanya, lalu peringatan "Menghapus kalender ini juga melepasnya dari semua objek di atas: semuanya tidak lagi dibatasi jadwal dan berlaku setiap saat. Laporan terjadwal tetap ada."

> **Perhatian:** Setelah kalender dihapus, perangkat, geofence, notifikasi, dan jadwal laporan yang memakainya **tetap ada**, tetapi isian **Kalender** di objek-objek itu otomatis dikosongkan (selalu berlaku). Laporan terjadwal, misalnya, akan terkirim setiap jadwal tanpa batasan jam. Pilih kalender pengganti di objek-objek tersebut bila batasan jadwal masih diperlukan.

## Sensor telemetri dan kalibrasi

### Sensor yang dikenali

TrackCore mengenali banyak atribut sensor standar dari alat GPS beserta satuannya, misalnya kunci kontak (`ignition`), tegangan aki (`power`, `battery`), level baterai (`batteryLevel`), bahan bakar (`fuel` dalam liter, `fuelLevel` dalam persen), suhu (`temp1`, `coolantTemp`), RPM, jumlah satelit, input/output digital, dan lainnya. Nilai sensor dipakai di:

- bagian **Sensor langsung** pada kartu kendaraan di **Tampilan armada** ([Bab 04](04-tampilan-armada.md)); bila posisi terakhir tidak membawa sensor yang dikenali, tampil **Tidak ada data sensor pada posisi terakhir.**;
- laporan **Grafik**, isian **Nilai yang digrafikkan** (mis. `speed, fuel`) di [Bab 15](15-laporan.md).

Semua nilai disimpan dalam satuan metrik (SI) dan dikonversi ke satuan preferensi Anda saat ditampilkan.

### Kalibrasi sensor

Banyak sensor tangki bahan bakar atau suhu mengirim nilai mentah (mis. tegangan dalam milivolt atau angka ADC) yang tidak linier terhadap isi tangki. **Kalibrasi** mengubah nilai mentah itu menjadi nilai yang bermakna, per perangkat:

- **Linier** (`linear`): `nilai × faktor + offset`. Cocok untuk sensor yang hubungannya lurus.
- **Tabel** (`table`): daftar pasangan titik (nilai mentah → nilai hasil), 2 sampai 256 titik dengan nilai mentah yang terus naik. Nilai di antara titik dihitung secara interpolasi linier. Di luar rentang tabel, hasil **dibatasi** ke titik terdekat (bawaan) atau **diekstrapolasi** bila pembatasan dimatikan. Cocok untuk tangki berbentuk tidak beraturan.

Aturan kalibrasi:

- Nilai mentah **tidak pernah diubah**. Hasil kalibrasi ditulis ke atribut lain (atribut target harus berbeda dari atribut sumber dan bukan kolom posisi utama seperti `speed`).
- Kalibrasi tidak berantai: sumber selalu dibaca dari data mentah alat.
- Kalibrasi yang salah dilewati dan dicatat di log server; penerimaan data GPS tidak pernah terganggu.
- Kalibrasi dijalankan **sebelum** atribut terhitung, sehingga hasilnya dapat dipakai di ekspresi CEL.

> **Catatan:** Saat ini **belum ada halaman antarmuka** untuk mengelola kalibrasi. Kalibrasi diatur oleh administrator melalui API `/api/v1/telemetry/calibrations` (memerlukan hak ubah data dan hak ubah perangkat, bukan akun **Perangkat baca saja**), misalnya dengan token API dari **Pengaturan → Akun** ([Bab 02](02-akun-preferensi.md)). Untuk konversi linier sederhana, Anda juga bisa memakai atribut terhitung (mis. `attributes.adc1 * 0.25`) yang dapat dikelola lewat antarmuka.

Contoh isi permintaan kalibrasi tabel tangki 70 L untuk "Pickup Ciputat 05", dari input analog `adc1` (milivolt) ke `fuel` (liter):

```json
{
  "deviceId": "<ID perangkat Pickup Ciputat 05>",
  "sourceKey": "adc1",
  "targetKey": "fuel",
  "method": "table",
  "points": [[0, 0], [850, 10], [1900, 30], [3100, 55], [3900, 70]],
  "clamp": true,
  "unit": "l",
  "description": "Tangki 70 L Pickup Ciputat 05",
  "enabled": true
}
```

Tabel titik biasanya diperoleh dari proses "kalibrasi tangki": kosongkan tangki, isi bertahap (mis. per 10 L), dan catat nilai sensor di setiap tahap. Untuk kalibrasi linier, gunakan `"method": "linear"` dengan `"factor"` dan `"offset"` sebagai pengganti `points`.

Setelah kalibrasi aktif, nilai `fuel` muncul di **Sensor langsung** pada kartu kendaraan dan dapat digrafikkan di laporan **Grafik**.

## Ringkasan

- **Atribut terhitung**: rumus CEL per posisi, harus ditautkan ke perangkat/grup; uji dulu dengan **Uji ekspresi**; kecepatan dalam m/detik.
- Rumus JEXL dari Traccar dapat dikonversi dengan **Konversi**, tetapi periksa satuan kecepatan, atribut perangkat (`device.`), dan konstruksi yang tidak didukung.
- **Kalender** membatasi notifikasi, geofence, jadwal laporan, dan perangkat ke jadwal tertentu; gunakan **Pembuat jadwal mingguan**, **Impor berkas .ics**, dan **Periksa waktu**.
- **Kalibrasi** mengubah nilai sensor mentah menjadi nilai bermakna (linier atau tabel); saat ini diatur lewat API.

## Lihat juga

- [Bab 03 — Perangkat GPS](03-perangkat-gps.md) (atribut perangkat, atribut efektif)
- [Bab 10 — Notifikasi](10-notifikasi.md)
- [Bab 15 — Laporan](15-laporan.md)
- [Bab 20 — Migrasi dari Traccar](20-migrasi-traccar.md)
