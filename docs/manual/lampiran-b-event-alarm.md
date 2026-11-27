# Lampiran B — Jenis peristiwa & alarm

Lampiran ini berisi daftar lengkap jenis peristiwa (*event*) dan subjenis alarm di TrackCore: label yang tampil di antarmuka berbahasa Indonesia, kunci teknis (dipakai di API, webhook, berkas laporan, dan pengaturan notifikasi dari Traccar), kapan peristiwa dibuat, serta pengaturan yang memengaruhinya. Penjelasan cara memakai halaman **Aktivitas** ada di [Bab 08](08-aktivitas-event.md).

Cara membaca kolom **Pengaturan terkait**:

- `events.*`, `trips.*`, `tracking.*` adalah kunci berkas konfigurasi server, diubah oleh administrator sistem ([Lampiran D](lampiran-d-konfigurasi.md)).
- Nama lain (misalnya `speedLimit`, `customAlarms`) adalah **atribut** yang dapat ditambahkan pada perangkat atau grup (beberapa juga pada geofence). Nilai atribut perangkat/grup menimpa nilai bawaan server. Cara menambah atribut: [Bab 03](03-perangkat-gps.md) dan [Bab 16](16-atribut-kalender-telemetri.md).

## B.1 Jenis peristiwa

| Label di UI | Kunci | Kapan dibuat | Pengaturan terkait |
|---|---|---|---|
| **Hasil perintah** | `commandResult` | Alat mengirim balasan atas perintah dari TrackCore. Atribut `result` berisi teks balasan. | — ([Bab 11](11-perintah.md)) |
| **Perangkat online** | `deviceOnline` | Status koneksi berubah menjadi Online. | Hanya bila `events.statusEnable: true` (bawaan `false`). |
| **Status tidak diketahui** | `deviceUnknown` | Status koneksi berubah menjadi Tidak diketahui. | Hanya bila `events.statusEnable: true`. |
| **Perangkat offline** | `deviceOffline` | Status koneksi berubah menjadi Offline (tidak ada data selama `tracking.offlineTimeout`, bawaan 10 menit; diperiksa setiap 30 detik). | Hanya bila `events.statusEnable: true`; `tracking.offlineTimeout`. |
| **Perangkat tidak aktif** | `deviceInactive` | Tidak ada data sama sekali selama batas tidak aktif. Dibuat satu kali per masa tidak aktif (diperiksa setiap jam). | `tracking.inactiveTimeout` (bawaan 168 jam = 7 hari); atribut `deviceInactivityStart` (milidetik). |
| **Perintah antrean terkirim** | `queuedCommandSent` | Perintah yang tersimpan di antrean terkirim ke alat saat alat tersambung kembali. | — ([Bab 11](11-perintah.md)) |
| **Perangkat bergerak** | `deviceMoving` | Awal perjalanan terdeteksi. Waktu peristiwa = posisi saat kendaraan mulai bergerak. | `trips.newLogic`, `trips.minDistance`, `trips.minDuration`, `trips.stopGap`, `trips.speedThreshold`, `trips.useIgnition`; atribut `report.trip.*`, `event.motion.speedThreshold`. Lihat [Bab 07](07-perjalanan-berhenti.md). |
| **Perangkat berhenti** | `deviceStopped` | Akhir perjalanan terdeteksi, atau celah data lebih lama dari `stopGap`. Dengan logika lama (`trips.newLogic: false`), berhenti karena celah data lebih lama dari `trips.minimalNoDataDuration` diberi atribut `reason` = `noData` (tampil **Tidak ada data diterima**). | Sama seperti di atas. |
| **Melebihi batas kecepatan** | `deviceOverspeed` | Kecepatan melewati batas × pengali, setelah bertahan selama durasi minimum. Satu peristiwa per episode; episode berakhir saat kecepatan kembali di bawah batas (dikurangi histeresis bila diatur). Atribut `speed` dan `speedLimit` (m/detik). | Batas: geofence yang sedang dimasuki (isian **Batas kecepatan** geofence, [Bab 09](09-geofence-poi.md)) > atribut posisi `speedLimit` dari alat > atribut perangkat/grup `speedLimit` > `events.defaultSpeedLimit` (m/detik, `0` = nonaktif). Lainnya: `events.overspeedMinDuration` (bawaan 0 s), `events.overspeedHysteresis` (m/detik, bawaan 0), `events.overspeedThresholdMultiplier` (bawaan 1), `events.overspeedPreferLowest` (bila beberapa geofence: pakai batas terendah; bawaan tertinggi); atribut `event.overspeed.minimalDuration`, `event.overspeed.hysteresis`, `event.overspeed.thresholdMultiplier`, `event.overspeed.preferLowest`. |
| **Bahan bakar turun** | `deviceFuelDrop` | Atribut `fuel` turun sekaligus ≥ ambang antara dua posisi. Atribut `before` dan `after`. | `events.fuelDropThreshold` (bawaan 5, satuan sama dengan nilai `fuel` dari alat; `0` = nonaktif); atribut `fuelDropThreshold`. |
| **Bahan bakar bertambah** | `deviceFuelIncrease` | Atribut `fuel` naik sekaligus ≥ ambang. | `events.fuelIncreaseThreshold` (bawaan 5); atribut `fuelIncreaseThreshold`. |
| **Masuk geofence** | `geofenceEnter` | Kendaraan masuk ke geofence yang ditetapkan untuk perangkat atau grupnya. | Penetapan geofence ([Bab 09](09-geofence-poi.md)); kalender geofence; atribut geofence `floor`/`ceiling` (ketinggian). |
| **Keluar geofence** | `geofenceExit` | Kendaraan keluar dari geofence lebih jauh dari jarak histeresis. Atribut `enterTime` dan `duration`. Melepas penetapan saat kendaraan di dalam juga menghasilkan keluar pada posisi berikutnya. | `events.geofenceHysteresis` (bawaan 20 m); kalender geofence. |
| **Berdiam di geofence** | `geofenceDwell` | Kendaraan berada di dalam geofence selama ≥ batas berdiam. Satu kali per kunjungan. | Atribut geofence `dwellSeconds` (detik; tanpa atribut ini tidak ada peristiwa berdiam). |
| **Melintasi geofence** | `geofenceCrossed` | Garis antara posisi sebelumnya dan posisi sekarang memotong geofence, padahal tidak ada posisi yang tercatat di dalamnya. | `events.geofenceSegmentCrossing: true` (semua geofence, bawaan `false`) atau atribut geofence `segmentCrossing` = benar. |
| **Kendaraan berdekatan** | `proximityEnter` | Jarak ke kendaraan terkait berubah dari di atas menjadi ≤ jarak masuk. Atribut `distance` (m). | Atribut perangkat `proximityEnterDistance` (m) atau `proximityDistance` (untuk masuk dan keluar); `proximityDevices` (daftar perangkat terkait). Tanpa `proximityDevices`, yang dianggap terkait adalah perangkat dalam grup yang sama, atau bila tanpa grup semua perangkat aktif di tenant. |
| **Kendaraan menjauh** | `proximityExit` | Jarak ke kendaraan terkait berubah dari ≤ menjadi di atas jarak keluar. | Atribut `proximityExitDistance` (m) atau `proximityDistance`; `proximityDevices`. |
| **Bergerak tanpa pendamping** | `unaccompaniedMotion` | Kendaraan berubah dari diam menjadi bergerak dan tidak ada kendaraan terkait dalam jarak tertentu. | Atribut `unaccompaniedDistance` (m, `0`/kosong = nonaktif); `proximityDevices`. |
| **Alarm** | `alarm` | Alat melaporkan satu atau beberapa alarm (atribut `alarm`). Satu peristiwa per subjenis. Lihat B.2. | `events.ignoreDuplicateAlerts` (bawaan `false`; bila `true`, subjenis yang sudah ada di posisi sebelumnya tidak dicatat lagi); atribut `event.ignoreDuplicateAlerts`. Alarm akselerasi/pengereman dari perhitungan server: atribut `event.behavior.accelerationThreshold`, `event.behavior.brakingThreshold` (m/detik²). |
| **Mesin hidup** | `ignitionOn` | Atribut `ignition` berubah dari mati menjadi hidup (posisi sebelumnya dan sekarang sama-sama melaporkan kunci kontak). | — |
| **Mesin mati** | `ignitionOff` | Atribut `ignition` berubah dari hidup menjadi mati. | — |
| **Perlu perawatan** | `maintenance` | Nilai pemantauan (jarak tempuh, jam mesin, tanggal atau atribut lain) melewati ambang jadwal perawatan. | Item perawatan ([Bab 13](13-perawatan.md)). |
| **Pesan teks diterima** | `textMessage` | Posisi berisi atribut `message` yang tidak kosong. | — |
| **Pengemudi berganti** | `driverChanged` | Atribut `driverUniqueId` berbeda dari posisi sebelumnya (termasuk identifikasi pertama). | Data pengemudi ([Bab 12](12-pengemudi.md)). |
| **Media diterima** | `media` | Alat mengirim foto, video atau audio; satu peristiwa per berkas dari alat (unggahan pengguna tidak). Atribut `media` (`image`/`video`/`audio`), `file` (nama berkas), `mediaId`. | — ([Bab 17](17-berbagi-penerusan-media.md)) |
| **Peristiwa kustom** | `custom` | Salah satu atribut boolean yang didaftarkan berubah menjadi benar (dari salah atau tidak ada). Atribut `alarm` berisi nama atribut tersebut. | Atribut perangkat `customAlarms` (daftar kunci atribut dipisah koma, misalnya `in1,doorOpen`). |

> **Catatan:** Satuan internal server adalah SI: kecepatan dalam **m/detik** (1 m/detik = 3,6 km/j), jarak dalam meter. Misalnya batas 80 km/j ditulis sebagai `22.22` pada `events.defaultSpeedLimit`. Isian **Batas kecepatan** pada formulir geofence sudah memakai satuan akun Anda sehingga tidak perlu dikonversi.

> **Catatan:** Peristiwa dari posisi yang terlambat atau terkirim ulang: hanya **Alarm** dan **Pesan teks diterima** yang tetap diperiksa (diberi tanda `late`). Peristiwa yang bergantung pada urutan (gerak, mesin, kecepatan, bahan bakar, pengemudi, kedekatan, geofence) tidak diulang untuk data lama.

## B.2 Subjenis alarm

Subjenis alarm berasal dari **alat GPS** (dilaporkan oleh protokol alat dalam atribut `alarm`). Alarm mana yang benar-benar dikirim bergantung pada merek, model dan pengaturan alat; lihat dokumentasi alat dan [Lampiran A](lampiran-a-protokol.md). Pengecualian: **Akselerasi mendadak** dan **Pengereman mendadak** juga dapat dihitung server dari perubahan kecepatan bila atribut ambangnya diisi.

| Label di UI | Kunci | Keterangan umum |
|---|---|---|
| **Umum** | `general` | Alarm umum tanpa jenis khusus. |
| **SOS** | `sos` | Tombol darurat/panik ditekan. |
| **Getaran** | `vibration` | Sensor getaran aktif (misalnya kendaraan disenggol saat parkir). |
| **Pergerakan** | `movement` | Kendaraan bergerak saat alat dalam mode jaga/parkir. |
| **Kecepatan rendah** | `lowspeed` | Kecepatan di bawah batas bawah yang diatur di alat. |
| **Kecepatan berlebih** | `overspeed` | Alat sendiri mendeteksi kecepatan berlebih (berbeda dengan peristiwa **Melebihi batas kecepatan** yang dihitung server). |
| **Terjatuh** | `fallDown` | Alat/pengguna terjatuh (umumnya alat pribadi atau motor). |
| **Daya rendah** | `lowPower` | Tegangan catu daya eksternal rendah. |
| **Baterai lemah** | `lowBattery` | Baterai internal alat lemah. |
| **Kerusakan** | `fault` | Alat melaporkan kerusakan/kode kesalahan. |
| **Daya mati** | `powerOff` | Alat dimatikan. |
| **Daya hidup** | `powerOn` | Alat dinyalakan. |
| **Pintu** | `door` | Sensor pintu aktif. |
| **Kunci** | `lock` | Kunci dikunci. |
| **Buka kunci** | `unlock` | Kunci dibuka. |
| **Geofence** | `geofence` | Alarm geofence dari alat (geofence yang tersimpan di alat, bukan di TrackCore). |
| **Masuk geofence** | `geofenceEnter` | Alat mendeteksi masuk geofence internalnya. |
| **Keluar geofence** | `geofenceExit` | Alat mendeteksi keluar geofence internalnya. |
| **Antena GPS terputus** | `gpsAntennaCut` | Antena GPS dilepas atau rusak. |
| **Kecelakaan** | `accident` | Benturan keras / dugaan kecelakaan. |
| **Diderek** | `tow` | Kendaraan berpindah dengan mesin mati (diderek/diangkut). |
| **Diam** | `idle` | Mesin hidup terlalu lama tanpa bergerak (menurut alat). |
| **RPM tinggi** | `highRpm` | Putaran mesin melewati batas. |
| **Akselerasi mendadak** | `hardAcceleration` | Percepatan tajam. Dari alat, atau dihitung server bila `event.behavior.accelerationThreshold` diisi. |
| **Pengereman mendadak** | `hardBraking` | Pengereman tajam. Dari alat, atau dihitung server bila `event.behavior.brakingThreshold` diisi. |
| **Menikung tajam** | `hardCornering` | Belokan tajam. |
| **Pindah lajur** | `laneChange` | Perpindahan lajur (alat dengan kamera/ADAS). |
| **Pengemudi lelah** | `fatigueDriving` | Mengemudi terlalu lama atau tanda kantuk (menurut alat). |
| **Daya terputus** | `powerCut` | Kabel catu daya utama diputus (indikasi sabotase). |
| **Daya pulih** | `powerRestored` | Catu daya utama tersambung kembali. |
| **Gangguan sinyal** | `jamming` | Sinyal GSM/GPS diganggu (*jammer*). |
| **Suhu** | `temperature` | Suhu di luar batas (misalnya box pendingin). |
| **Parkir** | `parking` | Alarm mode parkir dari alat. |
| **Kap mesin** | `bonnet` | Kap mesin dibuka. |
| **Rem kaki** | `footBrake` | Rem kaki diinjak (alat dengan input rem). |
| **Kebocoran bahan bakar** | `fuelLeak` | Kebocoran/penurunan BBM menurut alat. |
| **Sabotase** | `tampering` | Upaya membongkar atau merusak alat. |
| **Pelepasan** | `removing` | Alat dilepas dari tempatnya. |

Bila alat mengirim subjenis yang tidak ada di daftar ini, kunci aslinya tampil apa adanya di kolom **Detail**.

> **Tips:** Untuk mendapat pemberitahuan hanya pada alarm tertentu (misalnya **SOS** dan **Daya terputus**), buat notifikasi berjenis **Alarm** dan pilih subjenisnya pada isian **Jenis alarm** ([Bab 10](10-notifikasi.md)).

## Lihat juga

- [Bab 08 — Aktivitas / event](08-aktivitas-event.md)
- [Bab 10 — Notifikasi](10-notifikasi.md)
- [Lampiran D — Konfigurasi](lampiran-d-konfigurasi.md)
