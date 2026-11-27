# Bab 10 — Notifikasi

Di bab ini Anda akan belajar membuat **aturan notifikasi** agar tim langsung diberi tahu saat terjadi peristiwa penting (misalnya alarm SOS, kendaraan masuk geofence "BSD Office", atau kecepatan berlebih), memilih **kanal** pengiriman (web, email, Telegram, SMS, webhook, dan lainnya), mengaktifkan **push peramban**, menyesuaikan **templat** pesan dalam Bahasa Indonesia dan English, mengirim **notifikasi uji**, serta membaca **riwayat pengiriman**.

## Konsep dasar

Notifikasi di TrackCore bekerja dalam tiga langkah:

1. Alat GPS mengirim data, lalu server mendeteksi **peristiwa** (*event*), misalnya **Masuk geofence** atau **Alarm** (daftar lengkap di [Lampiran B](lampiran-b-event-alarm.md); peristiwa juga tampil di halaman **Aktivitas**, lihat [Bab 08](08-aktivitas-event.md)).
2. Server mencari **aturan notifikasi** yang cocok: jenis peristiwanya sama, dan perangkatnya termasuk dalam cakupan aturan.
3. Untuk setiap aturan yang cocok, pesan dikirim melalui **kanal** yang dipilih kepada **penerima** yang berhak.

Siapa penerimanya? Pengguna yang (a) **ditautkan ke aturan notifikasi** tersebut **dan** (b) **dapat melihat perangkat** yang memicu peristiwa. Pembuat aturan otomatis tertaut ke aturannya. Pengguna lain dapat ditautkan oleh Manajer/Administrator melalui **Pengaturan → Pengguna** → menu baris → **Koneksi** → tab **Notifikasi** (lihat [Bab 18](18-pengguna-izin-tenant.md)). Pengguna yang dinonaktifkan tidak menerima notifikasi.

> **Catatan:** Peristiwa yang terjadi **lebih dari 15 menit** sebelum diproses server tidak dikirimkan sebagai notifikasi (misalnya data lama yang baru terkirim setelah alat lama tidak mendapat sinyal). Peristiwanya tetap tercatat di **Aktivitas** dan laporan.

## Halaman Notifikasi

Buka **Pengaturan → Notifikasi**. Halaman ini memiliki tiga tab:

| Tab | Isi |
|---|---|
| **Aturan** | Daftar aturan notifikasi, tombol **Notifikasi baru**, dan kartu **Notifikasi push peramban**. |
| **Templat** | Penyunting templat pesan per jenis peristiwa dan bahasa. |
| **Pengiriman** | Riwayat setiap pesan yang dikirim, gagal, atau masih dalam antrean. |

Di kanan atas tersedia tombol **Kirim uji** dan **Notifikasi baru**.

![Halaman Notifikasi, tab Aturan](img/10-notifikasi.png)

*Gambar 10.1 — Menu **Pengaturan** di kiri (**Notifikasi** terpilih), tab **Aturan** dengan kolom **Cari**, daftar aturan (kolom **Jenis peristiwa**, **Deskripsi**, **Kanal**, **Semua perangkat**), dan kartu **Notifikasi push peramban** di bawahnya. Tombol **Kirim uji** dan **Notifikasi baru** ada di kanan atas, di samping ikon lonceng.*

Gambar memuat dua contoh aturan: "Contoh Manual – Alarm SOS" (jenis **Alarm**, kanal **Web**, **Semua perangkat** = Ya) dan "Contoh Manual – Keluar area" (jenis **Keluar geofence**, kanal **Web**, **Semua perangkat** = Tidak, jadi hanya berlaku untuk perangkat/grup yang ditautkan). Kartu push pada gambar menampilkan keterangan bahwa notifikasi diblokir di peramban yang dipakai untuk mengambil gambar.

> **Hak akses:** Semua peran dapat membuka halaman ini. Membuat, mengubah, menghapus aturan dan mengirim uji: Administrator, Manajer, Operator (bukan akun **Baca saja**). Mengubah **templat**: hanya **Administrator** tenant atau **Administrator server**.

## Membuat aturan notifikasi

### Langkah-langkah: membuat aturan notifikasi

1. Buka **Pengaturan → Notifikasi**, tab **Aturan**, lalu klik **Notifikasi baru** (atau dari mana saja: tombol **Tambah** di header → **Notifikasi**).
2. Pilih **Jenis peristiwa**, misalnya **Masuk geofence** atau **Alarm**.
3. Isi **Deskripsi** agar aturan mudah dikenali, misalnya "SOS armada Pamulang".
4. Centang satu atau lebih **Kanal** (lihat tabel kanal di bawah). **Web** sudah tercentang secara bawaan.
5. Isian tambahan muncul sesuai pilihan Anda:
   - Jenis **Alarm**: pilih minimal satu **Jenis alarm** (misalnya **SOS**, **Kecepatan berlebih**, **Daya terputus**).
   - Jenis geofence (**Masuk geofence**, **Keluar geofence**, **Berdiam di geofence**, **Melintasi geofence**): opsional **Hanya geofence ini**. Kosongkan untuk semua geofence.
   - Kanal **Webhook**: **URL webhook** (wajib) dan **Rahasia penandatanganan webhook** (opsional).
   - Kanal **Perintah perangkat**: **Perintah tersimpan yang dikirim**.
6. Tentukan cakupan perangkat:
   - Aktifkan **Semua perangkat** agar aturan berlaku untuk setiap perangkat yang dapat Anda lihat, **atau**
   - biarkan nonaktif, lalu setelah menyimpan tautkan aturan ke perangkat atau grup tertentu (lihat langkah berikutnya).
7. Opsional: pilih **Kalender** agar notifikasi hanya dikirim pada jadwal tertentu, misalnya hanya di luar jam kerja (lihat [Bab 16](16-atribut-kalender-telemetri.md)).
8. Klik **Simpan**.

![Formulir Notifikasi baru](img/10-form-notifikasi.png)

*Gambar 10.2 — Formulir **Notifikasi baru**: **Jenis peristiwa**, **Deskripsi**, pilihan **Kanal** beserta keterangan kanal yang tidak tersedia, sakelar **Semua perangkat**, **Kalender**, dan **Atribut**.*

Isian formulir:

| Isian | Keterangan |
|---|---|
| **Jenis peristiwa** | Peristiwa yang memicu notifikasi. Wajib. |
| **Deskripsi** | Nama bebas untuk aturan. Ditampilkan di daftar. |
| **Kanal** | Cara pengiriman. Hanya kanal yang sudah diaktifkan dan dikonfigurasi administrator server yang dapat dicentang; sisanya disebutkan di bawah pilihan sebagai "Tidak tersedia di sini: ...". |
| **Jenis alarm** | Hanya untuk jenis **Alarm**. Wajib minimal satu. |
| **Hanya geofence ini** | Hanya untuk jenis geofence. Kosong = semua geofence. |
| **URL webhook** / **Rahasia penandatanganan webhook** | Hanya untuk kanal **Webhook**. Lihat bagian Webhook. |
| **Semua perangkat** | Aktif = berlaku untuk setiap perangkat yang dapat Anda lihat. Nonaktif = hanya perangkat/grup yang ditautkan. |
| **Kalender** | Opsional. Notifikasi hanya dikirim saat kalender aktif. **Tidak ada** = selalu. |
| **Perintah tersimpan yang dikirim** | Hanya untuk kanal **Perintah perangkat**. |
| **Atribut** | Pengaturan lanjutan. Contoh: kunci `priority` bernilai Boolean benar membuat push dikirim dengan prioritas tinggi. |

> **Perhatian:** Aturan dengan **Semua perangkat** nonaktif dan tanpa perangkat/grup yang ditautkan **tidak akan pernah mengirim apa pun**. Jangan lupa langkah penautan di bawah.

### Langkah-langkah: menautkan aturan ke perangkat atau grup

1. Di tab **Aturan**, klik menu tiga titik pada baris aturan.
2. Pilih **Tetapkan ke perangkat & grup**.
3. Di tab **Perangkat** dan/atau **Grup**, centang perangkat atau grup yang diinginkan. Grup mencakup seluruh subgrupnya, jadi menautkan grup "Tangerang Selatan" otomatis mencakup "Logistics" dan "Field Service".
4. Klik **Simpan**.

Penautan juga bisa dilakukan dari sisi perangkat: **Armada → Perangkat** → menu baris → **Koneksi** (lihat [Bab 03](03-perangkat-gps.md)).

> **Tips:** Untuk aturan yang berlaku bagi seluruh armada (misalnya SOS), cukup aktifkan **Semua perangkat**. Gunakan penautan grup untuk aturan yang hanya relevan bagi sebagian armada, misalnya notifikasi **Melebihi batas kecepatan** khusus grup "Logistics".

### Mengubah dan menghapus aturan

Klik menu tiga titik pada baris aturan, lalu pilih **Ubah** atau **Hapus**. Penghapusan meminta konfirmasi dan tidak dapat dibatalkan. Kolom **Cari** di atas daftar menyaring aturan berdasarkan jenis atau deskripsi.

## Kanal pengiriman

Semua kanal di bawah ini benar-benar diimplementasikan di TrackCore. Namun sebuah kanal baru **dapat dipilih** jika administrator server sudah **mengaktifkan** dan **mengonfigurasinya** (pada server demo, misalnya, hanya **Web**, **Webhook**, dan **Perintah perangkat** yang siap pakai).

| Kanal (label di UI) | Dikirim ke | Yang perlu disiapkan |
|---|---|---|
| **Web** | Layar TrackCore yang sedang dibuka penerima (pemberitahuan singkat dan daftar lonceng). | Tidak ada. Aktif secara bawaan. |
| **Push peramban** | Notifikasi sistem di peramban, meski tab TrackCore tertutup. | Administrator mengisi kunci VAPID (`notifications.webPush`); setiap pengguna mengaktifkan push di perambannya (lihat bagian berikut). |
| **Email** | Alamat email akun penerima. | Administrator mengisi server SMTP (`notifications.smtp`). Penerima tanpa email dilewati. |
| **SMS** | Nomor telepon akun penerima. | Gateway SMS HTTP (`notifications.sms`) atau AWS SNS (pengaturan server `sms.aws.*`). Penerima tanpa nomor dilewati. |
| **Telegram** | Chat Telegram penerima. | Token bot (`notifications.telegram`). Chat ID diambil dari atribut pengguna `telegramChatId`, atau chat bawaan di konfigurasi server. Atribut `telegramSendLocation` mengatur apakah lokasi ikut dikirim. |
| **WhatsApp** | Nomor telepon akun penerima, melalui WhatsApp Cloud API. | Token, ID nomor pengirim, dan templat yang sudah disetujui Meta (pengaturan server `notificator.whatsapp.*`). |
| **Pushover** | Aplikasi Pushover penerima. | Token aplikasi (pengaturan server). Kunci pengguna dari atribut pengguna `pushoverUserKey`. |
| **Push Firebase** | Aplikasi seluler yang terdaftar (misalnya Traccar Manager). | Akun layanan Firebase (pengaturan server). Token perangkat dari atribut pengguna `notificationTokens`. |
| **Relay push Traccar** | Aplikasi seluler melalui layanan relay push Traccar. | Kunci relay (pengaturan server `notificator.traccar.key`). |
| **Webhook** | URL sistem lain (ERP, chat internal, dsb.) per aturan, berupa JSON bertanda tangan. | URL di aturan + rahasia penandatanganan (per aturan atau global). Selalu tersedia. |
| **Perintah perangkat** | Mengirim **perintah tersimpan** ke perangkat yang memicu peristiwa. | Perintah tersimpan (lihat [Bab 11](11-perintah.md)). |

Kanal **Web**, **Push peramban**, **Email**, **SMS**, **Telegram**, **WhatsApp**, **Pushover**, dan push seluler dikirim **per penerima**. **Webhook** dan **Perintah perangkat** dikirim **sekali per aturan**, tidak peduli berapa banyak penerimanya.

> **Catatan:** Pengaturan kanal dilakukan oleh administrator server: daftar kanal aktif di berkas konfigurasi (`notifications.channels`) atau pengaturan server `notificator.types`, dan kredensialnya di **Admin → Pengaturan server** (lihat [Bab 19](19-administrasi-server.md) dan [Lampiran D](lampiran-d-konfigurasi.md)). Perubahan pengaturan server berlaku tanpa restart. Nilai rahasia tidak pernah ditampilkan kembali.

### Webhook

Kanal **Webhook** mengirim permintaan HTTP POST berisi JSON ke **URL webhook** setiap kali aturan cocok. Setiap permintaan **ditandatangani** dengan header `X-TrackCore-Signature` (format `t=<waktu>,v1=<HMAC>`), sehingga sistem penerima dapat memastikan pesan benar-benar dari server Anda.

- **Rahasia penandatanganan webhook** bersifat opsional, 16–256 karakter. Jika dikosongkan, server memakai rahasia global (`notifications.webhook.signingSecret`).
- Jika aturan tidak punya rahasia **dan** server juga tidak punya rahasia global, aturan **ditolak saat disimpan**. TrackCore tidak pernah mengirim webhook tanpa tanda tangan.
- Rahasia yang tersimpan selalu ditampilkan sebagai `********`. Membiarkan nilai itu apa adanya saat mengubah aturan berarti rahasia lama dipertahankan.
- URL ke alamat privat atau *loopback* (misalnya `http://127.0.0.1` atau `http://192.168.x.x`) diblokir oleh kebijakan *egress* server, kecuali administrator mengizinkannya. URL yang diblokir ditolak saat disimpan.

### Kanal Perintah perangkat

Dengan kanal ini, sebuah peristiwa dapat memicu perintah otomatis, misalnya mengirim perintah tersimpan "Minta posisi" saat alarm SOS. Pilih perintahnya di isian **Perintah tersimpan yang dikirim**. Perintah dikirim ke perangkat yang memicu peristiwa dan tercatat di riwayat perintah ([Bab 11](11-perintah.md)).

> **Perhatian:** Perintah berisiko (misalnya **Matikan mesin**) yang dipicu notifikasi **tetap** harus disetujui administrator dan tetap diperiksa kondisi amannya sebelum dikirim. Notifikasi tidak bisa dipakai untuk melewati pengaman tersebut.

## Push peramban

Push peramban menampilkan notifikasi sistem (di pojok layar komputer atau di ponsel) **meskipun TrackCore tidak sedang dibuka**. Pengaktifan dilakukan **per peramban**: jika Anda memakai dua komputer, aktifkan di keduanya.

### Langkah-langkah: mengaktifkan push di peramban ini

1. Buka **Pengaturan → Notifikasi**, tab **Aturan**.
2. Gulir ke kartu **Notifikasi push peramban** di bawah daftar aturan.
3. Klik **Aktifkan di peramban ini**.
4. Saat peramban bertanya, pilih **Izinkan** (*Allow*).
5. Muncul pesan **Push peramban diaktifkan**.
6. Pastikan ada aturan notifikasi yang memakai kanal **Push peramban**.

Tombol **Aktifkan di peramban ini** hanya muncul jika semua syarat terpenuhi. Jika tidak, kartu menampilkan salah satu keterangan berikut:

| Keterangan di kartu | Arti dan solusi |
|---|---|
| **Push peramban tidak tersedia: memerlukan peramban yang didukung, HTTPS, service worker TrackCore yang terpasang, dan kunci push dari server.** | Peramban tidak mendukung push, situs dibuka tanpa HTTPS, atau administrator belum mengisi kunci push (VAPID). Hubungi administrator. |
| **Notifikasi untuk situs ini diblokir di pengaturan peramban Anda.** | Anda pernah menolak izin notifikasi. Buka pengaturan situs di peramban (ikon gembok di bilah alamat), ubah **Notifikasi** menjadi **Izinkan**, lalu muat ulang halaman. |

## Notifikasi di layar TrackCore

Notifikasi kanal **Web** muncul sebagai **pemberitahuan singkat** (*toast*) di layar setiap pengguna penerima yang sedang membuka TrackCore, di halaman apa pun. Pemberitahuan berisi judul (misalnya "Bus Pondok Aren 06: alarm!") dan isi singkat, lalu hilang sendiri setelah beberapa detik. Anda dapat menutupnya lebih cepat dengan tombol silang (**Tutup**) pada pemberitahuan. Paling banyak lima pemberitahuan tampil bersamaan.

Pemberitahuan yang sudah hilang tetap dapat dibaca lewat ikon **lonceng** (**Notifikasi**) di kanan atas setiap halaman, seperti laci peristiwa di Traccar. Angka merah menunjukkan jumlah yang **belum dibaca**; membuka daftar menandai semuanya sudah dibaca. Daftar **Notifikasi terbaru** memuat paling banyak 50 notifikasi web (terbaru di atas) dengan judul, isi, jenis peristiwa, kendaraan dan waktu. Klik notifikasi untuk membuka kendaraannya di peta armada, klik silang untuk menghapus satu notifikasi, atau **Hapus semua**. Tautan **Semua aktivitas** membuka halaman Aktivitas ([Bab 08](08-aktivitas-event.md)).

![Ikon lonceng dengan jumlah belum dibaca](img/10-lonceng-tombol.png)

*Gambar 10.3 — Ikon lonceng di header dengan angka 2: ada dua notifikasi yang belum dibaca.*

![Daftar Notifikasi terbaru di Tampilan armada](img/10-lonceng.png)

*Gambar 10.4 — Daftar **Notifikasi terbaru** terbuka di atas **Tampilan armada**. Isi daftar pada gambar adalah contoh yang dibuat untuk dokumentasi.*

![Panel Notifikasi terbaru](img/10-lonceng-panel.png)

*Gambar 10.5 — Isi panel: jumlah notifikasi (3) dan tombol **Hapus semua** di atas; setiap baris berisi judul, isi pesan (mis. "Bus Pondok Aren 06: SOS"), jenis peristiwa dan kendaraan, waktu relatif, serta tombol silang. Titik di kiri menandai notifikasi yang belum dibaca. Di bawah ada tautan **Semua aktivitas** dan keterangan "Disimpan di tab peramban ini."*

> **Catatan:** Daftar ini disimpan di tab peramban yang sedang dipakai (bertahan saat halaman dimuat ulang, hilang saat tab ditutup) dan tidak dibagi ke pengguna lain. Riwayat lengkap peristiwa selalu tersedia di **Aktivitas**.

> **Tips:** Lonceng hanya memuat notifikasi yang diterima selama Anda masuk di tab tersebut. Untuk memastikan sebuah pesan benar-benar terkirim (termasuk ke kanal lain seperti email atau Telegram), lihat tab **Pengiriman**.

## Mengirim notifikasi uji

Gunakan **Kirim uji** untuk memastikan sebuah kanal benar-benar sampai ke Anda, misalnya setelah administrator mengonfigurasi email atau Telegram.

### Langkah-langkah: mengirim notifikasi uji

1. Di halaman **Notifikasi**, klik **Kirim uji** di kanan atas.
2. Pada dialog **Kirim notifikasi uji**, pilih **Kanal**, atau biarkan **Semua kanal yang dikonfigurasi**.
3. Jika memilih **Webhook**, isi **URL webhook untuk diuji**.
4. Klik **Kirim uji**.
5. Bagian **Hasil** menampilkan status per kanal: **Terkirim**, **Gagal** (dengan pesan galat), atau **Dilewati**.

![Dialog Kirim notifikasi uji](img/10-uji-kirim.png)

*Gambar 10.6 — Dialog **Kirim notifikasi uji** dengan pilihan **Kanal** (bawaan **Semua kanal yang dikonfigurasi**).*

Pesan uji dikirim **ke akun Anda sendiri** memakai alamat Anda (email akun, nomor telepon akun, Chat ID Telegram, dsb.), dengan templat **Kirim uji** dalam bahasa preferensi Anda. Status **Dilewati** berarti:

- akun Anda belum punya alamat untuk kanal tersebut (misalnya nomor telepon kosong untuk **SMS**),
- kanal **Webhook** dipilih lewat **Semua kanal yang dikonfigurasi** tanpa URL uji, atau
- kanal **Perintah perangkat**, yang memang tidak dapat diuji.

> **Tips:** Hasil uji juga tercatat di tab **Pengiriman**; kolom **Jenis peristiwa** untuk pesan uji berisi **Notifikasi uji**.

## Templat pesan

Setiap jenis peristiwa punya templat pesan dalam dua bahasa: **Bahasa Indonesia** dan **English**. TrackCore memilih bahasa sesuai preferensi **Bahasa** masing-masing penerima ([Bab 02](02-akun-preferensi.md)); waktu ditampilkan dalam zona waktu dan kecepatan dalam satuan pilihan penerima. Templat bawaan sudah lengkap untuk semua jenis peristiwa, termasuk nama setiap jenis alarm, jadi Anda **tidak wajib** mengubah apa pun.

Satu templat terdiri dari tiga bagian:

| Bagian | Dipakai untuk |
|---|---|
| **Subjek** | Judul email, judul pemberitahuan web dan push. |
| **Teks singkat (SMS, push, web)** | Isi pesan pendek: SMS, push, pemberitahuan web, Telegram, WhatsApp. |
| **Isi pesan** | Isi email (HTML). |

Contoh templat bawaan Bahasa Indonesia untuk **Masuk geofence**: subjek `{{.Device.Name}}: memasuki geofence`, teks singkat `{{.Device.Name}} memasuki geofence {{.GeofenceName}} pada {{.Time}}`, yang menghasilkan misalnya "Car Bintaro 03 memasuki geofence BSD Office pada ...".

### Langkah-langkah: menyesuaikan templat

1. Buka tab **Templat**.
2. Di panel **Ubah templat**, pilih **Jenis peristiwa** (termasuk **Kirim uji** dan templat khusus per alarm, misalnya **Alarm: SOS**) dan **Bahasa**.
3. Klik **Muat**. Label **Bawaan** berarti templat bawaan sedang ditampilkan; menyimpannya akan membuat templat kustom untuk organisasi Anda.
4. Ubah **Subjek**, **Teks singkat (SMS, push, web)**, dan/atau **Isi pesan**. Gunakan nilai yang tersedia, antara lain `{{.Device.Name}}`, `{{.Device.UniqueID}}`, `{{.Time}}`, `{{.Speed}}`, `{{.Alarm}}`, `{{.GeofenceName}}`, `{{.DriverName}}`, `{{.Point}}`, `{{.Link}}`, `{{.Digest}}`.
5. Klik **Simpan**. Server memeriksa templat (sintaks dan contoh hasil) sebelum menyimpan; templat yang salah ditolak dengan pesan galat.
6. Templat kustom muncul di daftar **Templat kustom** di sebelah kiri dengan label **Kustom**. Klik ikon pensil untuk mengubahnya lagi.

Untuk kembali ke templat bawaan, muat templat kustom tersebut lalu klik **Kembalikan ke bawaan** dan konfirmasi.

> **Hak akses:** Semua pengguna dapat memuat dan membaca templat. Hanya **Administrator** tenant atau **Administrator server** yang dapat menyimpan atau mengembalikan templat; bagi peran lain isian ditampilkan nonaktif.

> **Tips:** Templat **Alarm: <jenis>** (misalnya **Alarm: SOS**) memungkinkan teks berbeda per jenis alarm, misalnya "DARURAT! Tombol SOS ditekan di {{.Device.Name}}".

## Riwayat pengiriman

Tab **Pengiriman** mencatat setiap pesan per kanal dan penerima. Gunakan tab ini untuk menjawab pertanyaan "notifikasinya sudah terkirim atau belum?".

Saring daftar dengan **Status** dan **Kanal**. Kolom yang tersedia:

| Kolom | Isi |
|---|---|
| **Waktu** | Waktu terkirim (atau waktu dibuat bila belum terkirim). |
| **Kanal** | Kanal pengiriman. |
| **Jenis peristiwa** | Peristiwa pemicu (**Notifikasi uji** untuk pesan uji). |
| **Subjek** | Judul pesan. |
| **Penerima** | Alamat tujuan: email, nomor telepon, Chat ID atau URL webhook. Untuk kanal **Web** tampil nama dan email pengguna penerima (ID pengguna hanya bila akunnya sudah dihapus). |
| **Status** | Lihat tabel status di bawah. |
| **Percobaan** | Jumlah percobaan, misalnya `2/8`. |
| **Galat** | Kode HTTP dan pesan galat terakhir, bila ada. |

| Status | Arti |
|---|---|
| **Dalam antrean** | Menunggu dikirim. |
| **Terkirim** | Diterima oleh layanan tujuan (server email, Telegram, gateway SMS, dsb.). |
| **Gagal (akan dicoba lagi)** | Gagal sementara; server mencoba lagi dengan jeda yang makin panjang (paling lama 1 jam antar-percobaan). |
| **Gagal permanen** | Batas percobaan habis (bawaan 8 kali, `notifications.maxAttempts`), atau galat yang tidak mungkin pulih, misalnya alamat email tidak valid, URL webhook diblokir, atau langganan push sudah tidak berlaku. |

Satu peristiwa tidak pernah dikirim dua kali untuk aturan, kanal, dan penerima yang sama, walaupun server sempat dimulai ulang di tengah pengiriman. (Jika dua aturan berbeda sama-sama cocok, penerima memang mendapat dua pesan.) Riwayat pengiriman disimpan selama **30 hari**.

## Contoh skenario

**SOS seluruh armada ke Telegram dan layar.** Jenis peristiwa **Alarm**, Jenis alarm **SOS**, Kanal **Web** + **Telegram**, **Semua perangkat** aktif. Pastikan setiap penerima punya atribut `telegramChatId` di data penggunanya.

**Kendaraan keluar kantor di luar jam kerja.** Jenis peristiwa **Keluar geofence**, **Hanya geofence ini**: "BSD Office", Kanal **Email**, kalender "Di luar jam kerja" (buat kalender malam hari dan akhir pekan, lihat [Bab 16](16-atribut-kalender-telemetri.md)).

**Kirim peristiwa ke ERP.** Jenis peristiwa **Pesan teks diterima**, Kanal **Webhook**, URL `https://erp.perusahaan.co.id/hook/trackcore`. Untuk mengirim *semua* posisi atau peristiwa secara terus-menerus ke sistem lain, gunakan **Penerusan data** ([Bab 17](17-berbagi-penerusan-media.md)).

## Ringkasan

- Aturan = **jenis peristiwa** + **cakupan perangkat** (**Semua perangkat** atau tautan perangkat/grup) + **kanal** + opsional **kalender**.
- Penerima = pengguna yang tertaut ke aturan **dan** dapat melihat perangkatnya.
- Kanal hanya dapat dipilih bila sudah diaktifkan dan dikonfigurasi administrator server; **Webhook** selalu tersedia tetapi wajib bertanda tangan.
- Push peramban diaktifkan per peramban di kartu **Notifikasi push peramban**.
- Notifikasi **Web** tampil sebagai pemberitahuan singkat dan tersimpan di daftar **lonceng** (maks. 50, per tab peramban). Periksa **Pengiriman** untuk status kirim.
- Templat bawaan tersedia dalam Bahasa Indonesia dan English; Administrator dapat menyesuaikannya.

## Lihat juga

- [Bab 08 — Aktivitas & peristiwa](08-aktivitas-event.md)
- [Bab 09 — Geofence & POI](09-geofence-poi.md)
- [Bab 11 — Perintah ke perangkat](11-perintah.md)
- [Bab 16 — Atribut, kalender & telemetri](16-atribut-kalender-telemetri.md)
- [Lampiran B — Peristiwa & alarm](lampiran-b-event-alarm.md)
