# Bab 12 — Pengemudi

Di bab ini Anda akan belajar mendaftarkan **pengemudi** beserta kartu **RFID** atau kunci **iButton** mereka, memahami bagaimana TrackCore mengenali siapa yang sedang mengemudikan kendaraan, melihat **riwayat kendaraan** yang pernah dikemudikan seorang pengemudi, dan memanfaatkan peristiwa **Pengemudi berganti** untuk notifikasi.

## Konsep dasar

Banyak alat GPS dapat dipasangi pembaca kartu RFID atau iButton (kunci kecil berbentuk koin). Saat pengemudi menempelkan kartunya, alat mengirim **kode pengenal** bersama data posisi. TrackCore lalu:

1. membaca kode pengenal dari data posisi (alat biasanya melaporkannya sebagai `driverUniqueId`, `rfid`, `iButton`, atau `card`);
2. mencocokkan kode itu dengan **Pengenal (RFID / iButton)** atau **Pengenal alternatif** milik pengemudi yang terdaftar;
3. mencatat bahwa pengemudi tersebut sedang mengemudikan kendaraan itu (**riwayat kendaraan**);
4. bila pengemudi berbeda dari sebelumnya, membuat peristiwa **Pengemudi berganti**.

Kode yang belum terdaftar tetap disimpan apa adanya di data posisi, sehingga Anda bisa mendaftarkannya belakangan.

> **Catatan:** Kartu RFID hanya bisa dibaca jika alat GPS Anda memang mendukung pembaca kartu dan protokolnya mengirim kode tersebut. Periksa spesifikasi alat dan [Lampiran A](lampiran-a-protokol.md).

## Halaman Pengemudi

Buka **Armada → Pengemudi**. Daftar pengemudi memiliki kolom **Nama**, **Pengenal (RFID / iButton)**, **Pengenal alternatif**, dan **Atribut**. Kolom **Cari** menyaring berdasarkan nama atau pengenal.

![Halaman Pengemudi](img/12-pengemudi.png)

*Gambar 12.1 — Daftar pengemudi dengan tombol **Pengemudi baru** di kanan atas. Contoh: "Contoh Manual – Budi Santoso" dengan pengenal CM00A1B2C3 dan atribut `phone`.*

> **Hak akses:** Semua peran dapat melihat pengemudi yang ditautkan kepadanya. Menambah, mengubah, menghapus, dan menautkan: Administrator, Manajer, Operator (bukan akun **Baca saja**).

## Menambah pengemudi

### Langkah-langkah: menambah pengemudi

1. Buka **Armada → Pengemudi**, lalu klik **Pengemudi baru** (atau tombol **Tambah** di header → **Pengemudi**).
2. Isi **Nama**, misalnya "Budi Santoso".
3. Isi **Pengenal (RFID / iButton)** dengan kode kartu utama pengemudi, persis seperti yang dilaporkan alat, misalnya `0012345678`.
4. Opsional: isi **Pengenal alternatif** bila pengemudi punya kartu cadangan atau kunci iButton lain. Pisahkan dengan koma.
5. Opsional: tambahkan **Atribut**, misalnya `phone` = `+62 812 3456 7890` atau `sim` = `B 1234567`.
6. Klik **Simpan**.

![Formulir Pengemudi baru](img/12-form-pengemudi.png)

*Gambar 12.2 — Formulir **Pengemudi baru**: **Nama**, **Pengenal (RFID / iButton)**, **Pengenal alternatif**, dan **Atribut**.*

| Isian | Keterangan |
|---|---|
| **Nama** | Nama pengemudi. Wajib. |
| **Pengenal (RFID / iButton)** | Kode utama yang dilaporkan alat saat pengemudi melakukan identifikasi. Wajib, tanpa spasi, unik di organisasi Anda. |
| **Pengenal alternatif** | Kartu RFID atau kunci iButton lain milik pengemudi yang sama, dipisahkan koma. Maksimal 20. Tidak boleh sama dengan pengenal pengemudi lain (huruf besar/kecil dianggap sama). |
| **Atribut** | Data tambahan bebas (nomor telepon, nomor SIM, dsb.). |

> **Tips:** Cara termudah mengetahui kode kartu: minta pengemudi menempelkan kartunya di kendaraan. Kode yang belum terdaftar tampil di samping ikon orang pada daftar kendaraan di **Tampilan armada** ([Bab 04](04-tampilan-armada.md)), dan tercatat di atribut posisi pada laporan **Posisi** ([Bab 15](15-laporan.md)). Salin kode tersebut apa adanya.

> **Catatan:** Untuk kode berupa angka, TrackCore menyeragamkan format angkanya sebelum mencocokkan, sehingga perbedaan penulisan angka dari alat tidak menghalangi pencocokan.

## Menautkan pengemudi ke kendaraan atau grup

Pengemudi dapat ditautkan ke perangkat atau grup tertentu, misalnya semua pengemudi pool Pamulang ditautkan ke grup armada Pamulang. Penautan menentukan pengemudi mana yang terkait dengan kendaraan tersebut dan siapa yang dapat melihat datanya.

### Langkah-langkah: menautkan pengemudi

1. Di daftar pengemudi, klik menu tiga titik pada baris pengemudi.
2. Pilih **Tetapkan ke perangkat & grup**.
3. Centang perangkat dan/atau grup (grup mencakup subgrupnya), lalu klik **Simpan**.

Penautan juga bisa dilakukan dari **Armada → Perangkat** → menu baris → **Koneksi** → tab **Pengemudi**.

> **Catatan:** Pengenalan kartu RFID/iButton berlaku untuk semua kendaraan di organisasi Anda. Kartu Budi tetap dikenali walaupun ia menempelkannya di kendaraan yang tidak ditautkan kepadanya.

## Melihat siapa yang sedang mengemudi

Di **Tampilan armada**, daftar kendaraan dan kartu detail menampilkan ikon orang beserta **nama pengemudi** bila posisi terakhir kendaraan membawa kode pengemudi, diikuti kode kartunya, misalnya "Budi Santoso CM00A1B2C3" (di kartu detail: "Budi Santoso (CM00A1B2C3)"). Jika kodenya belum terdaftar, yang tampil hanya kodenya. Kolom pencarian daftar kendaraan juga mencari nama dan kode pengemudi.

> **Catatan:** Banyak alat hanya mengirim kode saat kartu ditempel. Pada posisi berikutnya kode tidak ikut, sehingga nama pengemudi bisa hilang dari daftar walaupun pengemudinya belum berganti. Untuk mengetahui siapa yang sedang mengemudi secara pasti, gunakan **Riwayat kendaraan** (baris bertanda **Saat ini**).

## Riwayat kendaraan pengemudi

### Langkah-langkah: melihat riwayat kendaraan

1. Di daftar pengemudi, klik menu tiga titik pada baris pengemudi.
2. Pilih **Riwayat kendaraan**.
3. Dialog **Kendaraan yang dikemudikan <nama>** terbuka dengan rentang bawaan **7 hari terakhir**. Ubah rentang waktu bila perlu (maksimal 366 hari).
4. Tabel menampilkan **Perangkat**, **Dari**, **Sampai**, dan **Durasi**. Baris yang masih berlangsung bertanda **Saat ini** di kolom **Sampai**.

Jika kosong, dialog menampilkan **Tidak ada penugasan kendaraan pada periode ini** — riwayat hanya tercatat saat alat melaporkan pengenal pengemudi tersebut. Riwayat hanya mencakup kendaraan yang dapat Anda lihat.

Cara riwayat dicatat:

- Saat posisi dengan pengemudi **berbeda** tiba, catatan pengemudi sebelumnya di kendaraan itu ditutup dan catatan baru dibuka.
- Posisi **tanpa** data pengemudi tidak mengubah riwayat. Jadi jika alat hanya mengirim kode saat kartu ditempel, pengemudi tetap dianggap mengemudi sampai kartu lain ditempel.
- Posisi lama yang baru terkirim belakangan (misalnya setelah alat lama tanpa sinyal) tidak mengubah riwayat yang sudah tercatat.

## Peristiwa Pengemudi berganti

Setiap pergantian pengemudi pada sebuah kendaraan menghasilkan peristiwa **Pengemudi berganti**. Peristiwa ini:

- tampil di halaman **Aktivitas** ([Bab 08](08-aktivitas-event.md));
- dapat dijadikan aturan notifikasi, misalnya mengirim pesan Telegram ke supervisor setiap kali pengemudi berganti di "Pickup Ciputat 05" ([Bab 10](10-notifikasi.md)). Templat bawaannya berbunyi "Pengemudi <nama> berganti di <kendaraan> pada <waktu>";
- dapat diteruskan ke sistem lain melalui **Penerusan data** ([Bab 17](17-berbagi-penerusan-media.md)).

Data pengemudi juga dipakai laporan **Pengemudi** di [Bab 15](15-laporan.md).

## Ringkasan

- Daftarkan setiap pengemudi dengan **Pengenal (RFID / iButton)** utama dan, bila ada, **Pengenal alternatif** (maksimal 20).
- Kode dari alat dicocokkan otomatis; pergantian pengemudi dicatat sebagai riwayat dan peristiwa **Pengemudi berganti**.
- **Riwayat kendaraan** menunjukkan kendaraan yang dikemudikan seorang pengemudi dalam periode tertentu.
- Daftar kendaraan menampilkan nama pengemudi (dan kode kartunya) selama posisi terakhir membawa kode pengemudi.

## Lihat juga

- [Bab 03 — Perangkat GPS](03-perangkat-gps.md)
- [Bab 10 — Notifikasi](10-notifikasi.md)
- [Bab 15 — Laporan](15-laporan.md)
