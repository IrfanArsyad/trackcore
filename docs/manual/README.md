# Buku Manual TrackCore

**Panduan pengguna platform pelacakan GPS TrackCore — edisi Bahasa Indonesia**

![Tampilan armada TrackCore](img/00-tampilan-utama.png)

TrackCore adalah platform pelacakan GPS yang dipasang di server Anda sendiri. Satu program server (Go) dengan antarmuka web yang sudah tertanam, ditambah basis data PostgreSQL/PostGIS, menggantikan Traccar 6.17.0: alat GPS yang sama, protokol yang sama, laporan dan notifikasi yang sama, dengan tampilan baru, pemisahan antar-organisasi (tenant), dan pengamanan perintah berisiko.

Buku ini ditulis untuk tim operasional: **operator dan dispatcher**, **manajer armada**, dan **administrator sistem**. Isinya praktis — langkah demi langkah sesuai tampilan antarmuka berbahasa Indonesia.

---

## Daftar isi

### Bagian 1 — Mengenal dan memasang

| Bab | Judul | Untuk |
|---|---|---|
| [00](00-pendahuluan.md) | Pendahuluan: apa itu TrackCore, arsitektur, peran pengguna, status koneksi vs status gerak | Semua |
| [01](01-instalasi.md) | Instalasi & setup awal: Docker Compose, wizard setup, administrator pertama, TLS & port GPS, cadangan awal | Administrator sistem |
| [02](02-akun-preferensi.md) | Masuk, akun & preferensi: login, 2FA, reset kata sandi, SSO, bahasa, zona waktu, satuan, tema, token API, sesi | Semua |
| [03](03-perangkat-gps.md) | Menghubungkan perangkat GPS: tambah perangkat, IMEI, kategori & ikon, grup, atribut, impor CSV, konfigurasi alat, Traccar Client/OsmAnd | Administrator, manajer |

### Bagian 2 — Pemantauan sehari-hari

| Bab | Judul | Untuk |
|---|---|---|
| [04](04-tampilan-armada.md) | Tampilan armada: daftar & peta langsung, cari/filter, favorit, ikuti kendaraan, kartu detail, tampilan ponsel | Semua |
| [05](05-gaya-peta-ikon.md) | Gaya peta & ikon kendaraan: 9 gaya peta, peta abu-abu, peta gelap, panah vs ikon, katalog peta & mode offline | Semua, administrator |
| [06](06-riwayat-putar-ulang.md) | Riwayat & putar ulang: rentang waktu, warna kecepatan, timeline, titik berhenti, ekspor GPX/KML/CSV/GeoJSON | Semua |
| [07](07-perjalanan-berhenti.md) | Perjalanan & berhenti: logika deteksi, idle vs parkir, ringkasan | Semua |
| [08](08-aktivitas-event.md) | Aktivitas / event: jenis peristiwa dan alarm, filter, detail | Semua |

### Bagian 3 — Lokasi, peringatan, dan kendali

| Bab | Judul | Untuk |
|---|---|---|
| [09](09-geofence-poi.md) | Geofence & POI: menggambar zona, batas kecepatan, kalender, penetapan, kunjungan, impor GeoJSON, lapisan peta | Operator, manajer |
| [10](10-notifikasi.md) | Notifikasi: aturan, kanal (web, push, email, Telegram, SMS, webhook, dll.), template, uji kirim, riwayat pengiriman | Operator, manajer |
| [11](11-perintah.md) | Perintah ke perangkat: jenis per protokol, perintah tersimpan, perintah berisiko & persetujuan, antrean | Operator, administrator |

### Bagian 4 — Operasional armada

| Bab | Judul | Untuk |
|---|---|---|
| [12](12-pengemudi.md) | Pengemudi: identifikasi RFID/iButton, riwayat pengemudi | Manajer |
| [13](13-perawatan.md) | Perawatan: jadwal berdasarkan jarak, jam mesin, tanggal; menyelesaikan & riwayat | Manajer |
| [14](14-pesanan.md) | Pesanan: alur status pesanan | Operator, manajer |
| [15](15-laporan.md) | Laporan: 12 jenis laporan, CSV/XLSX, laporan latar belakang, jadwal email | Manajer |
| [16](16-atribut-kalender-telemetri.md) | Atribut terhitung (CEL, konversi JEXL), kalender iCal, telemetri & kalibrasi sensor | Administrator, manajer |
| [17](17-berbagi-penerusan-media.md) | Berbagi lokasi (tautan publik), penerusan data ke sistem lain, media/foto | Operator, administrator |

### Bagian 5 — Administrasi

| Bab | Judul | Untuk |
|---|---|---|
| [18](18-pengguna-izin-tenant.md) | Pengguna, izin & tenant: peran, batasan akun, menautkan izin, organisasi | Administrator, manajer |
| [19](19-administrasi-server.md) | Administrasi server: pengaturan, protokol & port, koneksi, inspeksi paket, modul, audit, kesehatan, tugas, cadangan | Administrator server |
| [20](20-migrasi-traccar.md) | Migrasi dari Traccar & kompatibilitas: impor basis data, konversi traccar.xml, Traccar Manager/Client | Administrator sistem |
| [21](21-operasional.md) | Operasional: cadangan terjadwal, upgrade/rollback, monitoring, retensi data, mode offline, kapasitas | Administrator sistem |
| [22](22-simulator.md) | Simulator & uji coba tanpa alat | Administrator, pelatih |
| [23](23-asisten-ai.md) | Asisten AI (opsional): pemakaian, pengaturan penyedia, privasi | Semua, administrator |
| [24](24-pemecahan-masalah.md) | Pemecahan masalah & FAQ | Semua |

### Lampiran

| | Judul |
|---|---|
| [A](lampiran-a-protokol.md) | Daftar protokol & port lengkap |
| [B](lampiran-b-event-alarm.md) | Jenis peristiwa & alarm |
| [C](lampiran-c-glosarium.md) | Glosarium |
| [D](lampiran-d-konfigurasi.md) | Referensi singkat konfigurasi |

---

## Cara membaca buku ini

Buku ini dapat dibaca langsung di TrackCore lewat menu **Sistem → Panduan**, lengkap dengan pencarian teks (lihat [Bab 00](00-pendahuluan.md#membaca-panduan-di-aplikasi)).

**Jalur belajar yang disarankan:**

- **Operator / dispatcher**: Bab 00 → 02 → 04 → 05 → 06 → 07 → 08 → 09 → 10 → 24.
- **Manajer armada**: jalur operator, ditambah Bab 11–18.
- **Administrator sistem**: Bab 00 → 01 → 03 → 18 → 19 → 21, lalu 20 bila bermigrasi dari Traccar, dan Lampiran A & D.

**Konvensi penulisan:**

| Penulisan | Arti |
|---|---|
| **Simpan** | Label tombol, menu, atau isian, persis seperti di layar berbahasa Indonesia. |
| **Pengaturan → Akun** | Urutan menu yang diklik. |
| `tracking.offlineTimeout` | Nama pengaturan, perintah, atau teks yang diketik apa adanya. |
| **Langkah-langkah** | Prosedur bernomor yang diikuti berurutan. |
| > **Tips:** | Saran dan jalan pintas. |
| > **Perhatian:** | Hal yang berisiko atau mudah salah. |
| > **Hak akses:** | Siapa yang boleh melakukan tindakan tersebut (lihat tabel peran di [Bab 00](00-pendahuluan.md#peran-pengguna-dan-hak-akses)). |
| > **Catatan:** | Informasi tambahan. |

**Satuan dan waktu:** buku ini memakai satuan metrik (km, km/j, meter, liter) dan Waktu Indonesia Barat (WIB). Setiap pengguna dapat mengganti satuan dan zona waktu di **Pengaturan → Akun**.

**Tentang gambar layar:** gambar diambil dari server demo berisi enam kendaraan contoh di sekitar Tangerang Selatan (tenant "Demo Fleet Tangerang Selatan"). Data demo berasal dari hari sebelumnya, sehingga kendaraan tampil **Offline**; itu wajar. Data bernama "Contoh Manual – …" dibuat sementara hanya untuk gambar. Gambar Asisten AI memakai respons tiruan (asisten tidak diaktifkan di server demo), contoh isi lonceng notifikasi diisi langsung di peramban, dan gambar penyiapan 2FA diambil dengan akun uji sementara. Tampilan di server Anda dapat sedikit berbeda (warna, versi, menu yang dinonaktifkan administrator). Gambar dibuat ulang secara otomatis dengan skrip `npm run manual:screenshots` di folder `web/` (lihat `web/e2e/manual/screenshots.spec.ts`).

**Batasan yang diungkapkan terbuka:** protokol alat telah diuji terhadap data uji resmi Traccar tetapi belum terhadap alat fisik; target kinerja tercapai sampai 5.000 perangkat di server uji, belum untuk 10.000. Rinciannya di [Bab 00](00-pendahuluan.md#batasan-yang-perlu-diketahui) dan [Bab 21](21-operasional.md).

---

TrackCore — Apache License 2.0. Mengandung kode turunan Traccar (Apache-2.0). Data peta © kontributor OpenStreetMap dan penyedia lain sesuai atribusi di peta.
