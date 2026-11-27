# Bab 14 — Pesanan

Di bab ini Anda akan belajar memakai fitur **Pesanan** untuk mencatat pekerjaan pengantaran atau penjemputan, menugaskannya ke kendaraan, memindahkan statusnya dari **Menunggu** sampai **Selesai** (atau **Dibatalkan**), dan melihat **riwayat** setiap perubahan.

## Konsep dasar

Satu **pesanan** mewakili satu pekerjaan, misalnya "Antar paket dari Gudang Serpong ke BSD City". Pesanan memiliki **nomor pesanan** (referensi Anda sendiri, misalnya nomor faktur atau surat jalan), alamat penjemputan dan pengiriman, kendaraan yang ditugaskan, dan **status**.

Alur status pesanan:

```
 Menunggu ──► Ditugaskan ──► Dalam proses ──► Selesai
          ◄──  (lepas kendaraan)

 Menunggu / Ditugaskan / Dalam proses ──► Dibatalkan
```

| Status | Arti | Dapat diubah ke |
|---|---|---|
| **Menunggu** | Pesanan baru, belum ada kendaraan. | **Ditugaskan** (perlu kendaraan), **Dibatalkan** |
| **Ditugaskan** | Kendaraan sudah ditetapkan, pekerjaan belum dimulai. | **Dalam proses**, **Menunggu** (melepas kendaraan), **Dibatalkan** |
| **Dalam proses** | Kendaraan sedang mengerjakan pesanan. | **Selesai**, **Dibatalkan** |
| **Selesai** | Pekerjaan tuntas. Status akhir. | — |
| **Dibatalkan** | Pesanan dibatalkan. Status akhir. | — |

Aturan penting:

- Status **Ditugaskan** dan **Dalam proses** memerlukan kendaraan yang ditugaskan, dan kendaraan itu harus tetap dapat Anda lihat.
- Memilih kendaraan pada pesanan berstatus **Menunggu** otomatis mengubahnya menjadi **Ditugaskan**.
- Mengosongkan kendaraan pada pesanan **Ditugaskan** mengembalikannya ke **Menunggu**. Kendaraan tidak bisa dilepas saat pesanan **Dalam proses**.
- Pesanan berstatus **Selesai** atau **Dibatalkan** tidak dapat diubah lagi.
- Jika sebuah perangkat dihapus, pesanan yang ditugaskan ke perangkat itu kehilangan kendaraannya.

> **Hak akses:** Semua peran dapat melihat pesanan yang dapat diaksesnya; pesanan yang Anda buat otomatis menjadi milik Anda. Agar pengguna lain (misalnya dispatcher shift berikutnya atau akun **Pemirsa** milik pelanggan) dapat melihat pesanan tertentu, Manajer/Administrator menautkannya di **Pengaturan → Pengguna** → menu baris → **Koneksi** → tab **Pesanan** ([Bab 18](18-pengguna-izin-tenant.md)). Membuat, mengubah, mengubah status, dan menghapus pesanan: Administrator, Manajer, Operator (bukan akun **Baca saja**). Menugaskan kendaraan hanya bisa untuk kendaraan yang dapat Anda lihat.

## Halaman Pesanan

Buka **Operasional → Pesanan**. Daftar pesanan memiliki kolom **Nomor pesanan**, **Status**, **Kendaraan yang ditugaskan**, **Alamat penjemputan**, **Alamat pengiriman**, dan **Deskripsi**. Di atas daftar ada filter status (bawaan **Semua**) dan kolom **Cari** yang mencari nomor pesanan, deskripsi, dan alamat.

![Halaman Pesanan](img/14-pesanan.png)

*Gambar 14.1 — Daftar pesanan dengan filter status dan tombol **Pesanan baru**. Contoh: pesanan CM-0001 berstatus **Ditugaskan** ke "Bus Pondok Aren 06", dari "Gudang Serpong, Tangerang Selatan" ke "BSD City, Tangerang Selatan".*

## Membuat pesanan

### Langkah-langkah: membuat pesanan

1. Buka **Operasional → Pesanan**, lalu klik **Pesanan baru** (atau tombol **Tambah** di header → **Pesanan**).
2. Isi **Nomor pesanan**, misalnya `SJ-2026-0112`. Nomor harus unik di organisasi Anda.
3. Opsional: pilih **Kendaraan yang ditugaskan**. Jika diisi, pesanan langsung berstatus **Ditugaskan**; jika dibiarkan **Tidak ada**, statusnya **Menunggu**.
4. Isi **Deskripsi**, misalnya "Antar 12 koli sparepart".
5. Isi **Alamat penjemputan** dan **Alamat pengiriman**, misalnya "Gudang Serpong, Tangerang Selatan" dan "Ruko Bintaro Sektor 9".
6. Opsional: tambahkan **Atribut**, misalnya `pelanggan` = `PT Maju Jaya`.
7. Klik **Simpan**.

![Formulir Pesanan baru](img/14-form-pesanan.png)

*Gambar 14.2 — Formulir **Pesanan baru**: **Nomor pesanan**, **Kendaraan yang ditugaskan**, **Deskripsi**, **Alamat penjemputan**, **Alamat pengiriman**, dan **Atribut**.*

| Isian | Keterangan |
|---|---|
| **Nomor pesanan** | Referensi Anda, misalnya nomor faktur atau surat jalan. Wajib dan unik. |
| **Kendaraan yang ditugaskan** | Kendaraan yang mengerjakan pesanan. Opsional saat membuat. |
| **Deskripsi** | Uraian pekerjaan. |
| **Alamat penjemputan** / **Alamat pengiriman** | Teks alamat bebas. |
| **Atribut** | Data tambahan bebas. |

> **Catatan:** Koordinat penjemputan dan pengiriman (lintang/bujur) hanya dapat diisi melalui API, tidak melalui formulir ini. Pesanan juga tidak ditampilkan di peta; fitur ini berfungsi sebagai daftar kerja dan catatan status.

## Mengubah status pesanan

Klik menu tiga titik pada baris pesanan untuk melihat pilihan **Ubah**, **Ubah status**, **Riwayat**, dan **Hapus**.

![Menu tindakan pesanan](img/14-menu-pesanan.png)

*Gambar 14.3 — Menu tindakan pada baris pesanan: **Ubah**, **Ubah status**, **Riwayat**, dan **Hapus**.*

### Langkah-langkah: mengubah status pesanan

1. Klik menu tiga titik pada baris pesanan, lalu pilih **Ubah status**.
2. Dialog **Ubah status pesanan <nomor>** menampilkan **Status saat ini**.
3. Pilih **Status baru**. Hanya status yang diperbolehkan dari status saat ini yang muncul. Jika pesanan belum punya kendaraan, **Ditugaskan** dan **Dalam proses** tidak tersedia, dan muncul petunjuk **Tetapkan kendaraan pada pesanan sebelum mengubahnya ke ditugaskan atau dalam proses.**
4. Opsional: isi **Catatan**, misalnya "Barang diterima Bpk. Andi di lobi". Catatan disimpan di riwayat pesanan.
5. Klik **Ubah status**.

![Dialog Ubah status pesanan](img/14-ubah-status.png)

*Gambar 14.4 — Dialog **Ubah status pesanan CM-0001**: status saat ini **Ditugaskan**, **Status baru** **Dalam proses**, dan isian **Catatan**.*

Menu **Ubah status** tidak muncul untuk pesanan yang sudah **Selesai** atau **Dibatalkan**.

> **Tips:** Untuk mengganti kendaraan pada pesanan **Ditugaskan**, pilih **Ubah**, ganti **Kendaraan yang ditugaskan**, lalu **Simpan**. Penggantian tercatat di riwayat sebagai **Kendaraan ditetapkan**.

### Contoh alur kerja dispatcher

1. Pagi hari, admin gudang membuat pesanan `SJ-2026-0112` (status **Menunggu**).
2. Dispatcher memilih kendaraan "Pickup Ciputat 05" lewat **Ubah** → status otomatis **Ditugaskan**.
3. Saat pengemudi berangkat, dispatcher memilih **Ubah status** → **Dalam proses**.
4. Setelah barang diterima, dispatcher memilih **Ubah status** → **Selesai** dengan catatan nama penerima.

## Riwayat pesanan

Pilih **Riwayat** pada menu baris pesanan. Dialog **Riwayat pesanan <nomor>** menampilkan garis waktu semua perubahan, terbaru di atas. Setiap entri berisi:

- jenis perubahan: **Dibuat**, **Diperbarui**, **Kendaraan ditetapkan**, **Kendaraan dilepas**, atau **Status diubah**;
- perubahan status, misalnya **Ditugaskan** → **Dalam proses**;
- waktu, nama pengguna yang mengubah, dan kendaraan terkait;
- catatan, bila diisi.

Jika belum ada perubahan, tampil **Belum ada perubahan status**. Semua perubahan pesanan juga tercatat di **Log audit** ([Bab 19](19-administrasi-server.md)).

## Ringkasan

- Alur status: **Menunggu** → **Ditugaskan** → **Dalam proses** → **Selesai**, dengan **Dibatalkan** dari status mana pun yang belum final.
- **Ditugaskan** dan **Dalam proses** memerlukan kendaraan; memilih kendaraan pada pesanan **Menunggu** otomatis menugaskannya.
- Pesanan **Selesai** dan **Dibatalkan** tidak dapat diubah.
- Gunakan **Ubah status** untuk berpindah status (dengan catatan) dan **Riwayat** untuk melacak siapa mengubah apa.

## Lihat juga

- [Bab 04 — Tampilan armada](04-tampilan-armada.md)
- [Bab 07 — Perjalanan & berhenti](07-perjalanan-berhenti.md)
- [Bab 17 — Berbagi lokasi](17-berbagi-penerusan-media.md) (kirim tautan lokasi langsung ke penerima barang)
