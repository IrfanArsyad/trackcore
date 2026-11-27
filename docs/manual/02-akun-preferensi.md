# Bab 02 — Masuk, akun & preferensi

Di bab ini Anda akan belajar cara masuk ke TrackCore (termasuk dengan kode dua faktor dan SSO), apa yang terjadi bila kata sandi salah atau lupa, cara keluar, serta cara mengatur akun Anda sendiri di **Pengaturan → Akun**: profil, kata sandi, autentikasi dua faktor, bahasa, zona waktu, satuan, tema, tampilan peta, token API, dan sesi aktif. Bab ini berlaku untuk semua pengguna, apa pun perannya.

## Halaman masuk

Buka alamat server TrackCore di peramban, misalnya `https://track.perusahaan-anda.co.id`. Bila Anda belum masuk, TrackCore otomatis menampilkan halaman **Masuk**.

![Halaman masuk](img/02-login.png)

*Gambar 2.1 — Halaman **Masuk** dengan isian Email dan Kata sandi; versi server dan pilihan bahasa di bawah kartu.*

Bagian-bagian halaman:

| Bagian | Keterangan |
|---|---|
| **Email** | Alamat email akun Anda. Di TrackCore, email adalah nama pengguna untuk masuk. |
| **Kata sandi** | Kata sandi akun. |
| Tombol **Masuk** | Mengirim data masuk. Selama diproses, tombol bertuliskan **Sedang masuk…**. |
| Tautan **Lupa kata sandi?** | Membuka halaman atur ulang kata sandi (lihat [Lupa kata sandi](#lupa-kata-sandi)). |
| Di bawah kartu, kiri | Versi server (**Versi …**). |
| Di bawah kartu, kanan | Pilihan **Bahasa** (English / Bahasa Indonesia) untuk halaman masuk. |
| Bagian bawah halaman | Keterangan **Didukung oleh studiolab.id**. |

Elemen berikut hanya tampil bila diaktifkan administrator:

- **Masuk dengan SSO** — tombol masuk lewat penyedia identitas perusahaan (lihat [Masuk dengan SSO](#masuk-dengan-sso-oidc)).
- **Belum punya akun? Buat akun** — pendaftaran mandiri (lihat [Pendaftaran mandiri](#pendaftaran-mandiri)).

### Langkah-langkah: masuk ke TrackCore

1. Ketik alamat email Anda di **Email**.
2. Ketik kata sandi di **Kata sandi**.
3. Klik **Masuk**.
4. Bila akun Anda memakai autentikasi dua faktor, layar berganti menjadi **Autentikasi dua faktor**. Buka aplikasi autentikator di ponsel, lalu ketik kode 6 digit yang sedang tampil ke **Kode autentikasi** dan klik **Verifikasi**. Tautan **Kembali** membawa Anda ke isian email dan kata sandi.
5. Setelah berhasil, TrackCore membuka **Tampilan armada**. Bila sebelumnya Anda membuka tautan ke halaman tertentu (misalnya laporan), Anda langsung diarahkan ke halaman tersebut.

> **Hak akses:** Semua pengguna yang akunnya aktif.

### Bila masuk gagal

| Pesan di layar | Penyebab dan tindakan |
|---|---|
| **Email atau kata sandi salah.** | Email atau kata sandi keliru, atau kode dua faktor salah. Pesan yang **sama** juga muncul bila akun **Nonaktif**, sudah melewati tanggal **Akun kedaluwarsa**, atau tenant-nya ditangguhkan. Hal ini disengaja agar orang luar tidak bisa menebak akun mana yang ada. Bila Anda yakin kata sandi benar, hubungi administrator. |
| **Terlalu banyak percobaan masuk yang gagal. Coba lagi nanti.** | Terlalu banyak percobaan gagal. Akun dikunci sementara (lihat di bawah). Tunggu, lalu coba lagi. |
| **Masuk dengan kata sandi dinonaktifkan. Gunakan SSO.** | Server hanya menerima masuk lewat SSO; gunakan tombol **Masuk dengan SSO**. |
| **Server tidak dapat dihubungi. Coba lagi sebentar lagi.** | Peramban tidak dapat menjangkau server (jaringan putus atau server mati). |
| **SSO gagal: …** | Masuk lewat SSO ditolak; lihat [Masuk dengan SSO](#masuk-dengan-sso-oidc). |
| **Isian ini wajib diisi.** | Email atau kata sandi belum diisi. |

**Perlindungan dari tebak kata sandi.** TrackCore menghitung percobaan gagal per alamat email (termasuk email yang tidak terdaftar) dan per alamat IP. Pengaturan bawaannya:

- setelah **10 kali gagal** dalam **15 menit** untuk satu email, email tersebut tidak dapat dipakai masuk selama **15 menit** (`security.loginMaxAttempts`, `security.loginLockout`);
- untuk satu alamat IP batasnya tiga kali lipat (30 kali gagal), sehingga kantor yang memakai satu IP bersama tidak langsung terkunci karena satu orang salah ketik.

Kode dua faktor yang salah juga dihitung sebagai percobaan gagal. Selama terkunci, kata sandi yang benar pun ditolak; tunggu sampai masa kunci habis.

> **Catatan:** Tidak ada tombol "buka kunci" untuk administrator di antarmuka. Kunci terlepas otomatis setelah masa kunci berakhir.

## Autentikasi dua faktor (2FA)

Autentikasi dua faktor (*two-factor authentication*, 2FA) menambah lapisan keamanan: selain kata sandi, Anda harus memasukkan kode 6 digit yang berganti setiap 30 detik dari aplikasi autentikator di ponsel (misalnya Google Authenticator, Microsoft Authenticator, atau Aegis). Jenis kode ini disebut TOTP (*time-based one-time password*). Pengaturannya ada di kartu **Autentikasi dua faktor** pada halaman **Pengaturan → Akun**.

### Langkah-langkah: mengaktifkan autentikasi dua faktor

1. Buka **Pengaturan → Akun**, lalu tab **Keamanan**, kartu **Autentikasi dua faktor**. Statusnya tertulis **Autentikasi dua faktor belum aktif.**
2. Klik **Siapkan autentikasi dua faktor**.
3. TrackCore menampilkan **kode QR** dengan petunjuk *Pindai kode QR dengan aplikasi autentikator (atau masukkan kunci secara manual), lalu masukkan kode saat ini untuk konfirmasi.*
4. Di aplikasi autentikator, pilih tambah akun lalu pindai kode QR tersebut. Akun akan tampil dengan nama penerbit TrackCore dan email Anda.
   Bila tidak bisa memindai (misalnya Anda membuka TrackCore di ponsel yang sama), klik **Tidak bisa memindai? Masukkan kunci secara manual**. Bagian ini menampilkan dua isian dengan tombol salin:
   - **Kunci rahasia** — rangkaian huruf dan angka untuk dimasukkan manual;
   - **Tautan penyiapan (URI otpauth)** — tautan `otpauth://…` yang langsung dikenali aplikasi autentikator bila dibuka di ponsel yang sama.
5. Ketik kode yang sedang tampil di aplikasi ke **Kode verifikasi**, lalu klik **Aktifkan**.
6. Muncul pemberitahuan **Autentikasi dua faktor diaktifkan** dan status berubah menjadi **Autentikasi dua faktor aktif.**

![Penyiapan 2FA dengan kode QR](img/02-totp-qr.png)

*Gambar 2.2 — Penyiapan 2FA di kartu **Autentikasi dua faktor**: kode QR, tautan **Tidak bisa memindai? Masukkan kunci secara manual**, isian **Kode verifikasi**, tombol **Aktifkan** dan **Batal**. (Gambar diambil dengan akun uji sementara; kode QR ini tidak berlaku.)*

> **Perhatian:** Saat 2FA diaktifkan, **semua sesi Anda yang lain** (peramban atau perangkat lain) langsung dikeluarkan; sesi yang sedang Anda pakai diganti dengan sesi baru. Simpan **Kunci rahasia** di tempat yang aman (misalnya pengelola kata sandi perusahaan). Bila ponsel hilang, Administrator (atau Manajer Anda) dapat mengatur ulang 2FA Anda di **Pengaturan → Pengguna** → menu baris → **Atur ulang autentikasi dua faktor** ([Bab 18](18-pengguna-izin-tenant.md)).

Klik **Batal** bila ingin membatalkan penyiapan sebelum mengaktifkan.

### Langkah-langkah: menonaktifkan autentikasi dua faktor

1. Di kartu **Autentikasi dua faktor**, klik **Nonaktifkan autentikasi dua faktor**.
2. Baca keterangannya: setelah dinonaktifkan, masuk hanya memerlukan kata sandi.
3. Ketik kode terkini dari aplikasi autentikator ke **Kode verifikasi**.
4. Klik **Nonaktifkan autentikasi dua faktor** sekali lagi. Muncul pemberitahuan **Autentikasi dua faktor dinonaktifkan**.

> **Hak akses:** Setiap pengguna mengatur 2FA untuk akunnya sendiri.

### 2FA yang diwajibkan server

Administrator sistem dapat mewajibkan 2FA untuk semua akun dengan pengaturan `security.totpEnforce: true` di berkas konfigurasi. Akibatnya:

- Pengguna yang belum memasang 2FA tetap bisa masuk dengan kata sandi, tetapi sesinya **dibatasi**: TrackCore langsung membuka halaman **Siapkan autentikasi dua faktor** (kode QR, kunci manual, **Kode verifikasi**). Halaman lain belum dapat dibuka; tombol **Keluar** tersedia di halaman tersebut.
- Setelah **Aktifkan**, sesi menjadi sesi normal dan Anda diarahkan ke peta armada.
- 2FA tidak dapat dinonaktifkan selama aturan ini berlaku; tombol **Nonaktifkan autentikasi dua faktor** tidak ditampilkan.
- Token API milik akun yang belum memasang 2FA ditolak.
- Masuk lewat SSO tidak meminta kode TrackCore, karena verifikasi tambahan menjadi tanggung jawab penyedia identitas.

![Halaman Siapkan autentikasi dua faktor](img/02-setup-2fa.png)

*Gambar 2.3 — Halaman **Siapkan autentikasi dua faktor** saat server mewajibkan 2FA: kode QR, tautan **Tidak bisa memindai? Masukkan kunci secara manual**, isian **Kode verifikasi**, tombol **Aktifkan**, dan **Keluar**. Formulir yang sama (kode QR, kunci manual, kode verifikasi) tampil di kartu **Autentikasi dua faktor** pada halaman Akun.*

## Lupa kata sandi

Bila Anda lupa kata sandi, TrackCore dapat mengirim tautan pengaturan ulang ke email Anda.

![Halaman atur ulang kata sandi](img/02-reset-password.png)

*Gambar 2.4 — Halaman **Atur ulang kata sandi**.*

### Langkah-langkah: mengatur ulang kata sandi

1. Di halaman **Masuk**, klik **Lupa kata sandi?**.
2. Ketik alamat email akun Anda di **Email**, lalu klik **Kirim tautan**.
3. Muncul pesan: **Bila akun untuk alamat tersebut ada, tautan pengaturan ulang telah dikirim.** Pesan ini sama apakah email terdaftar atau tidak (demi keamanan).
4. Buka kotak masuk email Anda. Cari email berjudul **Atur ulang kata sandi** (atau *Password reset* bila bahasa akun Anda English).
5. Klik tautan di email tersebut. Halaman **Pilih kata sandi baru** terbuka.
6. Isi **Kata sandi baru** dan **Konfirmasi kata sandi**, lalu klik **Perbarui kata sandi**.
7. Muncul pesan **Kata sandi Anda telah diperbarui. Sekarang Anda dapat masuk.** Klik **Kembali ke halaman masuk** dan masuk dengan kata sandi baru.

Ketentuan tautan:

- berlaku **1 jam** (bawaan, `security.resetTokenTtl`) dan hanya dapat dipakai **satu kali**;
- paling banyak **3 email** pengaturan ulang per akun per jam; permintaan berikutnya diabaikan tanpa pemberitahuan;
- setelah kata sandi diperbarui, **semua sesi** akun tersebut dikeluarkan dan tautan lain yang belum terpakai menjadi tidak berlaku;
- akun yang nonaktif, kedaluwarsa, atau tenant-nya ditangguhkan tidak menerima email.

> **Catatan:** Panjang minimal kata sandi ditentukan server (bawaan **10 karakter**, `security.passwordMinLength`); petunjuk dan pemeriksaan di halaman ini mengikuti nilai tersebut.

> **Catatan:** Email hanya terkirim bila administrator sudah mengatur server email (SMTP) dan `server.publicUrl` (alamat publik server, dipakai untuk membuat tautan di email). Bila email belum diatur, mintalah Manajer atau Administrator untuk menetapkan kata sandi baru lewat **Pengaturan → Pengguna** ([Bab 18](18-pengguna-izin-tenant.md)). Bila server memakai SSO wajib, fitur lupa kata sandi tidak mengirim apa pun.

## Masuk dengan SSO (OIDC)

Perusahaan yang sudah memakai penyedia identitas terpusat (misalnya Keycloak, Microsoft Entra ID, atau Google Workspace) dapat menghubungkannya ke TrackCore lewat standar OpenID Connect (OIDC). Fitur ini disebut SSO (*single sign-on*): pengguna masuk dengan akun kantor yang sama seperti aplikasi lain.

Bila SSO diaktifkan administrator (`oidc.enabled`), halaman **Masuk** menampilkan garis pemisah **atau** dan tombol **Masuk dengan SSO** di bawah formulir. Bila administrator juga mengaktifkan `oidc.force`, formulir email dan kata sandi **disembunyikan** dan hanya tombol **Masuk dengan SSO** yang tampil.

### Langkah-langkah: masuk dengan SSO

1. Klik **Masuk dengan SSO**.
2. Peramban dialihkan ke halaman masuk penyedia identitas perusahaan. Masuk seperti biasa di sana (termasuk verifikasi tambahan bila diminta).
3. Setelah berhasil, Anda dikembalikan ke TrackCore dalam keadaan sudah masuk.

Bagaimana akun SSO dicocokkan dengan akun TrackCore bergantung pada pengaturan administrator:

| Pengaturan | Akibatnya |
|---|---|
| `oidc.linkByEmail` | Akun SSO dengan email yang sudah diverifikasi penyedia dicocokkan ke akun TrackCore yang emailnya sama. |
| `oidc.autoRegister` | Pengguna SSO yang belum punya akun dibuatkan akun baru otomatis (peran **Operator**) di tenant bawaan (`oidc.defaultTenant`). |
| `oidc.allowGroup` | Hanya anggota grup ini (di penyedia identitas) yang boleh masuk. |
| `oidc.adminGroup` | Anggota grup ini menjadi **Administrator**; yang bukan anggota diturunkan. Berlaku hanya untuk akun yang dibuat oleh SSO, dan administrator aktif terakhir tidak pernah diturunkan. |

Bila SSO gagal, halaman **Masuk** menampilkan **SSO gagal:** diikuti kode penyebab, misalnya:

| Kode | Arti |
|---|---|
| `oidc_forbidden` | Anda bukan anggota grup yang diizinkan. |
| `oidc_account` | Akun SSO belum tertaut ke akun TrackCore (dan pendaftaran otomatis tidak aktif), atau email sudah dipakai akun lain. |
| `oidc_denied` | Penyedia identitas menolak atau Anda membatalkan proses masuk. |
| `oidc_state` | Proses masuk kedaluwarsa atau dibuka di peramban lain. Ulangi dari tombol **Masuk dengan SSO**. |
| `oidc_unavailable`, `oidc_failed` | Penyedia identitas tidak dapat dihubungi atau jawabannya tidak valid. Hubungi administrator. |

> **Catatan:** Pengaturan SSO diatur administrator sistem di bagian `oidc` berkas konfigurasi; lihat [Lampiran D](lampiran-d-konfigurasi.md).

## Pendaftaran mandiri

Bila pendaftaran mandiri diaktifkan, halaman **Masuk** menampilkan **Belum punya akun? Buat akun**. Bila tidak aktif, halaman pendaftaran menampilkan **Pendaftaran dinonaktifkan di server ini.**

Administrator server mengaturnya di **Admin → Pengaturan server**, kelompok **Pendaftaran** ([Bab 19](19-administrasi-server.md)):

| Pengaturan | Keterangan |
|---|---|
| **Pendaftaran mandiri** | Izinkan pengunjung membuat akun sendiri. Nilai awalnya diambil dari `security.registration` di berkas konfigurasi. |
| **Peran akun baru** | Peran untuk pengguna yang mendaftar sendiri: **Pemirsa**, **Operator** (bawaan), atau **Manajer**. Peran **Administrator** tidak pernah diberikan lewat pendaftaran mandiri. |
| **Organisasi untuk akun baru** | ID tenant yang menerima pengguna baru. Kosong = organisasi pertama. Nilai awalnya diambil dari `security.registrationTenant`. |

Kuota akun baru mengikuti kelompok **Batas** di halaman yang sama (**Batas perangkat bawaan**, **Batas pengguna bawaan**; bawaan **-1** = tanpa batas). Bila SSO wajib (`oidc.force`) aktif, pendaftaran mandiri selalu tertutup.

### Langkah-langkah: membuat akun sendiri

1. Di halaman **Masuk**, klik **Buat akun**.
2. Isi **Nama lengkap**, **Email**, **Kata sandi**, dan **Konfirmasi kata sandi**.
3. Klik **Buat akun**. Bila berhasil, Anda langsung masuk dan diarahkan ke **Tampilan armada**.

Akun hasil pendaftaran mandiri mendapat peran sesuai **Peran akun baru** (bawaan **Operator**), masuk ke tenant yang ditetapkan di **Organisasi untuk akun baru**, dan **belum ditautkan ke kendaraan apa pun**. Peta akan kosong sampai Manajer atau Administrator menautkan perangkat atau grup ke akun Anda ([Bab 18](18-pengguna-izin-tenant.md)).

## Menu akun dan keluar

Menu akun ada di **bagian bawah sidebar**: kotak berisi inisial nama, nama, dan email Anda. Klik untuk membukanya.

![Menu akun](img/02-menu-akun.png)

*Gambar 2.5 — Menu akun di bagian bawah sidebar.*

Isi menu akun:

- nama Anda serta peran (misalnya **Administrator · Administrator server**);
- **Pengaturan akun** — membuka **Pengaturan → Akun**;
- **Tema** — **Sistem**, **Terang**, atau **Gelap** (langsung berlaku dan tersimpan);
- **Bahasa** — **English** atau **Bahasa Indonesia** (langsung berlaku dan tersimpan);
- **Keluar** — mengakhiri sesi.

### Langkah-langkah: keluar

1. Klik menu akun di bagian bawah sidebar.
2. Klik **Keluar**. Sesi di peramban ini diakhiri dan halaman **Masuk** ditampilkan.

> **Tips:** Bila Anda memakai komputer bersama di ruang kontrol, selalu klik **Keluar** di akhir sif. Menutup tab saja tidak mengakhiri sesi.

### Kapan sesi berakhir otomatis

Sesi adalah status "sudah masuk" di satu peramban. Sesi berakhir tanpa Anda klik **Keluar** bila:

| Keadaan | Bawaan |
|---|---|
| Umur maksimum sesi tercapai | 30 hari sejak masuk (`security.sessionTtl`) |
| Tidak ada aktivitas | 7 hari tanpa aktivitas (`security.sessionIdle`) |
| Anda mengganti kata sandi atau mengaktifkan 2FA | Semua sesi **lain** dikeluarkan |
| Kata sandi diatur ulang lewat email | Semua sesi dikeluarkan |
| Administrator mengubah peran Anda, menetapkan kata sandi baru, menonaktifkan, atau menghapus akun Anda | Semua sesi dikeluarkan |
| Tenant Anda ditangguhkan | Semua sesi dikeluarkan |
| Sesi dikeluarkan dari kartu **Sesi aktif** | Sesi tersebut berakhir |

Bila sesi berakhir saat Anda sedang bekerja, TrackCore membuka halaman **Masuk** dengan pemberitahuan **Sesi Anda berakhir. Masuk kembali untuk melanjutkan.** Setelah masuk lagi Anda dikembalikan ke halaman semula. Peta langsung yang terbuka juga ikut terputus (status **Sesi berakhir**).

## Pengaturan → Akun

Halaman **Pengaturan → Akun** (dari menu akun → **Pengaturan akun**, atau sidebar → **Pengaturan**, lalu **Akun**) dibagi menjadi lima tab: **Profil**, **Preferensi**, **Keamanan** (kartu **Kata sandi** dan **Autentikasi dua faktor**), **Token API**, dan **Sesi aktif**. Setiap tab hanya menampilkan bagiannya sendiri, jadi Anda tidak perlu menggulir jauh. Tab yang terbuka tercatat di alamat halaman (misalnya `/settings/account?tab=security`), sehingga tetap terbuka setelah halaman dimuat ulang dan bisa dibagikan sebagai tautan. Tab juga dapat dipindah dengan tombol panah kiri/kanan. Di sebelah kiri ada menu **Pengaturan** (**Akun**, **Perintah**, **Atribut terhitung**, **Kalender**, **Notifikasi**, dan seterusnya); menu yang tidak boleh Anda buka tidak ditampilkan.

![Halaman Pengaturan Akun](img/02-akun.png)

*Gambar 2.6 — Halaman **Akun**: menu Pengaturan di kiri, deretan tab di atas, dan tab **Profil** yang sedang terbuka.*

![Tab Keamanan di halaman Akun](img/02-akun-keamanan.png)

*Gambar 2.7 — Tab **Keamanan**: kartu **Kata sandi** dan **Autentikasi dua faktor**.*

> **Hak akses:** Semua pengguna, termasuk **Pemirsa** dan akun **Baca saja**, dapat mengubah profil, kata sandi, preferensi, 2FA, token, dan sesi milik sendiri.

### Profil

| Isian | Keterangan |
|---|---|
| **Nama** | Wajib. Nama yang tampil di menu akun, daftar pengguna, dan log audit. |
| **Telepon** | Opsional. |
| **Email** | Hanya dapat dibaca. Keterangan di bawahnya: **Email masuk hanya dapat diubah oleh administrator.** |

Klik **Simpan** di kartu **Profil** untuk menyimpan; muncul pemberitahuan **Tersimpan**.

### Kata sandi

#### Langkah-langkah: mengganti kata sandi

1. Buka tab **Keamanan**. Di kartu **Kata sandi**, isi **Kata sandi saat ini**.
2. Isi **Kata sandi baru** dan ulangi di **Konfirmasi kata sandi baru**. Panjang minimal tertulis di keterangan kartu (bawaan server: 10 karakter).
3. Klik **Ubah kata sandi**. Muncul pemberitahuan **Kata sandi diubah**.

Anda tetap masuk di peramban ini, tetapi **semua sesi lain akan keluar** dan harus masuk lagi dengan kata sandi baru.

> **Catatan:** Pesan **Kata sandi tidak sama.** berarti isi konfirmasi berbeda dengan kata sandi baru. Bila kata sandi saat ini salah, isian tersebut ditandai merah.

### Preferensi

Tab **Preferensi** mengatur tampilan TrackCore khusus untuk akun Anda. Preferensi disimpan di server, sehingga ikut terbawa saat Anda masuk dari komputer atau ponsel lain.

![Kartu Preferensi](img/02-preferensi.png)

*Gambar 2.8 — Kartu **Preferensi**: bahasa, zona waktu, satuan, tema, dan tampilan peta (gaya peta, peta abu-abu, penanda kendaraan).*

| Isian | Pilihan | Keterangan |
|---|---|---|
| **Bahasa** | **English**, **Bahasa Indonesia** | Bahasa antarmuka. Juga menentukan bahasa email pengaturan ulang kata sandi. |
| **Zona waktu** | Nama zona IANA, misalnya `Asia/Jakarta` (WIB), `Asia/Makassar` (WITA), `Asia/Jayapura` (WIT) | Ketik untuk mencari. Semua waktu di layar, laporan, dan ekspor ditampilkan dalam zona ini. Nama yang tidak dikenal ditandai **Zona waktu tidak dikenal.** |
| **Satuan kecepatan** | **Kilometer per jam (km/j)**, **Mil per jam (mph)**, **Knot (kn)** | Untuk kecepatan di peta, riwayat, dan laporan. |
| **Satuan jarak** | **Kilometer (km)**, **Mil (mi)**, **Mil laut (nmi)** | Untuk jarak tempuh dan odometer. |
| **Satuan volume** | **Liter (L)**, **Galon AS**, **Galon imperial** | Untuk bahan bakar. |
| **Format koordinat** | **Derajat desimal**, **Derajat, menit desimal**, **Derajat, menit, detik** | Contoh posisi BSD City: `-6.301230, 106.652340` (derajat desimal), `6° 18.074′ S, 106° 39.140′ E` (derajat, menit desimal), atau `6° 18′ 4.4″ S, 106° 39′ 8.4″ E` (derajat, menit, detik). |
| **Tema** | **Sistem**, **Terang**, **Gelap** | **Sistem** mengikuti pengaturan terang/gelap komputer atau ponsel Anda. |

#### Langkah-langkah: mengubah preferensi

1. Ubah isian yang diinginkan, misalnya **Zona waktu** menjadi `Asia/Makassar` untuk tim di cabang Makassar.
2. Klik **Simpan preferensi** di bagian bawah kartu. Muncul pemberitahuan **Tersimpan** dan tampilan langsung menyesuaikan.

> **Tips:** Server selalu menyimpan data dalam satuan metrik dan waktu UTC. Mengganti satuan atau zona waktu hanya mengubah **tampilan**, tidak mengubah data. Dua pengguna dengan preferensi berbeda melihat data yang sama dengan satuan masing-masing.

#### Tampilan peta

Di bagian bawah kartu **Preferensi** ada pengaturan peta. Berbeda dengan isian di atas, pengaturan peta **langsung berlaku dan tersimpan** begitu diklik, tanpa perlu **Simpan preferensi**.

| Isian | Keterangan |
|---|---|
| **Gaya peta** | Peta dasar bawaan Anda. Pilihan bawaan: **Standar**, **Klasik**, **Terang**, **Gelap**, **Liberty 3D**, **Cerah**, **Navigasi cerah**, **Satelit**, **Topografi** (daftar bisa berbeda bila administrator mengubahnya). Gaya yang aktif diberi tanda centang. |
| **Peta abu-abu** | Mengubah peta menjadi hitam-putih agar ikon kendaraan lebih menonjol. Hanya tampil untuk gaya peta berbasis ubin (*tile*), sesuai keterangannya: **Berlaku untuk gaya peta berbasis ubin.** |
| **Penanda kendaraan** | **Panah arah** (panah yang menunjuk arah gerak) atau **Ikon kendaraan** (ikon sesuai kategori kendaraan). |

Pengaturan yang sama juga dapat diubah langsung dari kontrol lapisan di peta. Penjelasan lengkap setiap gaya peta, peta abu-abu, dan ikon kendaraan ada di [Bab 05 — Gaya peta & ikon](05-gaya-peta-ikon.md).

### Token API

Token API adalah "kata sandi khusus" untuk skrip dan aplikasi lain (misalnya sistem ERP, dasbor BI, atau integrasi gudang) agar dapat membaca atau mengubah data TrackCore **dengan izin akun Anda**. Token berawalan `tct_`. Siapa pun yang memegang token dapat bertindak atas nama Anda, jadi perlakukan seperti kata sandi.

Kartu **Token API** menampilkan daftar token Anda. Setiap baris berisi nama token, awalan token (misalnya `tct_HGxZYZ…`), tanggal **Kedaluwarsa**, dan **Terakhir dipakai** (atau **Belum pernah**). Bila belum ada token, tertulis **Tidak ada token API**.

#### Langkah-langkah: membuat token API

1. Di kartu **Token API**, klik **Buat token**.
2. Isi **Nama token** yang menjelaskan kegunaannya, misalnya `Integrasi ERP Gudang Serpong`.
3. Bila perlu, isi **Kedaluwarsa pada** (tanggal dan jam, dalam zona waktu preferensi Anda). Kosongkan untuk memakai masa berlaku maksimum server (bawaan **1 tahun**, `security.tokenMaxTtl`). Tanggal harus di masa depan dan tidak boleh melebihi batas maksimum tersebut.
4. Klik **Buat**.

![Dialog Buat token](img/02-token-buat.png)

*Gambar 2.9 — Dialog **Buat token** dengan Nama token dan Kedaluwarsa pada.*

5. Dialog menampilkan peringatan **Salin token ini sekarang. Token tidak akan ditampilkan lagi.** beserta nilai token lengkap. Klik tombol salin di sebelah kanan, lalu tempelkan ke konfigurasi aplikasi tujuan atau pengelola kata sandi.
6. Klik **Tutup**.

![Token yang baru dibuat](img/02-token-dibuat.png)

*Gambar 2.10 — Token baru hanya ditampilkan satu kali (nilai token disamarkan di gambar ini).*

> **Perhatian:** Nilai token lengkap **tidak dapat dilihat lagi** setelah dialog ditutup. Server hanya menyimpan sidik token, bukan token aslinya. Bila token hilang, cabut lalu buat token baru.

Ketentuan lain:

- token membawa izin akun Anda saat dipakai; bila peran atau izin Anda berubah, token ikut berubah;
- token hanya dapat dibuat dari sesi peramban yang sudah masuk (token tidak dapat membuat token lain);
- satu akun paling banyak memiliki 100 token;
- token yang kedaluwarsa tidak berlaku lagi dan dihapus otomatis 30 hari kemudian.

Untuk penggunaan teknis (header `Authorization: Bearer tct_…`, atau aplikasi Traccar Manager), lihat [Bab 20](20-migrasi-traccar.md).

#### Langkah-langkah: mencabut token API

1. Di kartu **Token API**, klik ikon tempat sampah di baris token yang ingin dicabut.
2. Dialog **Cabut token?** menjelaskan bahwa integrasi yang memakainya langsung berhenti bekerja.
3. Klik **Cabut**. Token langsung tidak berlaku, termasuk sambungan langsung (WebSocket) yang sedang memakainya.

> **Tips:** Buat satu token per integrasi dengan nama yang jelas. Bila satu integrasi bermasalah atau vendornya berganti, Anda cukup mencabut token itu tanpa mengganggu integrasi lain.

### Sesi aktif

Kartu **Sesi aktif** menampilkan peramban dan perangkat yang sedang masuk ke akun Anda. Setiap baris berisi identitas peramban (*user agent*), **Alamat IP**, dan **Terakhir aktif**. Sesi yang sedang Anda pakai diberi label **Sesi ini**.

#### Langkah-langkah: mengeluarkan sesi lain

1. Cari baris sesi yang tidak Anda kenal atau tidak dipakai lagi, misalnya komputer ruang kontrol lama.
2. Klik **Keluarkan sesi** di baris tersebut.
3. Pada dialog konfirmasi (**Keluarkan sesi ini? Perangkat tersebut harus masuk kembali.**), klik **Cabut**.

Sesi yang sedang Anda pakai tidak memiliki tombol **Keluarkan sesi**; gunakan **Keluar** di menu akun.

> **Perhatian:** Bila Anda menemukan sesi dari lokasi atau perangkat yang tidak dikenal, keluarkan sesi tersebut lalu **segera ganti kata sandi**. Mengganti kata sandi otomatis mengeluarkan semua sesi lain.

## Ringkasan

- Masuk dengan email dan kata sandi; bila 2FA aktif, lanjutkan dengan kode 6 digit dari aplikasi autentikator.
- **Email atau kata sandi salah.** juga muncul untuk akun nonaktif, kedaluwarsa, atau tenant yang ditangguhkan. Terlalu banyak gagal membuat email terkunci sementara (bawaan 15 menit).
- **Lupa kata sandi?** mengirim tautan sekali pakai yang berlaku 1 jam (memerlukan email server yang sudah diatur).
- SSO dan pendaftaran mandiri hanya tampil bila diaktifkan administrator.
- **Pengaturan → Akun**: profil, kata sandi, preferensi (bahasa, zona waktu, satuan, format koordinat, tema, peta), 2FA, token API (ditampilkan sekali), dan sesi aktif.

## Lihat juga

- [Bab 05 — Gaya peta & ikon](05-gaya-peta-ikon.md)
- [Bab 18 — Pengguna, izin & tenant](18-pengguna-izin-tenant.md)
- [Bab 20 — Migrasi dari Traccar & kompatibilitas](20-migrasi-traccar.md)
- [Lampiran D — Konfigurasi](lampiran-d-konfigurasi.md) (`security.*`, `oidc.*`)
