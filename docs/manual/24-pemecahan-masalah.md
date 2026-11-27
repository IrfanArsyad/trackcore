# Bab 24 — Pemecahan masalah & FAQ

Bab ini mengumpulkan masalah yang paling sering ditemui beserta langkah pemeriksaannya. Mulailah dari gejala yang paling mirip dengan kondisi Anda. Banyak pemeriksaan di bagian perangkat memerlukan menu **Admin** (Administrator server); bila Anda bukan administrator, kumpulkan informasinya (nama perangkat, pengenal/IMEI, waktu kejadian, **ID permintaan** dari pesan kesalahan) lalu teruskan ke administrator.

> **Tips:** Hampir setiap pesan kesalahan di TrackCore mencantumkan **ID permintaan** (misalnya "ID permintaan: 70722793f0d5…"). Sertakan ID ini saat melapor ke administrator: dengan ID tersebut administrator dapat menemukan kejadian yang sama di log server.

## A. Perangkat GPS

### Perangkat baru tidak pernah muncul di peta

Periksa berurutan:

1. **Pengenal cocok?** Buka **Perangkat**, cek isian **Pengenal (IMEI)** sama persis dengan pengenal yang dikirim alat (biasanya IMEI 15 digit; sebagian alat memakai nomor seri atau ID lain). Spasi atau digit kurang membuat data ditolak.
2. **Alat sampai ke server?** Administrator membuka **Admin → Perangkat tak dikenal**. Bila pengenal alat muncul di sana, alat sudah terhubung tetapi pengenalnya belum terdaftar atau berbeda — daftarkan atau perbaiki isian perangkat ([Bab 19](19-administrasi-server.md)).
3. **Koneksi terbuka?** **Admin → Koneksi** menampilkan sambungan alat yang aktif per protokol. Bila tidak ada sambungan dari alat tersebut, masalahnya di jaringan atau konfigurasi alat.
4. **Protokol dan port benar?** Pastikan protokol alat aktif di **Admin → Protokol & port**, dan alat dikonfigurasi ke port yang sama (misalnya GT06 ke port 5023/TCP, Teltonika 5027, Traccar Client/OsmAnd 5055). Daftar lengkap di [Lampiran A](lampiran-a-protokol.md).
5. **Port dibuka di server?** Port perangkat harus dipublikasikan di `compose.yaml` **dengan jenis yang benar** (TCP dan/atau UDP) dan diizinkan di firewall server maupun firewall penyedia cloud ([Bab 01](01-instalasi.md)).
6. **Alat online di jaringan seluler?** Periksa kartu SIM (pulsa/kuota data aktif), pengaturan APN operator, dan alamat IP/domain server di alat. Kirim SMS status ke alat sesuai petunjuk pabrik bila tersedia.
7. **Data mentah**: administrator dapat melihat paket yang diterima di **Admin → Inspeksi paket** dan menguji ulang dengan replay paket untuk memastikan data dapat diurai.

> **Catatan:** Protokol di TrackCore sudah diuji dengan contoh data resmi dari proyek Traccar, tetapi belum dengan alat fisik. Bila alat terhubung (terlihat di **Koneksi**/**Inspeksi paket**) namun posisinya tidak tersimpan, kirimkan contoh paket dari **Inspeksi paket** ke tim teknis.

### Kendaraan berstatus Offline padahal sedang jalan

- Status **Offline** berarti server tidak menerima data selama batas waktu (`tracking.offlineTimeout`, bawaan 10 menit). Periksa **Pembaruan terakhir** di kartu detail.
- Penyebab umum: sinyal seluler hilang (basement, daerah blank spot), kuota SIM habis, alat dalam mode hemat daya dengan interval kirim panjang, atau aki kendaraan dicabut.
- Bila interval kirim alat lebih lama dari 10 menit (misalnya saat parkir), alat akan tampil **Offline** di antara pengiriman. Administrator dapat menaikkan `tracking.offlineTimeout`, atau interval alat dipersingkat.
- Bila **banyak** kendaraan sekaligus menjadi Offline, curigai server atau jaringan server: cek **Admin → Statistik & kesehatan** dan halaman `/readyz` ([Bab 21](21-operasional.md)).

### Status gerak "Data lama"

Kendaraan yang **Offline**, atau yang posisi terakhirnya lebih tua dari `tracking.offlineTimeout`, tidak lagi ditampilkan **Bergerak**: status geraknya menjadi **Data lama** dan kecepatan saat itu tampil sebagai **Kecepatan terakhir** di kartu detail. Perhatikan **Pembaruan terakhir** untuk mengetahui kapan data terakhir diterima ([Bab 04](04-tampilan-armada.md)).

### Posisi melompat jauh atau berada di laut

- Fix GPS tidak valid (alat baru menyala, di dalam gedung). Server dapat menyaring posisi tidak valid, nol, duplikat atau melompat (pengaturan `filter.*`, [Lampiran D](lampiran-d-konfigurasi.md)).
- Posisi di belahan bumi yang salah (misalnya muncul di utara khatulistiwa): sebagian alat salah melaporkan tanda lintang/bujur. Administrator dapat memaksa belahan bumi dengan `tracking.latitudeHemisphere: S` dan `tracking.longitudeHemisphere: E`.

### Waktu posisi salah

- **Selisih tepat 7 jam**: periksa **Zona waktu** di **Pengaturan → Akun** ([Bab 02](02-akun-preferensi.md)). Server menyimpan semua waktu dalam UTC dan menampilkannya sesuai zona waktu Anda (WIB = Asia/Jakarta).
- **Tanggal jauh di masa depan**: posisi lebih dari 24 jam di depan waktu server ditolak (`filter.future`). Atur jam/tanggal alat, atau pastikan alat memakai waktu GPS.
- Pastikan jam server tersinkron (NTP), terutama di jaringan tertutup ([Bab 21](21-operasional.md)).

### Alamat selalu "Alamat tidak tersedia"

Pencarian alamat (*geocoder*) **nonaktif secara bawaan** (`geocoder.enabled: false`). Administrator dapat mengaktifkannya dengan penyedia seperti Nominatim (termasuk server Nominatim sendiri). Tanpa geocoder, koordinat tetap tersedia dan semua fitur lain berjalan.

## B. Peta

### Peta kosong (abu-abu/putih) tetapi kendaraan tampil

Ubin peta tidak dapat diambil. Kemungkinan:

- Komputer Anda atau server tidak terhubung ke internet, atau proxy kantor memblokir penyedia peta (OpenStreetMap, OpenFreeMap, Esri, OpenTopoMap). Coba gaya peta lain melalui **Lapisan peta** ([Bab 05](05-gaya-peta-ikon.md)).
- Penyedia peta publik sedang membatasi akses. Untuk produksi, gunakan server ubin sendiri.
- Di jaringan tertutup, pastikan administrator sudah mengganti `map.basemaps` ke server ubin lokal.

### Pesan "Peta tidak dapat ditampilkan karena WebGL tidak tersedia di peramban ini."

Peta TrackCore memerlukan WebGL (akselerasi grafis). Perbarui peramban, aktifkan akselerasi perangkat keras di pengaturan peramban, atau coba peramban lain (Chrome/Edge/Firefox terbaru). Pada beberapa komputer kantor, kebijakan TI mematikan WebGL.

### Pesan "Gaya peta ini tidak dapat dimuat; kembali ke gaya sebelumnya."

Gaya peta yang dipilih gagal dimuat (penyedia tidak terjangkau atau URL salah). Pilih gaya lain; bila terus terjadi pada gaya tambahan dari administrator, laporkan agar URL-nya diperiksa.

### Pesan "Konfigurasi peta gagal dimuat; menggunakan peta bawaan."

Aplikasi tidak dapat membaca konfigurasi peta dari server dan memakai OpenStreetMap abu-abu. Muat ulang halaman; bila berulang, hubungi administrator.

## C. Masuk dan akun

### "Email atau kata sandi salah" padahal yakin benar

Pesan yang sama sengaja dipakai juga bila akun **Nonaktif**, **Akun kedaluwarsa**, atau tenant ditangguhkan (demi keamanan, server tidak memberi tahu alasan sebenarnya). Minta administrator memeriksa status akun Anda di **Pengaturan → Pengguna** ([Bab 18](18-pengguna-izin-tenant.md)). Bila terlalu sering gagal, tunggu beberapa saat sebelum mencoba lagi.

### Lupa kata sandi

Klik tautan lupa kata sandi di halaman masuk dan masukkan email; tautan pengaturan ulang dikirim lewat email (memerlukan email server yang sudah dikonfigurasi). Lihat [Bab 02](02-akun-preferensi.md).

### Ponsel autentikator (2FA) hilang

Minta Administrator (atau Manajer Anda) membuka **Pengaturan → Pengguna**, lalu pada baris akun Anda memilih **Atur ulang autentikasi dua faktor**. Setelah itu Anda dapat masuk dengan kata sandi dan menyiapkan 2FA kembali dengan ponsel baru ([Bab 02](02-akun-preferensi.md), [Bab 18](18-pengguna-izin-tenant.md)). Bila server mewajibkan 2FA, Anda langsung diarahkan ke halaman **Siapkan autentikasi dua faktor** setelah masuk. Simpan kunci rahasia 2FA di tempat aman saat mengaktifkannya.

### "Sesi Anda telah berakhir. Silakan masuk kembali."

Sesi habis masa berlakunya, dicabut dari halaman **Sesi aktif**, atau kata sandi/2FA/peran Anda baru diubah (semua sesi lama otomatis dicabut). Masuk kembali.

### "Akses ditolak" atau menu tidak terlihat

Peran atau batasan akun Anda tidak mengizinkan halaman tersebut (lihat tabel hak akses di [Bab 00](00-pendahuluan.md#peran-pengguna-dan-hak-akses)). Minta administrator menyesuaikan peran atau tautan izin.

### Kendaraan tertentu tidak terlihat oleh seorang pengguna

Pengguna hanya melihat perangkat yang ditautkan kepadanya, langsung atau melalui grup. Administrator menautkannya di **Pengaturan → Izin** ([Bab 18](18-pengguna-izin-tenant.md)).

### Manajer tidak bisa membuat pengguna: "Kuota akun Anda telah tercapai."

Jumlah pengguna yang sudah dibuat manajer tersebut telah mencapai **Batas pengguna**-nya (bawaan `-1` = tanpa batas; administrator mungkin mengisinya dengan angka tertentu atau `0`). Administrator menaikkan **Batas pengguna** di data pengguna manajer ([Bab 18](18-pengguna-izin-tenant.md)).

## D. Data, riwayat dan laporan

### Riwayat atau perjalanan kosong

- Periksa rentang waktu dan zona waktu.
- Riwayat dibatasi maksimal **31 hari** per permintaan (`tracking.maxQueryRange`); pesan kesalahan muncul bila rentang lebih panjang.
- Posisi lama dihapus otomatis setelah masa retensi (bawaan **30 hari**, `tracking.retentionDays`). Data sebelum itu tidak dapat ditampilkan lagi ([Bab 21](21-operasional.md)).
- Perjalanan yang sangat pendek tidak dihitung: bawaan minimal **200 m** dan **3 menit** ([Bab 07](07-perjalanan-berhenti.md)).

### Laporan gagal, terlalu besar, atau unduhan rusak

- Rentang laporan maksimal **93 hari** (`reports.maxRange`).
- Laporan langsung dibatasi **20.000 baris** (`reports.syncRowLimit`). Untuk laporan lebih besar gunakan **Jalankan di latar belakang** lalu unduh dari **Tugas latar belakang** ([Bab 15](15-laporan.md)).
- Bila unduhan CSV/XLSX atau ekspor riwayat melewati batas, aplikasi menampilkan pesan kesalahan di pojok layar dan tidak ada berkas yang diunduh. Persempit rentang waktu atau jumlah perangkat, atau jalankan laporan di latar belakang.

### Jarak tempuh atau odometer tidak sesuai

Odometer dan jam mesin dapat dikoreksi per perangkat lewat menu odometer & jam mesin di halaman **Perangkat** ([Bab 03](03-perangkat-gps.md)). Perhitungan perjalanan dapat diulang oleh administrator dengan **Hitung ulang** ([Bab 07](07-perjalanan-berhenti.md)).

## E. Notifikasi

### Notifikasi tidak masuk

1. **Aturan berlaku untuk kendaraan itu?** Aturan notifikasi berlaku untuk semua perangkat bila opsi "semua perangkat" dinyalakan; bila tidak, aturan harus ditautkan ke perangkat atau grupnya ([Bab 10](10-notifikasi.md)).
2. **Kalender** — bila aturan memakai kalender, notifikasi hanya terkirim di jam aktif kalender.
3. **Kanal tersedia?** Kanal email, Telegram, SMS dan lainnya baru bisa dipakai setelah dikonfigurasi administrator. Kanal yang belum dikonfigurasi ditolak saat menyimpan aturan. Rahasia kanal (misalnya `TRACKCORE_SMTP_PASSWORD` atau `TRACKCORE_TELEGRAM_TOKEN`) cukup diisi di `.env` lalu `docker compose up -d`, tetapi pengaturan kanal lainnya (misalnya `notifications.smtp.host` dan pengirim) tetap harus ada di `config.yaml` ([Lampiran D](lampiran-d-konfigurasi.md#variabel-rahasia-standar)).
4. **Riwayat pengiriman** di halaman notifikasi menunjukkan apakah pesan terkirim, gagal, atau sedang dicoba ulang beserta alasannya.
5. **Perangkat online/offline**: peristiwa **Perangkat online**/**Perangkat offline** hanya dibuat bila administrator menyalakan `events.statusEnable` (bawaan mati). Tanpa itu, aturan notifikasi untuk jenis tersebut tidak akan pernah terpicu ([Bab 08](08-aktivitas-event.md)).
6. **Notifikasi web** hanya diterima selama TrackCore terbuka di peramban: tampil sebagai pesan singkat di pojok layar dan tersimpan di daftar **lonceng notifikasi** di header (per tab peramban, hilang bila tab ditutup). Untuk peringatan saat aplikasi tertutup, gunakan push, email atau Telegram ([Bab 10](10-notifikasi.md)).

### Uji kirim berhasil tetapi peristiwa nyata tidak memicu notifikasi

Periksa di halaman **Aktivitas** apakah peristiwanya memang tercatat. Bila tidak tercatat, masalahnya di deteksi peristiwa (misalnya geofence tidak ditautkan ke perangkat, batas kecepatan belum diatur), bukan di notifikasi.

## F. Perintah

| Gejala | Penyebab dan solusi |
|---|---|
| Tombol **Perintah** tidak aktif: **Akun Anda tidak dapat mengirim perintah.** | Akun **Pemirsa**, **Baca saja** atau **Batasi perintah**. Akun **Batasi perintah** masih dapat mengirim perintah tersimpan yang ditautkan ke perangkat ([Bab 11](11-perintah.md)); selebihnya minta administrator. |
| Jenis perintah yang diinginkan tidak ada | Protokol alat tidak mendukung jenis itu. Lihat daftar perintah per protokol di [Lampiran A](lampiran-a-protokol.md), atau gunakan perintah kustom bila didukung. |
| Perintah tersimpan tidak muncul di dialog | Perintah tersimpan hanya tampil untuk perangkat yang ditautkan dengannya ([Bab 11](11-perintah.md)). |
| Perintah berisiko menunggu persetujuan | Perintah berisiko (misalnya mematikan mesin) memerlukan persetujuan administrator **lain**; Anda tidak dapat menyetujui perintah sendiri. |
| Ditolak karena kondisi tidak aman | Server menolak perintah berisiko bila kondisi kendaraan tidak aman, misalnya sedang melaju. Alasannya ditampilkan di dialog. Tunggu kendaraan berhenti. |
| Status tertahan di antrean | Perangkat sedang offline; perintah dikirim saat alat tersambung kembali, atau kedaluwarsa setelah batas waktu. |
| Perintah SMS ditolak | Kanal SMS belum dikonfigurasi, atau nomor telepon perangkat belum diisi. |

## G. Lain-lain

### Halaman terasa lambat

- Kurangi jumlah kendaraan yang tampil dengan filter atau grup.
- Rentang riwayat yang panjang dengan interval kirim pendek menghasilkan sangat banyak titik; persempit rentang waktu.
- Untuk armada besar, lihat catatan kapasitas di [Bab 21](21-operasional.md): target latensi tercapai sampai 5.000 perangkat di server uji, belum untuk 10.000.

### Pesan "Anda sedang offline. Perubahan tidak dapat disimpan hingga koneksi kembali."

Peramban kehilangan koneksi internet. Data yang tampil adalah data terakhir; tunggu koneksi pulih sebelum menyimpan perubahan.

### Pesan "Token sesi kedaluwarsa. Muat ulang halaman lalu coba lagi."

Token keamanan formulir sudah tidak berlaku (misalnya halaman dibiarkan terbuka lama). Muat ulang halaman, lalu ulangi perubahan.

### Pesan berbahasa Inggris di antarmuka berbahasa Indonesia

Hampir semua teks sudah berbahasa Indonesia, tetapi beberapa masih berbahasa Inggris: pesan kesalahan per baris di laporan impor CSV perangkat, catatan teknis protokol di dialog ubah protokol, dan nama teknis beberapa tugas latar belakang di **Admin → Tugas & outbox**. Artinya tetap sama; sertakan teks aslinya beserta **ID permintaan** saat melapor.

## FAQ singkat

**Apakah alat GPS yang dulu terhubung ke Traccar bisa langsung dipakai?**
Umumnya ya: arahkan alat ke alamat dan port server TrackCore yang sama dengan port Traccar (port bawaan setiap protokol sama dengan Traccar). Data lama dapat diimpor dari basis data Traccar ([Bab 20](20-migrasi-traccar.md)).

**Apakah bisa dipakai tanpa internet?**
Bisa. TrackCore hanya membutuhkan PostgreSQL/PostGIS. Siapkan server ubin peta lokal dan matikan layanan luar yang tidak tersedia ([Bab 05](05-gaya-peta-ikon.md), [Bab 21](21-operasional.md)).

**Bisakah pelanggan melihat posisi kiriman tanpa akun?**
Ya, dengan tautan berbagi lokasi yang kedaluwarsa otomatis dan dapat dicabut ([Bab 17](17-berbagi-penerusan-media.md)).

**Bagaimana menguji tanpa alat GPS?**
Gunakan simulator `trackcore simulate` atau aplikasi Traccar Client di ponsel ([Bab 22](22-simulator.md), [Bab 03](03-perangkat-gps.md)).

**Berapa lama data disimpan?**
Posisi bawaan 30 hari; jenis data lain memiliki masa retensi sendiri. Administrator dapat mengubahnya ([Bab 21](21-operasional.md)).

**Apakah HP pengemudi bisa dijadikan pelacak?**
Bisa, dengan aplikasi Traccar Client atau OsmAnd yang mengirim ke port protokol `osmand` (bawaan 5055) ([Bab 03](03-perangkat-gps.md)).

## Lihat juga

- [Bab 19 — Administrasi server](19-administrasi-server.md)
- [Bab 21 — Operasional](21-operasional.md)
- [Lampiran A — Daftar protokol & port](lampiran-a-protokol.md)
- [Lampiran D — Referensi konfigurasi](lampiran-d-konfigurasi.md)
