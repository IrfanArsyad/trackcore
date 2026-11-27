# Bab 22 — Simulator & uji coba tanpa alat

Di bab ini Anda akan belajar menguji TrackCore tanpa alat GPS sungguhan: menjalankan perangkat virtual dengan perintah `trackcore simulate`, mengisi server uji dengan data demo memakai `make seed`, mengirim satu posisi uji dari baris perintah, lalu memeriksa hasilnya di antarmuka. Cara-cara ini berguna untuk pelatihan operator, demo ke pimpinan, mencoba aturan notifikasi atau geofence, dan uji beban sebelum armada nyata dipindahkan.

> **Hak akses:** Bab ini ditujukan untuk **administrator sistem** yang memiliki akses ke server (baris perintah, Docker). Untuk mendaftarkan perangkat virtual di antarmuka Anda memerlukan hak mengubah perangkat (Administrator, Manajer atau Operator tanpa batasan **Baca saja**/**Perangkat baca saja**).

> **Perhatian:** Jalankan simulator sebaiknya di **server uji**, bukan server produksi. Data simulasi tersimpan seperti data sungguhan, dan simulator secara bawaan juga mengirim **alarm** (misalnya SOS dan kecepatan berlebih) yang dapat memicu notifikasi nyata ke Telegram, email atau SMS tim Anda. Bila terpaksa memakai server produksi, gunakan tenant atau grup khusus uji tanpa notifikasi dan matikan alarm dengan `-alarm-prob 0`.

## Gambaran simulator

`trackcore simulate` adalah perintah bawaan program TrackCore yang berpura-pura menjadi sejumlah alat GPS. Setiap perangkat virtual:

- terhubung ke port protokol server seperti alat sungguhan (GT06 lewat TCP, Teltonika lewat TCP atau UDP, OsmAnd/Traccar Client lewat HTTP),
- melakukan login dengan IMEI-nya, lalu mengirim posisi secara berkala,
- berkendara memutari rute melingkar berjari-jari sekitar 3 km di sekitar BSD City, Tangerang Selatan (atau rute Anda sendiri), dengan kecepatan 20–60 km/j,
- sesekali berhenti dengan mesin mati, membawa data sensor (baterai, daya, bahan bakar, suhu, odometer, sel BTS operator Indonesia) dan kadang alarm,
- menyimpan posisi saat sambungan putus lalu mengirimkannya kembali setelah tersambung (seperti alat nyata yang punya memori).

Simulator mendukung tiga protokol: `gt06`, `teltonika` dan `osmand`. Protokol tersebut harus **aktif** di server (pada instalasi dengan wizard setup ketiganya aktif secara bawaan; lihat [Bab 03](03-perangkat-gps.md#mengaktifkan-protokol-dan-port)).

## Langkah 1 — Menentukan IMEI perangkat virtual

Perangkat virtual diberi IMEI 15 digit dengan pola: awalan `35` (dapat diganti dengan `-id-prefix`), nomor urut 12 digit mulai dari `-id-start` (bawaan 1), dan satu digit pemeriksa (Luhn). Dengan pengaturan bawaan, 10 perangkat pertama memakai IMEI berikut:

| No. | IMEI | No. | IMEI |
|---|---|---|---|
| 1 | 350000000000014 | 6 | 350000000000063 |
| 2 | 350000000000022 | 7 | 350000000000071 |
| 3 | 350000000000030 | 8 | 350000000000089 |
| 4 | 350000000000048 | 9 | 350000000000097 |
| 5 | 350000000000055 | 10 | 350000000000105 |

## Langkah 2 — Mendaftarkan perangkat virtual

Server hanya menerima data dari perangkat yang terdaftar. Cara tercepat adalah **Impor CSV** di halaman **Perangkat** ([Bab 03](03-perangkat-gps.md#impor-dan-ekspor-csv)). Simpan teks berikut sebagai berkas CSV atau tempelkan di kotak **Atau tempel CSV**, klik **Validasi (uji coba)**, lalu **Impor**:

```csv
uniqueId,name,category
350000000000014,Simulasi 01,car
350000000000022,Simulasi 02,truck
350000000000030,Simulasi 03,van
350000000000048,Simulasi 04,motorcycle
350000000000055,Simulasi 05,pickup
350000000000063,Simulasi 06,bus
350000000000071,Simulasi 07,car
350000000000089,Simulasi 08,truck
350000000000097,Simulasi 09,van
350000000000105,Simulasi 10,motorcycle
```

> **Tips:** Buat dulu grup khusus, misalnya "Uji Simulator", lalu masukkan perangkat-perangkat ini ke grup itu. Dengan begitu perangkat uji mudah disaring, ditautkan ke notifikasi uji, dan dihapus setelah selesai.

Alternatif lain (hanya di server uji): administrator sistem mengaktifkan `tracking.registerUnknown` dan `tracking.defaultTenant`, sehingga perangkat virtual otomatis terdaftar saat pertama terhubung (lihat [Bab 03](03-perangkat-gps.md#perangkat-tak-dikenal)).

> **Perhatian:** Tanpa salah satu cara di atas, perangkat virtual akan ditolak, muncul di **Admin → Perangkat tak dikenal**, dan setelah beberapa percobaan dikarantina sementara.

## Langkah 3 — Menjalankan simulator

Perintah dasarnya:

```sh
trackcore simulate -target <alamat-server> [opsi lain]
```

Cara menjalankannya tergantung instalasi Anda:

| Instalasi | Contoh perintah |
|---|---|
| Docker Compose, simulator di dalam kontainer TrackCore | `docker compose exec trackcore trackcore simulate -target 127.0.0.1 -protocols gt06:5023 -devices 10 -interval 5s -duration 15m` |
| Program `trackcore` terpasang di komputer lain | `trackcore simulate -target track.contoh.co.id -protocols gt06:5023 -devices 10 -interval 5s -duration 15m` |
| Dari kode sumber (pengembang) | `go run ./cmd/trackcore simulate -target 127.0.0.1 -devices 10 -interval 5s -duration 15m` |

Contoh di atas menjalankan 10 perangkat GT06 yang masing-masing mengirim posisi setiap 5 detik selama 15 menit. Hentikan kapan saja dengan **Ctrl+C**; simulator mencetak laporan akhir sebelum berhenti.

> **Catatan:** `-target` hanya berisi nama host atau alamat IP, tanpa `http://` dan tanpa port. Port ditentukan per protokol di opsi `-protocols`.

### Opsi yang sering dipakai

| Opsi | Bawaan | Arti |
|---|---|---|
| `-target` | `127.0.0.1` | Alamat server TrackCore (host/IP). |
| `-protocols` | `gt06:5023=1,teltonika:5027=1,osmand:5055=1` | Daftar protokol dengan format `protokol[:port][/transport][=bobot]`. Bobot menentukan porsi perangkat per protokol. |
| `-transport` | (kosong) | Mengganti transport, misalnya `teltonika=udp`. |
| `-devices` | `10` | Jumlah perangkat virtual. |
| `-id-prefix` / `-id-start` | `35` / `1` | Awalan IMEI dan nomor perangkat pertama. |
| `-interval` | `30s` | Jeda pengiriman posisi per perangkat. |
| `-duration` | `0` | Lama simulasi, misalnya `15m` atau `2h`. `0` = berjalan sampai dihentikan. |
| `-ramp` | `50` | Jumlah perangkat yang tersambung per detik saat mulai (`0` = semua sekaligus). |
| `-route` | (rute bawaan BSD City) | Berkas rute sendiri: GeoJSON (LineString/MultiLineString/Feature/FeatureCollection) atau CSV `lat,lon`. Maksimal 8 MiB dan 100.000 titik. |
| `-speed` | `20-60` | Rentang kecepatan jelajah dalam km/j. |
| `-stop-prob` / `-stop-samples` | `0.02` / `10` | Peluang berhenti dengan mesin mati per posisi, dan lamanya berhenti (dalam jumlah posisi). |
| `-sensor-prob` | `1` | Peluang posisi membawa data sensor. |
| `-alarm-prob` | `0.005` | Peluang alarm per posisi (SOS, kecepatan berlebih, daya terputus, getaran, baterai lemah, masuk/keluar geofence). Isi `0` untuk mematikan alarm. |
| `-seed` | `1` | Angka acak awal; nilai sama menghasilkan perjalanan yang sama. |
| `-report` / `-json` | `10s` / `false` | Jeda laporan kemajuan, dan format laporan (teks atau JSON). |

Opsi lanjutan untuk uji ketahanan: `-offline-buffer` dan `-batch` (posisi yang disimpan saat putus lalu dikirim berkelompok), `-reconnect-storm` (semua perangkat diputus dan tersambung ulang bersamaan pada menit tertentu), `-malformed` (sengaja mengirim paket rusak), `-fragment`/`-fragment-max` (memecah paket TCP menjadi potongan kecil), `-heartbeat`, `-ack-timeout` dan `-dial-timeout`. Daftar lengkap tampil dengan `trackcore simulate -h`.

### Contoh skenario

**Demo singkat 5 kendaraan GT06, tanpa alarm:**

```sh
trackcore simulate -target 127.0.0.1 -protocols gt06:5023 -devices 5 -interval 5s -alarm-prob 0 -duration 30m
```

**Campuran protokol seperti armada sungguhan** (GT06, Teltonika TCP, Teltonika UDP dan Traccar Client dengan perbandingan 4:3:1:2):

```sh
trackcore simulate -target 127.0.0.1 -protocols gt06:5023=4,teltonika:5027=3,teltonika:5027/udp=1,osmand:5055=2 -devices 100 -interval 30s
```

Pada skenario campuran, IMEI tetap mengikuti pola di Langkah 1; protokol tiap perangkat dibagi otomatis menurut bobot. Daftarkan semua IMEI-nya, dan protokol yang dipakai akan tercatat sendiri pada perangkat.

**Rute sendiri**, misalnya rute pengiriman Serpong–Pamulang yang digambar di aplikasi peta lalu diekspor sebagai GeoJSON:

```sh
trackcore simulate -target 127.0.0.1 -protocols gt06:5023 -devices 3 -interval 10s -route rute-serpong-pamulang.geojson
```

> **Catatan:** Berkas rute dibaca oleh program simulator. Bila simulator berjalan di dalam kontainer, berkas harus berada di dalam kontainer (misalnya di volume data).

### Membaca laporan simulator

Setiap 10 detik (atur dengan `-report`) simulator mencetak satu baris laporan, misalnya:

```text
t=60.0s devices=10 conns=10 peak=10 reconnects=0 samples=120 (2.0/s) acks=120/120 timeouts=0 malformed=0 buffered=0 p50=4.1ms p95=9.8ms p99=12.0ms protocols=[gt06:120/120] errors=[]
```

| Bagian | Arti |
|---|---|
| `t` | Waktu berjalan sejak mulai. |
| `devices` / `conns` / `peak` | Jumlah perangkat, sambungan aktif, dan sambungan terbanyak. |
| `reconnects` | Berapa kali perangkat tersambung ulang. |
| `samples` | Jumlah posisi terkirim (dan rata-rata per detik). |
| `acks=x/y` | Jawaban (ACK) dari server dibanding yang diharapkan. Server TrackCore mengirim ACK setelah posisi tersimpan, sehingga `x` sama dengan `y` berarti semua posisi diterima. |
| `timeouts` | ACK yang tidak datang tepat waktu. |
| `buffered` | Posisi yang sedang ditahan karena sambungan putus. |
| `p50` / `p95` / `p99` | Waktu tunggu ACK (median, 95 %, 99 %). |
| `protocols` | Posisi terkirim/ter-ACK per protokol. |
| `errors` | Jenis dan jumlah galat, misalnya sambungan ditolak. |

Bila `acks` tetap 0 dan sambungan terus diulang, perangkat kemungkinan belum terdaftar atau protokolnya belum aktif (lihat bagian pemecahan masalah di bawah).

## Langkah 4 — Memeriksa hasil di antarmuka

1. **Perangkat** — perangkat "Simulasi 01" dan seterusnya berstatus **Online**, kolom **Pembaruan terakhir** berisi beberapa detik yang lalu.
2. **Tampilan armada** — kendaraan bergerak memutari area BSD City; ikon berputar sesuai arah ([Bab 04](04-tampilan-armada.md)).
3. **Aktivitas** — muncul peristiwa seperti **Perangkat online**, **Mesin hidup**/**Mesin mati**, **Perangkat bergerak**/**Perangkat berhenti**, dan alarm bila tidak dimatikan ([Bab 08](08-aktivitas-event.md)).
4. **Putar ulang** dan **Perjalanan & berhenti** — setelah beberapa menit, jejak dan perjalanan simulasi dapat diputar ulang ([Bab 06](06-riwayat-putar-ulang.md), [Bab 07](07-perjalanan-berhenti.md)).
5. **Admin → Koneksi** (Administrator server) — sesi perangkat virtual tampil per protokol, dengan alamat remote dan waktu terakhir terlihat ([Bab 19](19-administrasi-server.md)).

> **Tips:** Untuk mencoba notifikasi geofence, buat geofence di sekitar BSD City ([Bab 09](09-geofence-poi.md)), tautkan ke grup "Uji Simulator", lalu buat notifikasi **Masuk geofence** dengan saluran web saja ([Bab 10](10-notifikasi.md)).

Setelah selesai, hentikan simulator. Perangkat akan menjadi **Offline** setelah batas waktu offline (bawaan 10 menit). Hapus perangkat dan grup uji bila tidak dipakai lagi.

## Data demo dengan `make seed` (lingkungan pengembangan)

Untuk server uji yang dijalankan dari kode sumber, tersedia skrip pengisi data demo. Skrip ini dipakai untuk membuat semua gambar di manual ini.

```sh
TRACKCORE_SEED_ADMIN_PASSWORD='kata-sandi-minimal-10-karakter' make seed
```

Yang dilakukan skrip:

- Bila server belum disiapkan, skrip melakukan setup awal (memerlukan variabel `TRACKCORE_SETUP_TOKEN`, lihat [Bab 01](01-instalasi.md)): membuat tenant **Demo Fleet Tangerang Selatan** dan administrator `admin@demo.trackcore.local` dengan kata sandi dari `TRACKCORE_SEED_ADMIN_PASSWORD`. Bila server sudah disiapkan, skrip masuk dengan akun tersebut (email dapat diganti lewat `-email` atau `TRACKCORE_SEED_ADMIN_EMAIL`).
- Membuat grup **Tangerang Selatan** dengan subgrup **Logistics** dan **Field Service**.
- Membuat enam perangkat GT06: Truck BSD 01, Van Serpong 02, Car Bintaro 03, Motor Pamulang 04, Pickup Ciputat 05 dan Bus Pondok Aren 06 (IMEI 990000000000011 sampai 990000000000060).
- Mengirim riwayat posisi sintetis 24 jam terakhir untuk setiap perangkat melalui protokol GT06 ke `127.0.0.1:5023`, sehingga data melewati jalur penerimaan yang sama dengan alat sungguhan.

Skrip aman diulang: grup dan perangkat yang sudah ada dipakai lagi, posisi baru ditambahkan. Opsi yang tersedia (bila menjalankan `go run ./scripts/seed` langsung): `-hours` (1–744 jam riwayat, bawaan 24), `-seed` (angka acak), `-pace` (jeda antarpaket), `-positions=false` (hanya akun, grup dan perangkat), dan `-csv` (mencetak posisi sebagai CSV tanpa mengirim ke server).

> **Perhatian:** `make seed` memerlukan perangkat lunak Go dan kode sumber TrackCore, protokol GT06 aktif di port 5023, dan server di `http://127.0.0.1:8082`. Skrip ini untuk lingkungan pengembangan dan demo, bukan untuk server produksi.

> **Catatan:** Riwayat demo berakhir saat skrip dijalankan. Karena itu perangkat demo tampil **Offline** keesokan harinya; itu normal.

## Uji cepat satu posisi lewat HTTP

Tanpa simulator pun Anda dapat mengirim satu posisi uji, meniru Traccar Client, dengan `curl` dari komputer mana saja yang dapat menjangkau port 5055:

```sh
curl "http://track.contoh.co.id:5055/?id=350000000000014&lat=-6.3015&lon=106.6527&speed=20"
```

- `id` adalah pengenal perangkat yang sudah terdaftar.
- `lat`/`lon` adalah koordinat (contoh di atas: area BSD).
- `speed` secara bawaan dibaca dalam **knot** (20 knot ≈ 37 km/j).
- Tanpa parameter `timestamp`, waktu posisi diisi waktu server saat diterima.

Bila berhasil, server menjawab kode HTTP 200 dan posisi langsung tampil di peta. Jawaban 400 berarti pengenal belum terdaftar, perangkat nonaktif, atau permintaan tidak valid.

## Menguji paket mentah tanpa menyimpan data

Administrator server dapat menempelkan paket mentah (dalam bentuk heksadesimal) dari alat sungguhan di bagian **Putar ulang paket** pada halaman **Admin → Inspeksi paket**, memilih protokolnya, lalu mengklik **Dekode**. Server menguraikan paket secara terisolasi: tidak ada yang disimpan dan status perangkat tidak berubah. Fitur ini membantu memeriksa apakah sebuah alat dipahami oleh protokol tertentu sebelum alat itu dipasang. Lihat [Bab 19](19-administrasi-server.md).

## Pemecahan masalah simulator

| Gejala | Penyebab dan solusi |
|---|---|
| `errors` berisi galat sambungan, `conns=0` | Port protokol tidak terjangkau: protokol belum aktif, port salah di `-protocols`, firewall, atau `-target` salah. |
| Tersambung tetapi `acks` 0 dan perangkat sering tersambung ulang | IMEI belum terdaftar. Periksa **Admin → Perangkat tak dikenal**, lalu daftarkan perangkat (Langkah 2). |
| Simulator langsung berhenti dengan pesan galat opsi | Format opsi salah, misalnya `-speed` harus `min-max`, atau protokol di `-protocols` tidak didukung simulator (hanya `gt06`, `teltonika`, `osmand`). |
| Perangkat Online tetapi tidak tampil untuk pengguna tertentu | Perangkat belum ditautkan ke pengguna tersebut ([Bab 18](18-pengguna-izin-tenant.md)). |
| Notifikasi tak terduga terkirim ke tim | Alarm simulasi. Gunakan `-alarm-prob 0` dan pisahkan perangkat uji dari notifikasi produksi. |

## Catatan tentang uji beban

Simulator yang sama dipakai tim pengembang untuk mengukur kapasitas TrackCore: 100 sampai 10.000 perangkat virtual dengan interval 30 detik, campuran GT06 TCP, Teltonika TCP/UDP dan OsmAnd HTTP (perbandingan 4:3:1:2), sebagian kecil paket rusak dan terpecah, serta pemutusan serentak semua perangkat di tengah uji. Pada server uji laboratorium, target latensi (posisi tampil di layar kurang dari 1 detik untuk 95 % data) tercapai untuk 100, 1.000 dan 5.000 perangkat, tetapi belum untuk 10.000 perangkat. Hasil ini bukan jaminan kapasitas; lakukan uji serupa di perangkat keras Anda sendiri sebelum memindahkan armada besar ([Bab 21](21-operasional.md)).

> **Perhatian:** Uji beban dengan ribuan perangkat sebaiknya dijalankan dari komputer terpisah, bukan dari server TrackCore itu sendiri, dan tidak pada server produksi.

## Ringkasan

- `trackcore simulate` menjalankan perangkat GPS virtual (GT06, Teltonika, OsmAnd) yang berkendara di sekitar BSD City.
- Daftarkan dulu IMEI virtual (`35…`, lihat tabel) lewat **Impor CSV**, atau aktifkan pendaftaran otomatis di server uji.
- Atur jumlah, interval, lama, rute dan alarm dengan opsi; matikan alarm dengan `-alarm-prob 0` agar tidak memicu notifikasi.
- Periksa hasilnya di **Perangkat**, **Tampilan armada**, **Aktivitas**, **Putar ulang** dan **Admin → Koneksi**.
- `make seed` mengisi server pengembangan dengan tenant, grup, enam perangkat dan riwayat 24 jam.

## Lihat juga

- [Bab 03 — Menghubungkan perangkat GPS](03-perangkat-gps.md)
- [Bab 19 — Administrasi server](19-administrasi-server.md)
- [Bab 21 — Operasional](21-operasional.md)
- [Lampiran A — Daftar protokol & port lengkap](lampiran-a-protokol.md)
