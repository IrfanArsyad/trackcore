# Bab 11 — Perintah ke perangkat

Di bab ini Anda akan belajar mengirim **perintah** dari TrackCore ke alat GPS, misalnya meminta posisi, mengatur pelaporan berkala, atau mematikan mesin dari jarak jauh. Anda juga akan mempelajari **perintah tersimpan**, pilihan **kanal** (koneksi data atau SMS), pengaman untuk **perintah berisiko** (konfirmasi ketik, persetujuan administrator kedua, dan pemeriksaan kondisi aman), **antrean** untuk perangkat yang sedang offline, arti setiap **status perintah**, dan **riwayat** perintah.

## Konsep dasar

- **Jenis perintah** bergantung pada **protokol** alat. Alat GT06, misalnya, hanya mendukung **Kustom**, **Matikan mesin**, dan **Hidupkan kembali mesin**, sedangkan protokol lain bisa mendukung puluhan jenis. TrackCore hanya menampilkan jenis yang didukung protokol perangkat yang dipilih.
- **Perintah tersimpan** adalah perintah yang sudah diberi nama dan parameter, siap dipakai ulang (misalnya "Pelaporan 30 detik"). Perintah tersimpan juga dipakai oleh kanal notifikasi **Perintah perangkat** ([Bab 10](10-notifikasi.md)).
- Setiap perintah yang dikirim memiliki **status** yang berubah secara langsung di layar, mulai dari **Dalam antrean** hingga **Hasil diterima** atau **Gagal**.
- Sebuah perintah **tidak pernah terkirim dua kali** walaupun Anda menekan **Kirim** ulang setelah koneksi terputus: TrackCore memakai kunci unik per pengiriman.

> **Hak akses:** Mengirim perintah: Administrator, Manajer, Operator — **bukan** akun **Pemirsa**, **Baca saja**, atau **Batasi perintah**. Akun **Batasi perintah** masih boleh mengirim **perintah tersimpan yang ditautkan ke perangkat** (dialog menampilkan pesan **Akun Anda hanya boleh mengirim perintah tersimpan yang ditautkan ke perangkat ini.**). Menyetujui perintah berisiko: **Administrator** tenant (atau Administrator server) selain pengirimnya.

## Halaman Perintah

Buka **Pengaturan → Perintah**. Halaman ini memiliki dua tab, **Perintah tersimpan** dan **Riwayat**, serta tombol **Kirim perintah** dan **Perintah tersimpan baru** di kanan atas.

![Halaman Perintah, tab Perintah tersimpan](img/11-perintah.png)

*Gambar 11.1 — Tab **Perintah tersimpan**: keterangan tentang penautan di atas, kolom **Cari**, dan daftar dengan kolom **Deskripsi**, **Jenis perintah**, dan **Kirim lewat SMS**. Contoh: "Contoh Manual – Matikan mesin" berjenis **Matikan mesin**.*

Jika akun Anda tidak boleh mengirim perintah, tombol **Kirim perintah** nonaktif dan muncul keterangan **Akun Anda tidak diizinkan mengirim perintah.**

## Perintah tersimpan

### Langkah-langkah: membuat perintah tersimpan

1. Buka **Pengaturan → Perintah**, tab **Perintah tersimpan**, lalu klik **Perintah tersimpan baru**.
2. Isi **Deskripsi**, misalnya "Pelaporan 30 detik".
3. Pilih **Jenis perintah**. Daftar ini berisi semua jenis yang dikenal server untuk semua protokol; pastikan jenis yang Anda pilih didukung oleh alat yang akan menerimanya.
4. Aktifkan **Kirim lewat SMS** bila perintah ini harus dikirim melalui SMS alih-alih koneksi data (lihat bagian Kanal).
5. Di **Parameter**, klik **Tambah atribut** untuk setiap parameter yang dibutuhkan, misalnya kunci `frequency` bernilai `30` untuk **Pelaporan berkala**, atau kunci `data` berisi teks perintah untuk **Kustom**.
6. Klik **Simpan**.

![Formulir Perintah tersimpan baru](img/11-form-perintah-tersimpan.png)

*Gambar 11.2 — Formulir **Perintah tersimpan baru**: **Deskripsi**, **Jenis perintah**, sakelar **Kirim lewat SMS**, dan **Parameter**.*

### Langkah-langkah: menautkan perintah tersimpan ke perangkat

Perintah tersimpan **hanya muncul di dialog Kirim perintah untuk perangkat yang ditautkan kepadanya** (langsung atau lewat grup) dan yang protokolnya mendukung jenis perintah tersebut. Halaman ini mengingatkan hal yang sama di atas daftar: "Perintah tersimpan hanya ditawarkan untuk perangkat yang ditautkan, langsung atau melalui grup perangkat. Tautkan di Perangkat atau Grup → Koneksi." Jika ada perintah tersimpan tetapi tidak satu pun tertaut ke perangkat yang dipilih, dialog kirim menampilkan **Tidak ada perintah tersimpan yang ditautkan ke perangkat ini atau didukung protokolnya.**

1. Di tab **Perintah tersimpan**, klik menu tiga titik pada baris perintah.
2. Pilih **Tetapkan ke perangkat & grup**.
3. Centang perangkat dan/atau grup di tab **Perangkat** dan **Grup**, lalu klik **Simpan**.

> **Tips:** Untuk akun dispatcher yang diberi batasan **Batasi perintah**, siapkan perintah tersimpan yang aman (misalnya "Minta posisi") dan tautkan ke grup armadanya. Mereka bisa memakainya tanpa bisa menyusun perintah bebas.

Untuk mengubah atau menghapus, gunakan **Ubah** atau **Hapus** pada menu baris.

## Mengirim perintah

Perintah bisa dikirim dari dua tempat:

- **Kartu kendaraan** di **Tampilan armada**: pilih kendaraan, lalu klik tombol **Perintah** di kartu detail ([Bab 04](04-tampilan-armada.md)). Dialog langsung terisi kendaraan tersebut.
- **Pengaturan → Perintah** → tombol **Kirim perintah**. Pilih dulu **Perangkat** di dialog.

### Langkah-langkah: mengirim perintah biasa

1. Pilih kendaraan di **Tampilan armada**, lalu klik **Perintah** di kartu detail. Dialog **Kirim perintah ke <nama kendaraan>** terbuka.
2. Jika ada perintah tersimpan yang tertaut ke perangkat ini, pilih sumbernya di isian **Perintah**: **Jenis perintah** (menyusun sendiri) atau **Perintah tersimpan**.
3. Pilih **Jenis perintah** (atau **Perintah tersimpan**).
4. Pilih **Kanal**: **Otomatis**, **Koneksi data**, atau **SMS**.
5. Isi parameter yang muncul. Jenis **Kustom** menampilkan isian **Data perintah** (teks perintah mentah yang dikirim ke perangkat); jenis lain menampilkan isian parameter sesuai jenisnya (misalnya **Interval (detik)** untuk **Pelaporan berkala**), atau editor **Parameter** bila jenisnya tidak punya parameter tetap.
6. Klik **Kirim**.
7. Dialog berganti ke **Status perintah** yang menampilkan jenis perintah dan statusnya. Status diperbarui secara langsung, termasuk balasan alat bila ada. Klik **Kirim lagi** untuk mengirim perintah lain ke kendaraan yang sama, atau **Tutup**.

![Dialog Kirim perintah](img/11-kirim-perintah.png)

*Gambar 11.3 — Dialog **Kirim perintah ke Bus Pondok Aren 06** dengan isian **Jenis perintah** dan **Kanal** (bawaan **Otomatis**). Kotak informasi di atas muncul karena perintah tersimpan contoh belum ditautkan ke perangkat ini.*

Jika protokol alat tidak mendukung perintah apa pun, dialog menampilkan **Perangkat ini tidak melaporkan perintah yang didukung.**

> **Catatan:** Teks `{uniqueId}` di dalam data perintah **Kustom** otomatis diganti dengan IMEI/ID perangkat. Jika perangkat memiliki atribut `devicePassword`, kata sandi tersebut otomatis dipakai oleh protokol yang memerlukannya.

## Kanal pengiriman

| Kanal | Perilaku |
|---|---|
| **Otomatis** | Dikirim melalui koneksi data (TCP/UDP) yang sedang dipakai alat. Jika alat sedang offline, perintah **diantrekan** dan dikirim otomatis saat alat terhubung kembali. Untuk perintah tersimpan dengan **Kirim lewat SMS** aktif, **Otomatis** berarti SMS. |
| **Koneksi data** | Selalu lewat koneksi data, dengan antrean offline yang sama. |
| **SMS** | Dikirim sebagai SMS ke nomor **Telepon** perangkat melalui gateway SMS server. Status menjadi **Dikonfirmasi** saat gateway menerima SMS. |

Syarat kanal **SMS**:

- gateway SMS sudah dikonfigurasi administrator (jika belum, pengiriman ditolak);
- perangkat memiliki nomor **Telepon** di data perangkat ([Bab 03](03-perangkat-gps.md));
- untuk kebanyakan alat, hanya jenis **Kustom** yang dapat dikirim lewat SMS (isi **Data perintah** dengan teks SMS sesuai manual alat).

## Perintah berisiko

Beberapa jenis perintah dapat memengaruhi keselamatan atau membuat alat tidak bisa dihubungi. TrackCore menandainya sebagai **Perintah berisiko**:

**Matikan mesin**, **Hidupkan kembali mesin**, **Kontrol output**, **Aktifkan alarm**, **Nonaktifkan alarm**, **Atur odometer**, **Pembaruan firmware**, **Mulai ulang perangkat**, **Reset ke setelan pabrik**, **Matikan daya**, **Atur koneksi**, **Konfigurasi**, **Mode tidur dalam**, dan **Kustom**.

Perintah berisiko dilindungi tiga lapis pengaman:

1. **Konfirmasi ketik** — pengirim harus mengetik kata konfirmasi.
2. **Persetujuan administrator kedua** — perintah menunggu persetujuan Administrator lain (aktif secara bawaan, `commands.riskyRequireApproval`).
3. **Pemeriksaan kondisi aman** — tepat sebelum dikirim, server memastikan kendaraan dalam keadaan aman. Jika tidak, perintah **gagal** dan **tidak** dikirim.

### Langkah-langkah: mengirim perintah berisiko

1. Di dialog **Kirim perintah**, pilih jenis berisiko, misalnya **Matikan mesin**. Muncul penanda **Perintah berisiko**, dan tombol berubah menjadi **Lanjutkan**.
2. Klik **Lanjutkan**. Muncul peringatan: "“Matikan mesin” dapat memengaruhi keselamatan kendaraan (misalnya mematikan mesin). Perintah hanya dijalankan bila perangkat melaporkan kondisi aman, dan mungkin perlu persetujuan administrator."
3. Ketik `KONFIRMASI` di isian **Ketik KONFIRMASI untuk konfirmasi** (huruf besar/kecil tidak dibedakan, spasi di awal/akhir diabaikan). Tombol **Kirim** baru aktif setelah teks cocok. Klik **Kembali** bila ingin mengubah perintah.
4. Klik **Kirim**.
5. Jika persetujuan diwajibkan, status menjadi **Menunggu persetujuan** dengan keterangan **Menunggu persetujuan administrator. Perintah akan dikirim setelah disetujui.** Hubungi Administrator lain untuk menyetujuinya.

![Perintah berisiko dipilih](img/11-perintah-berisiko.png)

*Gambar 11.4 — Jenis **Matikan mesin** dipilih: penanda **Perintah berisiko** muncul di bawah isian, editor **Parameter** tersedia, dan tombol utama menjadi **Lanjutkan**.*

![Konfirmasi perintah berisiko](img/11-konfirmasi-berisiko.png)

*Gambar 11.5 — Langkah konfirmasi: kotak peringatan **Perintah berisiko** dan isian **Ketik KONFIRMASI untuk konfirmasi**. Tombol **Kirim** nonaktif sampai kata konfirmasi diketik.*

### Langkah-langkah: menyetujui perintah berisiko

1. Administrator kedua membuka **Pengaturan → Perintah**, tab **Riwayat**.
2. Saring **Status** = **Menunggu persetujuan** bila perlu.
3. Klik menu tiga titik pada baris perintah, lalu pilih **Setujui**.
4. Baca konfirmasi, misalnya "Setujui “Matikan mesin” untuk Bus Pondok Aren 06? Perintah akan dikirim ke perangkat.", lalu klik **Setujui**.
5. Muncul pesan **Perintah disetujui**, dan perintah langsung diproses (termasuk pemeriksaan kondisi aman).

> **Perhatian:** Pengirim **tidak dapat menyetujui perintahnya sendiri**. Menu **Setujui** tidak ditampilkan untuk pengirim, dan server menolaknya. Pastikan selalu ada minimal dua Administrator yang bisa dihubungi bila tim Anda memakai perintah **Matikan mesin**.

### Pemeriksaan kondisi aman

Sebelum perintah berisiko dikirim ke alat, server memeriksa **posisi terakhir** kendaraan. Semua syarat berikut harus terpenuhi:

| Syarat | Nilai bawaan | Kunci konfigurasi |
|---|---|---|
| Ada posisi terakhir dari perangkat | — | — |
| Umur posisi terakhir tidak lebih dari | 2 menit | `commands.safeMaxPositionAge` |
| Posisi memiliki sinyal GNSS yang valid dan tidak usang | — | — |
| Kecepatan tidak lebih dari | 1,5 m/detik (±5,4 km/j) | `commands.safeMaxSpeed` |

Jika salah satu tidak terpenuhi, perintah langsung berstatus **Gagal** dan dialog menampilkan **Perangkat tidak dalam kondisi aman** beserta alasannya, misalnya:

- "Perangkat sedang bergerak dengan kecepatan 45 km/j (maksimum 5,4 km/j)." — kendaraan sedang melaju (kecepatan tampil dalam satuan preferensi Anda);
- "Posisi terakhir berumur ... (maksimum ...)." — posisi terakhir terlalu lama;
- "Posisi terakhir tidak memiliki fix GNSS yang valid." — alat belum mendapat sinyal GPS;
- "Posisi terakhir sudah usang (diulang dari fix sebelumnya)." — alat mengulang posisi lama;
- "Perangkat belum melaporkan posisi." — alat belum pernah mengirim posisi.

Jika pemeriksaan gagal tepat setelah persetujuan, Administrator yang menyetujui melihat pesan **Perangkat tidak dalam kondisi aman** dengan alasan yang sama. Perintah yang gagal tidak dicoba ulang otomatis; kirim perintah baru setelah kendaraan berhenti.

> **Perhatian:** Karena posisi terakhir harus berumur maksimal 2 menit, perintah berisiko **tidak dapat diantrekan** untuk kendaraan yang sedang **Offline**. Ini disengaja: mematikan mesin kendaraan yang kondisinya tidak diketahui terlalu berbahaya.

## Perangkat offline, antrean, dan batas waktu

- **Antrean offline.** Perintah biasa ke perangkat yang sedang offline berstatus **Diizinkan** dan menunggu. Begitu alat terhubung kembali, perintah dikirim otomatis sesuai urutan, dan tercatat peristiwa **Perintah antrean terkirim**.
- **Kedaluwarsa.** Perintah yang menunggu lebih lama dari batas antrean (bawaan **24 jam**, `commands.queueExpiry`) berstatus **Kedaluwarsa** dan tidak akan dikirim.
- **Tanpa antrean.** Jika Anda menambahkan parameter `noQueue` (label **Jangan antrekan saat offline**) bernilai Boolean benar, perintah langsung **Gagal** bila perangkat offline, alih-alih diantrekan.
- **Batas waktu.** Setelah terkirim, TrackCore menunggu balasan alat (bawaan **60 detik**, `commands.defaultTimeout`). Jika tidak ada balasan, status menjadi **Melewati batas waktu**. Banyak alat tidak mengirim balasan untuk setiap perintah, jadi status ini tidak selalu berarti perintah gagal dijalankan.
- **Percobaan ulang.** Hanya perintah yang aman diulang yang dicoba ulang otomatis bila pengiriman gagal atau melewati batas waktu, paling banyak 2 kali (`commands.maxRetries`). Contohnya permintaan informasi (**Minta posisi**, **Minta versi**, **Status perangkat**, **Status modem**) dan pengaturan sederhana (**Pelaporan berkala**, **Hentikan pelaporan**, **Atur zona waktu**, **Atur batas kecepatan**, **Atur AGPS**, **Atur indikator**). Perintah lain, termasuk semua perintah berisiko, tidak pernah diulang otomatis.

Perintah yang masih **Dalam antrean**, **Menunggu persetujuan**, atau **Diizinkan** dapat dibatalkan: di tab **Riwayat**, klik menu baris → **Batalkan perintah** → konfirmasi "Batalkan perintah yang masih tertunda ini?".

## Status perintah

| Status | Arti |
|---|---|
| **Dalam antrean** | Perintah baru diterima server. |
| **Menunggu persetujuan** | Perintah berisiko menunggu persetujuan Administrator lain. |
| **Diizinkan** | Siap dikirim; bila perangkat offline, menunggu di antrean. |
| **Terkirim ke perangkat** | Sudah dikirim lewat koneksi data; menunggu balasan. |
| **Dikonfirmasi** | Pengiriman dikonfirmasi (misalnya SMS diterima gateway). |
| **Hasil diterima** | Alat membalas; isi balasan tampil di kolom **Hasil**. |
| **Melewati batas waktu** | Tidak ada balasan dalam batas waktu. |
| **Kedaluwarsa** | Terlalu lama di antrean. |
| **Gagal** | Tidak dapat dikirim, misalnya kondisi tidak aman, protokol tidak dapat menyusun perintah, perangkat tanpa nomor telepon untuk SMS, atau `noQueue` saat offline. |
| **Dibatalkan** | Dibatalkan pengguna sebelum terkirim. |

## Riwayat perintah

Tab **Riwayat** di **Pengaturan → Perintah** menampilkan semua perintah yang dapat Anda lihat, terbaru di atas. Saring dengan **Perangkat** dan **Status** (**Semua status** secara bawaan). Kolomnya: **Waktu**, **Perangkat**, **Jenis perintah**, **Kanal**, **Status**, dan **Hasil** (balasan alat atau pesan galat). Status di tabel ikut berubah secara langsung tanpa memuat ulang halaman.

Setiap langkah perintah (permintaan, persetujuan, pengiriman, hasil, pembatalan, penolakan karena kondisi tidak aman) juga dicatat di **Log audit** ([Bab 19](19-administrasi-server.md)).

## Ringkasan

- Jenis perintah yang tampil mengikuti protokol perangkat.
- Perintah tersimpan harus **ditautkan ke perangkat atau grup** agar muncul di dialog kirim.
- Kanal **Otomatis** memakai koneksi data dan mengantrekan perintah bila alat offline (maksimal 24 jam); **SMS** butuh gateway dan nomor telepon perangkat.
- Perintah berisiko: ketik `KONFIRMASI`, tunggu persetujuan Administrator lain, dan kendaraan harus berhenti dengan posisi segar (≤ 2 menit, ≤ 1,5 m/detik).
- Pantau status di dialog atau tab **Riwayat**; perintah tertunda dapat dibatalkan.

## Lihat juga

- [Bab 04 — Tampilan armada](04-tampilan-armada.md) (kartu kendaraan)
- [Bab 10 — Notifikasi](10-notifikasi.md) (kanal **Perintah perangkat**)
- [Bab 18 — Pengguna, izin & tenant](18-pengguna-izin-tenant.md) (batasan **Batasi perintah**)
- [Lampiran A — Protokol](lampiran-a-protokol.md)
