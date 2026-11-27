# Lampiran C — Glosarium

Daftar istilah yang dipakai di TrackCore dan di manual ini, diurutkan menurut abjad.

| Istilah | Penjelasan |
|---|---|
| **ACK** (*acknowledgement*) | Balasan "data diterima" dari server ke alat GPS. Banyak alat mengirim ulang data bila tidak menerima ACK. |
| **Akumulator** | Penghitung yang terus bertambah di server: total jarak (odometer) dan jam mesin. Dapat dikoreksi di menu perangkat ([Bab 03](03-perangkat-gps.md)). |
| **Alarm** | Peristiwa khusus yang dikirim alat, misalnya SOS, daya terputus, getaran, atau sabotase. Daftar lengkap di [Lampiran B](lampiran-b-event-alarm.md). |
| **API** | Antarmuka pemrograman untuk menghubungkan sistem lain ke TrackCore. TrackCore punya API asli (`/api/v1`) dan API yang kompatibel dengan Traccar (`/api`). |
| **Atribusi** | Teks hak cipta penyedia peta yang wajib tampil di pojok peta. |
| **Atribut** | Data tambahan berbentuk pasangan kunci–nilai pada perangkat, grup, posisi, dll., misalnya `fuel`, `ignition`, `speedLimit`. |
| **Atribut terhitung** | Atribut yang dihitung server dari data posisi memakai rumus (ekspresi CEL), misalnya mengubah tegangan sensor menjadi liter BBM ([Bab 16](16-atribut-kalender-telemetri.md)). |
| **Basemap / gaya peta** | Peta dasar di bawah penanda kendaraan, misalnya **Standar**, **Satelit**, **Navigasi cerah** ([Bab 05](05-gaya-peta-ikon.md)). |
| **Berhenti** | Status gerak: tidak bergerak dan mesin mati. |
| **Bottom sheet / panel bawah** | Panel yang dapat ditarik naik-turun di tampilan ponsel, berisi daftar dan detail kendaraan. |
| **Cadangan (backup)** | Salinan terenkripsi basis data untuk pemulihan ([Bab 19](19-administrasi-server.md), [Bab 21](21-operasional.md)). |
| **CEL** | *Common Expression Language*, bahasa rumus untuk atribut terhitung di TrackCore. Pengganti JEXL di Traccar. |
| **Cluster** | Gabungan beberapa penanda kendaraan yang berdekatan menjadi satu lingkaran berangka saat peta diperkecil. |
| **CSP** | *Content Security Policy*, aturan keamanan peramban yang membatasi alamat yang boleh dimuat halaman. Alamat penyedia peta otomatis didaftarkan. |
| **CSV / XLSX** | Format berkas tabel. CSV teks sederhana (dibuka di Excel/Sheets), XLSX berkas Excel. |
| **Data lama** | Status gerak untuk kendaraan yang **Offline** atau posisinya lebih tua dari batas waktu offline: posisi terakhir sudah tidak menggambarkan keadaan sekarang. |
| **Diam (mesin hidup)** / *idle* | Status gerak: tidak bergerak tetapi kunci kontak atau mesin menyala. |
| **Docker Compose** | Alat untuk menjalankan beberapa container sekaligus. TrackCore memakai dua container: server dan basis data ([Bab 01](01-instalasi.md)). |
| **Event / peristiwa** | Kejadian yang dicatat server, misalnya masuk geofence, mesin hidup, melebihi kecepatan ([Bab 08](08-aktivitas-event.md)). |
| **Favorit** | Kendaraan yang Anda tandai bintang agar mudah difilter. Disimpan per pengguna. |
| **Fix / fixTime** | Waktu posisi GPS diambil oleh alat (bukan waktu diterima server). |
| **Geocoder / pencarian alamat** | Layanan yang mengubah koordinat menjadi alamat jalan. Opsional. |
| **Geofence** | Zona virtual di peta (lingkaran, poligon, garis, atau koridor) untuk mendeteksi kendaraan masuk, keluar, atau berdiam ([Bab 09](09-geofence-poi.md)). |
| **GPX / KML / GeoJSON** | Format berkas rute dan bentuk geografis, dapat dibuka di Google Earth, QGIS, dll. |
| **Grup** | Kumpulan perangkat, dapat bertingkat (grup di dalam grup). Pengaturan dan izin grup berlaku untuk subgrupnya. |
| **Hak akses / izin** | Aturan apa yang boleh dilihat dan dilakukan pengguna, ditentukan peran, batasan akun, dan tautan izin ([Bab 18](18-pengguna-izin-tenant.md)). |
| **HMAC** | Tanda tangan digital pada data yang diteruskan ke sistem lain, agar penerima dapat memastikan data asli dari TrackCore ([Bab 17](17-berbagi-penerusan-media.md)). |
| **iButton / RFID** | Kunci atau kartu identitas pengemudi yang ditempel ke pembaca di kendaraan ([Bab 12](12-pengemudi.md)). |
| **iCal / iCalendar** | Format standar kalender (berkas `.ics`), dipakai TrackCore untuk jadwal aktif geofence, notifikasi, dan laporan. |
| **Identifier / Pengenal / IMEI** | Nomor unik alat GPS yang dikirim dalam setiap pesan. IMEI adalah nomor 15 digit modul seluler. Harus sama persis dengan isian **Pengenal (IMEI)** di data perangkat. |
| **Ignition / kunci kontak** | Status kunci kontak kendaraan yang dilaporkan alat (ACC). |
| **Inspeksi paket** | Halaman admin untuk melihat data mentah (heksadesimal) yang dikirim alat, berguna untuk diagnosis ([Bab 19](19-administrasi-server.md)). |
| **JEXL** | Bahasa rumus atribut terhitung di Traccar. TrackCore dapat mengonversinya ke CEL. |
| **Jam mesin** (*engine hours*) | Total waktu mesin hidup, untuk jadwal perawatan. |
| **Kalender** | Jadwal (format iCal) yang membatasi kapan geofence, notifikasi atau laporan aktif. |
| **Koneksi (status)** | Apakah alat sedang berkomunikasi: **Online**, **Offline**, **Tidak diketahui**. Berbeda dengan status gerak. |
| **Koridor** | Geofence berbentuk jalur selebar tertentu di sepanjang rute. |
| **LBS** | *Location Based Service*, perkiraan lokasi dari menara seluler/Wi-Fi saat GPS tidak tersedia. |
| **Lonceng notifikasi** | Tombol di header yang menyimpan daftar notifikasi web terbaru selama tab peramban terbuka ([Bab 10](10-notifikasi.md)). |
| **Model / penyedia AI** | Layanan kecerdasan buatan (misalnya Claude, OpenAI, atau model lokal Ollama) yang dipakai Asisten AI untuk menyusun jawaban ([Bab 23](23-asisten-ai.md)). |
| **Modul** | Bagian fungsi TrackCore yang dapat dinyalakan atau dimatikan administrator, misalnya penerusan data atau media. |
| **Notifikasi** | Pemberitahuan otomatis saat peristiwa tertentu terjadi, lewat web, email, Telegram, dll. ([Bab 10](10-notifikasi.md)). |
| **Odometer** | Total jarak tempuh kendaraan. |
| **OIDC / SSO** | Masuk memakai akun perusahaan (misalnya Microsoft, Google, Keycloak) tanpa kata sandi TrackCore terpisah. |
| **OsmAnd** | Format protokol HTTP sederhana yang dipakai aplikasi Traccar Client dan OsmAnd di ponsel. |
| **Outbox** | Antrean tahan-gangguan di basis data untuk pekerjaan lanjutan (notifikasi, penerusan, perhitungan). Menjamin tidak ada peristiwa yang hilang bila sebuah layanan sedang gangguan. |
| **Pemirsa** (*viewer*) | Peran yang hanya dapat melihat. |
| **Perangkat** | Alat GPS (atau ponsel) yang terdaftar di TrackCore; biasanya mewakili satu kendaraan. |
| **Perangkat tak dikenal** | Alat yang mengirim data ke server tetapi pengenalnya belum terdaftar. |
| **Perintah** | Instruksi dari server ke alat, misalnya minta posisi atau mematikan mesin ([Bab 11](11-perintah.md)). |
| **Perintah berisiko** | Perintah yang dapat membahayakan (misalnya mematikan mesin); memerlukan konfirmasi dan persetujuan. |
| **POI** (*Point of Interest*) / titik lokasi | Titik penting di peta seperti gudang, SPBU, kantor pelanggan. |
| **Poligon** | Bentuk area dengan tiga sudut atau lebih. |
| **PostGIS** | Tambahan PostgreSQL untuk data dan perhitungan geografis. |
| **Protokol** | "Bahasa" komunikasi alat GPS. Setiap merek/model memakai protokol tertentu, masing-masing di port sendiri ([Lampiran A](lampiran-a-protokol.md)). |
| **Putar ulang** (*playback*) | Memutar kembali perjalanan kendaraan di peta seperti video ([Bab 06](06-riwayat-putar-ulang.md)). |
| **Raster / vektor** | Dua jenis peta dasar: raster berupa gambar ubin siap jadi; vektor digambar di peramban dari data jalan. |
| **Read-only / Baca saja** | Batasan akun yang hanya boleh melihat. |
| **Replay paket** | Menguji ulang data mentah alat tanpa menyimpannya, untuk diagnosis. |
| **Retensi** | Lama data disimpan sebelum dihapus otomatis (misalnya posisi bawaan 30 hari). |
| **Reverse proxy** | Server di depan TrackCore (Caddy/nginx) yang menangani HTTPS/TLS. |
| **Sesi** | Status masuk Anda di sebuah peramban. Dapat dicabut di **Pengaturan → Akun**. |
| **SSRF** | Jenis serangan yang memanfaatkan server untuk menghubungi alamat internal. Fitur penerusan data dan webhook dilindungi dari serangan ini. |
| **Status gerak** | Apa yang dilakukan kendaraan: **Bergerak**, **Diam (mesin hidup)**, **Berhenti**. |
| **TCP / UDP** | Dua cara pengiriman data jaringan. Alat GPS memakai salah satu atau keduanya sesuai protokol; port di firewall harus dibuka sesuai jenisnya. |
| **Telemetri** | Data sensor selain posisi: BBM, suhu, tegangan, RPM, dll. |
| **Tenant** | Organisasi terpisah di satu server TrackCore. Data antar-tenant tidak saling terlihat. |
| **TLS / HTTPS** | Enkripsi koneksi antara peramban dan server. |
| **Token API** | Kunci rahasia pengganti kata sandi untuk integrasi sistem lain. Ditampilkan sekali saat dibuat. |
| **TOTP / 2FA** | Verifikasi dua langkah dengan kode 6 digit dari aplikasi autentikator di ponsel. |
| **Traccar** | Platform pelacakan GPS sumber terbuka yang perilakunya ditiru TrackCore (versi 6.17.0). |
| **Ubin peta** (*tiles*) | Potongan gambar peta kecil yang disusun menjadi peta utuh. |
| **Webhook** | Pengiriman data otomatis ke alamat URL sistem lain saat terjadi sesuatu. |
| **WebSocket** | Sambungan dua arah yang tetap terbuka antara peramban dan server, sehingga posisi baru tampil tanpa memuat ulang halaman. |
| **WIB** | Waktu Indonesia Barat (UTC+7). Server menyimpan waktu dalam UTC; tampilan mengikuti zona waktu di preferensi Anda. |
