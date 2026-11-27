# Bab 05 — Gaya peta & ikon kendaraan

TrackCore menyediakan beberapa **gaya peta** (peta dasar / *basemap*) yang dapat dipilih setiap pengguna, mulai dari peta jalan standar, peta navigasi berwarna cerah, peta gelap untuk ruang kontrol, sampai citra satelit. Penanda kendaraan juga dapat ditampilkan sebagai **panah arah** atau **ikon kendaraan** sesuai kategorinya. Di bab ini Anda belajar memilih gaya peta, memakai mode abu-abu dan tema gelap, mengatur ikon kendaraan, dan (untuk administrator) menambah atau mematikan gaya peta, termasuk peta *offline* di jaringan tertutup.

> **Hak akses:** Semua pengguna dapat memilih gaya peta dan gaya penanda untuk dirinya sendiri, termasuk akun **Pemirsa** dan akun **Baca saja**. Mengubah ikon (kategori) sebuah perangkat memerlukan hak ubah perangkat ([Bab 03](03-perangkat-gps.md)). Menambah atau mematikan gaya peta dilakukan oleh administrator sistem lewat berkas konfigurasi atau **Pengaturan server** ([Bab 19](19-administrasi-server.md)).

## Di mana gaya peta dipilih?

Ada dua tempat, keduanya menyimpan pilihan yang sama ke akun Anda (berlaku di semua komputer tempat Anda masuk):

1. **Kontrol lapisan di peta** — tombol **Lapisan peta** di kanan atas peta pada halaman **Tampilan armada** (dan halaman peta lain).
2. **Pengaturan → Akun**, bagian preferensi peta.

![Kontrol lapisan peta](img/05-kontrol-lapisan.png)

*Gambar 5.1 — Tombol **Lapisan peta** membuka panel pilihan gaya peta.*

![Panel lapisan peta](img/05-popover-lapisan.png)

*Gambar 5.2 — Isi panel: **Gaya peta**, **Peta abu-abu**, **Penanda kendaraan**, dan **Lapisan tambahan**.*

### Langkah-langkah: mengganti gaya peta dari peta

1. Buka **Tampilan armada**.
2. Klik tombol **Lapisan peta** (ikon tumpukan lapisan) di kanan atas peta.
3. Pada bagian **Gaya peta**, klik salah satu kotak contoh warna, misalnya **Navigasi cerah**. Kotak yang aktif bertanda centang.
4. Peta langsung berganti. Penanda kendaraan, geofence, POI dan rute tetap tampil di atas peta baru.
5. Tekan **Esc** atau klik di luar panel untuk menutupnya.

Pilihan langsung disimpan ke akun Anda. Bila penyimpanan gagal (misalnya koneksi terputus), peta kembali ke gaya sebelumnya dan muncul pesan kesalahan.

> **Tips:** Pada panel **Gaya peta** Anda dapat memakai papan ketik: fokuskan salah satu kotak lalu tekan tombol panah untuk berpindah gaya, **Home**/**End** untuk gaya pertama/terakhir.

### Langkah-langkah: mengganti gaya peta dari pengaturan akun

1. Klik menu akun di bagian bawah sidebar, lalu **Pengaturan akun** (atau buka **Pengaturan → Akun**).
2. Gulir ke bagian **Gaya peta**.
3. Pilih gaya peta, atur **Peta abu-abu** (hanya muncul untuk gaya berbasis ubin) dan **Penanda kendaraan**.

![Preferensi peta di pengaturan akun](img/05-preferensi-peta.png)

*Gambar 5.3 — Preferensi peta di **Pengaturan → Akun**.*

## Daftar gaya peta bawaan

TrackCore membawa 9 gaya peta bawaan yang tidak memerlukan kunci API (*API key*). Ada dua jenis teknis:

- **Ubin raster** (*raster tiles*) — gambar peta siap jadi berukuran kecil-kecil. Bisa dibuat abu-abu.
- **Vektor** (*vector*) — peta digambar langsung di peramban dari data jalan, sehingga teks tetap tajam di setiap zoom. Tidak terpengaruh tombol abu-abu.

| Gaya di UI | ID konfigurasi | Jenis | Sumber | Zoom maks. | Cocok untuk |
|---|---|---|---|---|---|
| **Standar** | `osm` | Raster | OpenStreetMap | 19 | Pilihan bawaan, peta jalan umum. |
| **Klasik** | `voyager` | Raster | Esri World Street Map | 19 | Tampilan familier mirip peta navigasi populer (palet ala Google Maps). |
| **Terang** | `positron` | Vektor | OpenFreeMap | 20 | Latar pucat dan tenang; penanda kendaraan paling menonjol. |
| **Gelap** | `dark` | Vektor | OpenFreeMap | 20 | Ruang kontrol, layar besar, shift malam. |
| **Liberty 3D** | `liberty` | Vektor | OpenFreeMap | 20 | Peta detail dengan bangunan; bagus di zoom dekat perkotaan. |
| **Cerah** | `bright` | Vektor | OpenFreeMap | 20 | Peta berwarna kontras dengan banyak label jalan. |
| **Navigasi cerah** | `vivid` | Vektor | Gaya buatan TrackCore di atas data OpenFreeMap | 20 | Gaya aplikasi navigasi yang ceria: daratan hangat, air biru cerah, taman hijau mint, jalan putih, jalan tol oranye-kuning. |
| **Satelit** | `satellite` | Raster | Esri World Imagery | 19 | Memeriksa lokasi nyata: gudang, area parkir, kebun, tambang. |
| **Topografi** | `topo` | Raster | OpenTopoMap | 17 | Medan berbukit, perkebunan, area di luar kota (garis kontur). |

Berikut contoh setiap gaya pada area demo di Tangerang Selatan (dengan **Peta abu-abu** dimatikan agar warna asli terlihat).

![Gaya Standar](img/05-peta-osm.png)

*Gambar 5.4 — **Standar** (OpenStreetMap).*

![Gaya Klasik](img/05-peta-voyager.png)

*Gambar 5.5 — **Klasik** (Esri World Street Map): warna dan label yang familier.*

![Gaya Terang](img/05-peta-positron.png)

*Gambar 5.6 — **Terang**: latar pucat, kendaraan mudah terlihat.*

![Gaya Gelap](img/05-peta-dark.png)

*Gambar 5.7 — **Gelap**: untuk ruang kontrol dan malam hari.*

![Gaya Liberty 3D](img/05-peta-liberty.png)

*Gambar 5.8 — **Liberty 3D** pada tampilan seluruh armada.*

![Gaya Liberty 3D zoom dekat](img/05-peta-liberty-dekat.png)

*Gambar 5.9 — **Liberty 3D** saat kendaraan dipilih (zoom dekat): bangunan dan detail jalan terlihat.*

![Gaya Cerah](img/05-peta-bright.png)

*Gambar 5.10 — **Cerah**.*

![Gaya Navigasi cerah](img/05-peta-vivid.png)

*Gambar 5.11 — **Navigasi cerah**: gaya navigasi milik TrackCore.*

![Gaya Navigasi cerah zoom dekat](img/05-peta-vivid-dekat.png)

*Gambar 5.12 — **Navigasi cerah** pada zoom dekat.*

![Gaya Satelit](img/05-peta-satellite.png)

*Gambar 5.13 — **Satelit** (Esri World Imagery).*

![Gaya Topografi](img/05-peta-topo.png)

*Gambar 5.14 — **Topografi** (OpenTopoMap) dengan garis kontur.*

> **Catatan:** Peta dibuka datar dan menghadap utara. Pada gaya vektor (misalnya **Liberty 3D**), tekan tombol **Tampilan 3D** di kanan atas peta, seret dengan klik kanan, atau tekan **Shift** + panah atas/bawah untuk memiringkan peta; bangunan **Liberty 3D** lalu tampil dalam perspektif 3D pada zoom dekat. Tombol kompas **Kembali ke utara dan tampilan datar** mengembalikan tampilan. Gaya raster selalu datar.

![Liberty 3D dalam tampilan 3D](img/05-peta-3d.png)

*Gambar 5.15 — **Liberty 3D** setelah tombol **Tampilan 3D** ditekan (tombol aktif di kanan atas peta, di bawahnya tombol kompas): bangunan tampil sebagai balok 3D.*

> **Catatan:** **Topografi** hanya sampai zoom 17. Bila Anda memperbesar lebih dekat dari batas suatu gaya, ubin tidak menjadi lebih detail.

### Gaya mana yang sebaiknya dipakai?

| Situasi | Saran |
|---|---|
| Dispatcher kantor, pemantauan harian | **Standar** (abu-abu) atau **Terang** — kendaraan berwarna paling menonjol. |
| Layar besar ruang kontrol, shift malam | **Gelap** dengan tema gelap aplikasi. |
| Pengemudi baru / staf yang terbiasa aplikasi navigasi | **Klasik** atau **Navigasi cerah**. |
| Memastikan posisi di dalam area gudang, pool, perkebunan | **Satelit**. |
| Armada di daerah pegunungan atau luar kota | **Topografi**. |

## Peta abu-abu (*grayscale*)

Secara bawaan, gaya peta berbasis ubin (raster) ditampilkan **abu-abu**. Tujuannya agar warna status kendaraan (bergerak, diam, berhenti, offline, alarm) tidak tenggelam di antara warna peta. Sakelar **Peta abu-abu** dengan keterangan **Berlaku untuk gaya peta berbasis ubin.** hanya muncul bila gaya yang aktif adalah raster (**Standar**, **Klasik**, **Satelit**, **Topografi**, dan peta raster tambahan dari administrator). Gaya vektor selalu tampil dengan warna aslinya.

![Standar dalam mode abu-abu](img/05-peta-osm-abu.png)

*Gambar 5.16 — **Standar** dengan **Peta abu-abu** menyala (bawaan). Bandingkan dengan Gambar 5.4.*

**Langkah-langkah: menyalakan/mematikan peta abu-abu**

1. Buka **Lapisan peta** di peta (atau **Pengaturan → Akun**).
2. Pastikan gaya peta raster yang aktif, misalnya **Standar**.
3. Klik sakelar **Peta abu-abu**.

## Peta gelap dan tema gelap

Aplikasi TrackCore memiliki **Tema** **Sistem**, **Terang** dan **Gelap** (menu akun → **Tema**, atau **Pengaturan → Akun**, lihat [Bab 02](02-akun-preferensi.md)). Tema mengatur warna aplikasi; gaya peta diatur terpisah. Untuk ruang kontrol, kombinasikan tema **Gelap** dengan gaya peta **Gelap**.

![Tema gelap dengan peta gelap](img/05-tema-gelap.png)

*Gambar 5.17 — Tema aplikasi **Gelap** dengan gaya peta **Gelap**.*

Gaya peta yang ditandai gelap (**Gelap** dan **Satelit**) otomatis memakai garis tepi dan bayangan penanda kendaraan yang lebih kuat agar tetap terlihat jelas di latar gelap.

## Penanda kendaraan: panah arah atau ikon kendaraan

Pada bagian **Penanda kendaraan** Anda dapat memilih:

- **Panah arah** (bawaan) — lingkaran berwarna sesuai status dengan panah putih yang menunjuk arah gerak. Ringkas dan mudah dibaca saat banyak kendaraan.
- **Ikon kendaraan** — siluet kendaraan dilihat dari atas sesuai **kategori** perangkat (mobil, truk, bus, sepeda motor, dll.), diberi warna status dan diputar sesuai arah gerak. Memudahkan membedakan jenis armada sekilas.

Pilihan ini berlaku untuk peta dan juga ikon di daftar kendaraan.

![Penanda panah arah](img/05-marker-panah.png)

*Gambar 5.18 — **Panah arah**.*

![Penanda ikon kendaraan](img/05-marker-ikon.png)

*Gambar 5.19 — **Ikon kendaraan**: bus, mobil, sepeda motor, dan lainnya tampil dengan siluet masing-masing.*

![Panel dengan ikon kendaraan dipilih](img/05-popover-ikon.png)

*Gambar 5.20 — Memilih **Ikon kendaraan** di panel **Lapisan peta**.*

![Daftar kendaraan dengan ikon](img/05-daftar-ikon.png)

*Gambar 5.21 — Daftar kendaraan juga memakai ikon kategori.*

### Langkah-langkah: memakai ikon kendaraan

1. Klik **Lapisan peta** di peta.
2. Pada **Penanda kendaraan**, pilih **Ikon kendaraan**.
3. Pilihan langsung berlaku dan tersimpan di akun Anda.

### Mengatur ikon per perangkat (kategori)

Ikon yang tampil ditentukan oleh **kategori** perangkat. Kategori dipilih di formulir perangkat, bagian **Ikon kendaraan** ("Ditampilkan di peta dan daftar, diputar sesuai arah perjalanan.").

![Pemilih ikon kendaraan di formulir perangkat](img/03-pilih-ikon.png)

*Gambar 5.22 — Pemilih **Ikon kendaraan** di formulir perangkat.*

**Langkah-langkah: mengganti ikon sebuah kendaraan**

1. Buka **Perangkat** di sidebar.
2. Pada baris perangkat, buka menu tindakan lalu pilih **Ubah** (atau buat perangkat baru dengan tombol tambah).
3. Di bagian **Ikon kendaraan**, klik ikon yang sesuai, misalnya **Truk**.
4. Klik **Simpan**.

Kategori yang tersedia (22): **Bawaan**, **Hewan**, **Sepeda**, **Perahu**, **Bus**, **Mobil**, **Karavan**, **Derek**, **Helikopter**, **Sepeda motor**, **Kendaraan off-road**, **Orang**, **Pikap**, **Pesawat**, **Kapal**, **Traktor**, **Kereta**, **Trem**, **Bus listrik troli**, **Truk**, **Van**, **Skuter**. Perangkat tanpa kategori atau dengan kategori yang tidak dikenal memakai ikon **Bawaan**.

> **Hak akses:** Mengubah kategori memerlukan hak ubah perangkat: bukan **Pemirsa**, bukan akun **Baca saja** atau **Perangkat baca saja**.

> **Catatan:** Nama kategori sama di tabel perangkat dan di pemilih ikon. Lihat [Bab 03](03-perangkat-gps.md).

## Untuk administrator: menambah, mematikan, dan mengganti gaya peta

Daftar gaya peta dikelola administrator sistem. Ada dua cara.

### Cara 1 — Berkas konfigurasi `map.basemaps` (permanen)

Di `config.yaml`, bagian `map`, daftar `basemaps` menentukan gaya apa saja yang bisa dipilih pengguna, dan `defaultBasemap` menentukan gaya bawaan bagi pengguna yang belum memilih. Bila `basemaps` tidak ditulis, katalog bawaan (9 gaya di atas) dipakai.

Setiap entri berisi:

| Kunci | Keterangan |
|---|---|
| `id` | Pengenal tetap (disimpan di preferensi pengguna). Jangan diganti setelah dipakai. |
| `name` | Nama tampilan. Untuk ID bawaan, UI memakai terjemahan Indonesia (misalnya `vivid` → **Navigasi cerah**). |
| `type` | `raster` (template URL ubin XYZ `{z}/{x}/{y}`) atau `vector` (URL berkas gaya MapLibre JSON). |
| `url` | Alamat ubin atau gaya. |
| `attribution` | Teks hak cipta yang wajib tampil di pojok peta. |
| `maxZoom` | Zoom maksimum. |
| `dark` | `true` untuk gaya gelap (penanda diberi garis tepi lebih kuat). |
| `preview` | Warna CSS untuk kotak contoh di pemilih. |
| `origins` | Alamat tambahan yang dimuat gaya vektor (sumber data, font, ikon). Semua alamat otomatis diizinkan dalam kebijakan keamanan peramban (CSP). |
| `disabled` | `true` untuk menyembunyikan gaya tanpa menghapus entrinya. |

Contoh: mematikan **Satelit** dan **Topografi**, lalu menjadikan **Navigasi cerah** sebagai bawaan:

```yaml
map:
  defaultBasemap: vivid
  basemaps:
    - {id: osm, name: Standard, type: raster, url: "https://tile.openstreetmap.org/{z}/{x}/{y}.png", attribution: "© OpenStreetMap contributors", maxZoom: 19, preview: "#e8e4d8"}
    - {id: vivid, name: Vivid navigation, type: vector, url: /map-styles/vivid.json, attribution: "© OpenStreetMap contributors · OpenFreeMap · OpenMapTiles", maxZoom: 20, preview: "#5ec8f2", origins: ["https://tiles.openfreemap.org"]}
    - {id: satellite, name: Satellite, type: raster, url: "https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}", attribution: "Imagery © Esri, Maxar, Earthstar Geographics", maxZoom: 19, dark: true, disabled: true}
```

Perubahan berkas konfigurasi berlaku setelah server dijalankan ulang ([Lampiran D](lampiran-d-konfigurasi.md)).

> **Perhatian:** Bila Anda menulis `basemaps`, hanya entri yang Anda tulis yang tersedia. Salin entri bawaan dari `config/config.example.yaml` untuk gaya yang ingin dipertahankan.

> **Catatan:** Pengguna yang sebelumnya memilih gaya yang kemudian dimatikan otomatis mendapat gaya bawaan.

### Cara 2 — Pengaturan server (tanpa restart)

Di **Admin → Pengaturan server**, kelompok `map`, administrator server dapat mengubah:

- `map.tileUrl` — URL ubin raster. Bila alamatnya tidak ada di katalog, ia tampil sebagai gaya tambahan bernama **Peta**.
- `map.styleUrl` — URL gaya vektor MapLibre. Bila diisi, ia tampil sebagai gaya **Bawaan** di urutan pertama.
- `map.attribution` — teks atribusi untuk gaya tersebut.
- `map.defaultLatitude`, `map.defaultLongitude`, `map.defaultZoom` — posisi awal peta (server demo memakai sekitar Tangerang Selatan).
- `map.layers` — daftar ID gaya peta yang ditawarkan di pemilih, **dalam urutan tersebut** (ID dari `map.basemaps`, ditambah `style`/`tiles` untuk `map.styleUrl`/`map.tileUrl`). Gaya pertama menjadi bawaan bagi pengguna yang belum memilih. Kosong = semua gaya yang aktif. Contoh: `vivid, osm, satellite` hanya menawarkan **Navigasi cerah**, **Standar** dan **Satelit**.
- `map.clustering` — menyalakan/mematikan pengelompokan penanda kendaraan di peta langsung (bawaan menyala; nilai awal dari `map.clustering` di `config.yaml`).

Cara ini berguna untuk menambahkan server ubin internal perusahaan dengan cepat. Lihat [Bab 19](19-administrasi-server.md).

### Peta offline / server ubin sendiri

Untuk lokasi tanpa internet (jaringan tertutup), atau untuk produksi dengan lalu lintas tinggi, gunakan server ubin sendiri:

1. Siapkan server ubin di jaringan lokal, misalnya `http://tiles.lan/{z}/{x}/{y}.png` (raster) atau berkas gaya vektor beserta datanya.
2. Ganti `map.basemaps` sehingga hanya berisi server lokal tersebut (hapus atau `disabled: true` untuk semua entri yang memakai internet), dan atur `defaultBasemap`:

   ```yaml
   map:
     tileUrl: http://tiles.lan/{z}/{x}/{y}.png
     attribution: "© OpenStreetMap contributors"
     defaultBasemap: lokal
     basemaps:
       - {id: lokal, name: Peta kantor, type: raster, url: "http://tiles.lan/{z}/{x}/{y}.png", attribution: "© OpenStreetMap contributors", maxZoom: 19, preview: "#e8e4d8"}
   ```

3. Jalankan ulang server dan pastikan log menampilkan `offlineReady=true` ([Bab 21](21-operasional.md)).

> **Perhatian:** Hanya mengganti `map.tileUrl` tidak cukup untuk mode offline: katalog `basemaps` bawaan tetap menawarkan gaya yang memuat ubin dari internet. Selalu sesuaikan juga `map.basemaps`.

> **Catatan:** Gaya **Navigasi cerah** disajikan oleh server TrackCore sendiri (`/map-styles/vivid.json`), tetapi data jalan, font dan ikonnya tetap diambil dari OpenFreeMap. Untuk offline penuh, siapkan salinan gaya yang menunjuk ke sumber vektor lokal.

Bila server ubin tidak dapat dijangkau, latar peta tampak kosong, tetapi penanda kendaraan, riwayat dan laporan tetap bekerja. Bila sebuah gaya gagal dimuat, peta kembali ke gaya sebelumnya dengan pesan **Gaya peta ini tidak dapat dimuat; kembali ke gaya sebelumnya.**

## Atribusi dan ketentuan penyedia peta

Setiap gaya menampilkan teks atribusi (hak cipta) di pojok peta; jangan disembunyikan.

| Penyedia | Dipakai oleh | Catatan |
|---|---|---|
| OpenStreetMap | **Standar**, data semua gaya vektor dan **Topografi** | Data © kontributor OpenStreetMap (lisensi ODbL). Server ubin publik `tile.openstreetmap.org` memiliki kebijakan penggunaan wajar; untuk produksi gunakan server ubin sendiri atau layanan komersial. |
| OpenFreeMap / OpenMapTiles | **Terang**, **Gelap**, **Liberty 3D**, **Cerah**, **Navigasi cerah** | Layanan ubin vektor gratis tanpa kunci API. |
| Esri | **Klasik**, **Satelit** | Ubin Esri World Street Map dan World Imagery (Maxar, Earthstar Geographics). Periksa ketentuan penggunaan Esri untuk pemakaian komersial bervolume besar. |
| OpenTopoMap | **Topografi** | Lisensi CC-BY-SA; server publik dengan kapasitas terbatas. |

> **Perhatian:** Penyedia publik dapat mengubah atau membatasi layanannya kapan saja. ID gaya di TrackCore tetap sama walaupun penyedia di belakangnya diganti administrator, sehingga preferensi pengguna tidak hilang.

## Ringkasan

- Pilih gaya peta lewat **Lapisan peta** di peta atau di **Pengaturan → Akun**; pilihan tersimpan di akun.
- 9 gaya bawaan: **Standar**, **Klasik**, **Terang**, **Gelap**, **Liberty 3D**, **Cerah**, **Navigasi cerah**, **Satelit**, **Topografi**.
- **Peta abu-abu** hanya untuk gaya raster dan menyala secara bawaan.
- **Penanda kendaraan**: **Panah arah** atau **Ikon kendaraan** sesuai kategori perangkat.
- Administrator mengatur katalog lewat `map.basemaps` / `map.defaultBasemap` (perlu restart) atau `map.tileUrl` / `map.styleUrl` di **Pengaturan server** (langsung), termasuk server ubin offline.

## Lihat juga

- [Bab 04 — Tampilan armada](04-tampilan-armada.md)
- [Bab 03 — Menghubungkan perangkat GPS](03-perangkat-gps.md) (kategori perangkat)
- [Bab 21 — Operasional](21-operasional.md) (mode offline)
- [Lampiran D — Referensi konfigurasi](lampiran-d-konfigurasi.md)
