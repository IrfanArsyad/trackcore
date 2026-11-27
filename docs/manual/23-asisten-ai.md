# Bab 23 — Asisten AI

**Asisten AI** adalah fitur opsional untuk bertanya tentang armada dengan bahasa sehari-hari, misalnya "Kendaraan mana yang sedang bergerak?" atau "Ringkas perjalanan Car Bintaro 03 kemarin". Asisten membaca data dari TrackCore (posisi, perjalanan, peristiwa, laporan) lalu menyusun jawaban memakai model AI pilihan administrator: **Claude** (Anthropic), **OpenAI/Codex**, layanan lain yang kompatibel dengan OpenAI seperti **OpenRouter** atau **Gemini**, maupun model yang dijalankan sendiri di jaringan perusahaan (**Ollama**, vLLM, LM Studio).

Bagian pertama bab ini untuk semua pengguna (cara bertanya); bagian kedua untuk administrator sistem (cara mengaktifkan, keamanan data, dan pemecahan masalah).

> **Catatan:** Asisten AI **nonaktif secara bawaan** (`assistant.enabled: false`). Selama belum diaktifkan, TrackCore tidak menghubungi penyedia AI mana pun dan tidak ada data yang keluar dari server. Panel asisten kemudian hanya menampilkan **Asisten tidak tersedia** — "Belum ada penyedia AI yang diaktifkan di server ini. Administrator dapat mengaktifkannya di konfigurasi server."

> **Catatan:** Gambar di bab ini diambil dari server demo dengan respons asisten tiruan (asisten tidak diaktifkan di server demo). Isi jawaban dibuat dari data demo yang sebenarnya.

## Apa yang bisa dan tidak bisa dilakukan asisten

Asisten **hanya membaca**. Ia tidak dapat mengirim perintah ke perangkat, mengubah data, atau membuat objek baru. Panel asisten selalu menampilkan pengingat **Hanya baca: asisten tidak dapat mengirim perintah atau mengubah data.**

Setiap pengambilan data dijalankan di dalam server TrackCore **dengan hak akses Anda sendiri**, melalui jalur yang sama dengan antarmuka biasa. Perangkat atau data yang tidak boleh Anda lihat juga tidak dapat dibaca asisten, dan data tenant lain tidak pernah ikut terbaca. Karena semua alatnya hanya membaca, akun **Pemirsa** dan akun **Baca saja** pun dapat memakai asisten.

Alat (*tools*) yang dapat dipakai asisten untuk mengambil data:

| Alat | Tampil sebagai | Isi |
|---|---|---|
| `list_devices` | Mengambil daftar perangkat | Perangkat Anda dengan status koneksi dan pembaruan terakhir. |
| `get_live_status` | Membaca status armada langsung | Posisi terakhir, alamat, kecepatan, arah, status koneksi dan gerak, ditambah total armada. |
| `get_device_details` | Membaca detail perangkat | Pengenal, model, kategori, grup, kontak, status, atribut. |
| `get_trips` | Mengambil daftar perjalanan | Perjalanan dalam rentang waktu: mulai/selesai, alamat, jarak, durasi, kecepatan. |
| `get_stops` | Mengambil daftar pemberhentian | Periode parkir: waktu, durasi, lokasi. |
| `get_events` | Memeriksa peristiwa | Alarm, kecepatan berlebih, masuk/keluar geofence, mesin hidup/mati, perawatan, dll. |
| `get_route_summary` | Meringkas riwayat rute | Statistik riwayat posisi: jarak, waktu berkendara, kecepatan maks./rata-rata. |
| `get_summary_report` | Menyusun laporan ringkasan | Laporan **Ringkasan** per perangkat atau grup. |
| `list_geofences` | Mengambil daftar geofence | Geofence yang boleh Anda lihat. |
| `get_geofence_visits` | Memeriksa kunjungan geofence | Waktu masuk, keluar, dan lama berdiam. |
| `get_maintenance_status` | Memeriksa perawatan | Rencana perawatan dan seberapa dekat jatuh tempo. |
| `list_drivers` | Mengambil daftar pengemudi | Pengemudi yang boleh Anda lihat. |
| `geocode_address` | Mencari alamat | Alamat jalan dari koordinat (bila pencarian alamat aktif). |
| `server_time` | Memeriksa waktu saat ini | Waktu server dan batas "hari ini", "kemarin", "minggu ini", "bulan ini" dalam zona waktu Anda. |

Bila sebuah modul dimatikan administrator (misalnya modul perawatan), alat yang membutuhkan modul itu mengembalikan kesalahan "sumber data ini dinonaktifkan di server ini" dan asisten akan menyampaikannya.

Asisten diinstruksikan untuk menjawab dalam bahasa Anda, memakai satuan kecepatan/jarak dan zona waktu dari preferensi akun Anda, menyebut perangkat dan rentang waktu yang dipakai, serta mengatakan terus terang bila data tidak tersedia alih-alih mengarang.

> **Perhatian:** Jawaban AI tetap dapat keliru atau tidak lengkap. Untuk keputusan penting (penagihan, laporan resmi, investigasi kejadian), periksa ulang di **Laporan**, **Perjalanan & berhenti** atau **Aktivitas**.

## Memakai asisten

> **Hak akses:** Semua pengguna yang sudah masuk, termasuk **Pemirsa** dan akun **Baca saja**, bila administrator telah mengaktifkan asisten. Hasilnya selalu dibatasi hak akses masing-masing.

### Membuka panel asisten

Ada tiga cara:

- tombol **Asisten AI** di header (kanan atas),
- menu **Asisten AI** di sidebar,
- pintasan papan ketik **Alt+Shift+A** (di Mac: Option+Shift+A).

![Tombol Asisten AI di header](img/23-tombol-asisten.png)

*Gambar 23.1 — Tombol **Asisten AI** di header.*

Panel asisten terbuka di sisi kanan layar sehingga peta dan halaman lain tetap terlihat. Tutup dengan tombol **Tutup asisten**.

### Langkah-langkah: bertanya kepada asisten

1. Buka panel asisten.
2. Pada pemakaian pertama tampil kotak **Sebelum mulai** berisi pemberitahuan data: pertanyaan Anda, pesan sebelumnya dalam percakapan, dan data armada yang diambil asisten (nama perangkat, posisi, alamat, perjalanan, kejadian) dikirim ke penyedia AI yang dipilih; tidak ada yang dikirim sebelum Anda bertanya. Baca, lalu klik **Saya mengerti**.

   ![Pemberitahuan data sebelum mulai](img/23-asisten-pemberitahuan.png)

   *Gambar 23.2 — Kotak **Sebelum mulai** harus disetujui sebelum bercakap.*

3. Bila administrator menyediakan lebih dari satu model, pilih di daftar **Model** (misalnya "Claude · claude-opus-5-5" atau "Local (Ollama) · llama3.3").
4. Ketik pertanyaan di kotak **Tanyakan tentang armada Anda…**, atau klik salah satu contoh di bawah **Coba tanyakan**: "Kendaraan mana yang sedang bergerak?", "Ringkas perjalanan … kemarin", "Ada alarm apa hari ini?", "Perangkat mana yang offline lebih dari sehari?".

   ![Panel asisten kosong dengan contoh pertanyaan](img/23-asisten-kosong.png)

   *Gambar 23.3 — Panel asisten siap dipakai: pilihan **Model**, contoh pertanyaan, dan kotak pesan.*

5. Tekan **Enter** untuk mengirim (**Shift+Enter** untuk baris baru). Satu pesan maksimal **4.000 karakter**; penghitung karakter tampil di bawah kotak pesan.
6. Selama asisten bekerja tampil **Sedang berpikir…** dan daftar **Aktivitas alat**: setiap pengambilan data tampil dengan namanya (misalnya **Membaca status armada langsung**) dan statusnya **berjalan**, **selesai** atau **gagal**. Dari sini Anda dapat melihat data apa saja yang dibaca asisten.
7. Jawaban tampil bertahap dan dapat berisi daftar maupun tabel. Gunakan **Hentikan jawaban** untuk menghentikannya (jawaban yang terpotong ditandai **Dihentikan. Jawaban di atas belum lengkap.**), **Salin jawaban** untuk menyalin, atau **Coba lagi** bila terjadi kesalahan.

![Jawaban asisten](img/23-asisten-jawaban.png)

*Gambar 23.4 — Jawaban asisten untuk "Kendaraan mana yang sedang bergerak?", lengkap dengan aktivitas alat yang dipakai.*

![Panel asisten](img/23-panel-asisten.png)

*Gambar 23.5 — Detail panel: pesan Anda, aktivitas alat, dan jawaban berbentuk tabel.*

### Percakapan dan riwayat

- Asisten mengingat pesan-pesan sebelumnya dalam satu percakapan, jadi Anda dapat bertanya lanjutan seperti "Bagaimana dengan hari Senin?". Klik **Percakapan baru** untuk memulai topik baru.
- **Riwayat percakapan** berisi percakapan Anda sebelumnya. Klik untuk membukanya kembali (**Kembali ke percakapan** untuk kembali), atau hapus dengan **Hapus percakapan**.
- Percakapan hanya dapat dilihat oleh Anda sendiri, dan otomatis dihapus setelah tidak dipakai selama masa simpan yang diatur administrator (bawaan 90 hari).
- Yang disimpan hanyalah teks pertanyaan, teks jawaban, dan ringkasan aktivitas alat — bukan data mentah hasil alat.

![Riwayat percakapan](img/23-asisten-riwayat.png)

*Gambar 23.6 — **Riwayat percakapan**.*

### Tips bertanya

- Sebutkan nama kendaraan sesuai nama di TrackCore, misalnya "Car Bintaro 03".
- Sebutkan rentang waktu yang jelas: "kemarin", "minggu ini", "1–15 November".
- Minta format yang Anda butuhkan: "dalam bentuk tabel", "urutkan dari jarak terjauh".
- Untuk data besar (banyak kendaraan dalam rentang panjang) gunakan **Laporan** ([Bab 15](15-laporan.md)): hasil alat dipangkas sebelum dikirim ke model, sehingga daftar yang sangat panjang tidak terbaca utuh oleh asisten.

## Untuk administrator: mengaktifkan asisten

> **Hak akses:** Administrator sistem yang mengelola `config.yaml` dan variabel lingkungan server. Pengaturan asisten tidak tersedia di antarmuka web.

### Konfigurasi

Asisten diatur di bagian `assistant:` pada `config.yaml`:

```yaml
assistant:
  enabled: true
  defaultProvider: claude
  maxToolCalls: 8               # putaran pengambilan data per pesan (maks. 32)
  requestsPerMinute: 6          # batas pesan per pengguna per menit
  retentionDays: 90             # masa simpan percakapan (0 = simpan selamanya)
  timeout: 120s                 # batas waktu satu permintaan ke penyedia
  instructions: ""              # kebijakan tambahan operator
  providers:
    - id: claude
      name: Claude
      type: anthropic
      model: claude-opus-5-5
      baseUrl: ""               # kosong = API Anthropic
      apiKey:
        env: ANTHROPIC_API_KEY  # atau file: /run/secrets/anthropic
      maxTokens: 16000
      effort: medium
```

| Kunci | Keterangan |
|---|---|
| `enabled` | Menyalakan asisten. Bawaan `false`. |
| `defaultProvider` | Penyedia yang dipilih bila pengguna tidak memilih (bila tidak tersedia: penyedia pertama yang dapat dipakai). |
| `maxToolCalls` | Jumlah putaran pengambilan data per pesan (bawaan 8, maks. 32). Bila habis, asisten diminta menjawab dengan data yang sudah ada dan pengguna melihat **Asisten berhenti karena mencapai batas pemanggilan alat.** |
| `requestsPerMinute` | Batas kecepatan per pengguna. Selain itu, satu pengguna hanya dapat menjalankan satu percakapan aktif pada satu waktu. |
| `retentionDays` | Percakapan yang tidak dipakai lebih lama dari ini dihapus otomatis oleh tugas `assistant.retention` (setiap 6 jam; tetap berjalan walaupun asisten dimatikan). `0` = tidak pernah dihapus. |
| `timeout` | Batas waktu setiap permintaan ke penyedia (bawaan 120 detik). Setiap pengambilan data dibatasi 30 detik; sampai 4 pengambilan data berjalan bersamaan. |
| `instructions` | Teks kebijakan operator yang ditambahkan ke instruksi sistem asisten, misalnya "Jangan menampilkan nomor telepon pengemudi." |
| `providers` | Daftar model yang dapat dipilih pengguna. |

Setiap penyedia:

| Kunci | Keterangan |
|---|---|
| `id`, `name` | Pengenal dan nama tampilan di pilihan **Model**. |
| `type` | `anthropic` (Claude, melalui SDK resmi Anthropic) atau `openai` (semua layanan yang kompatibel dengan OpenAI Chat Completions). |
| `model` | Nama model dari penyedia. Untuk `openai`, pilih model yang mendukung *function calling*/*tool calling*. |
| `baseUrl` | Alamat API. Kosong untuk Anthropic resmi. |
| `apiKey` | Rujukan rahasia: `env: NAMA_VARIABEL` atau `file: /path/ke/berkas`. Kunci **tidak pernah** ditulis langsung di config, tidak disimpan di basis data, tidak dikembalikan API, dan tidak dicatat di log. Untuk `anthropic`, kunci hanya dibaca dari konfigurasi TrackCore (variabel `ANTHROPIC_*` lain di lingkungan diabaikan). |
| `maxTokens` | Batas panjang jawaban (bawaan 16.000). Bila tercapai, jawaban diberi catatan bahwa jawaban terpotong. |
| `effort` | Untuk `anthropic`: `low`, `medium` (bawaan), `high`, `xhigh`, `max` — makin tinggi makin teliti tetapi lebih lambat dan mahal. Untuk `openai`: diteruskan sebagai `reasoning_effort` bila diisi. |

Hanya penyedia yang **dapat dipakai** yang ditawarkan kepada pengguna: untuk `anthropic` kunci API harus ada, dan alamat `baseUrl` harus diizinkan oleh kebijakan jaringan keluar (*egress*). Penyedia yang terblokir dicatat di log saat server mulai dan disembunyikan dari pengguna.

### Contoh per penyedia

**Claude (Anthropic)**

```yaml
    - {id: claude, name: Claude, type: anthropic, model: claude-opus-5-5, apiKey: {env: ANTHROPIC_API_KEY}, effort: medium}
```

Bila Anthropic menolak sebuah permintaan karena kebijakan, TrackCore secara otomatis meminta model cadangan yang direkomendasikan Anthropic dalam panggilan yang sama; bila tetap ditolak, pengguna menerima pesan sopan bahwa permintaan tidak dapat dibantu. (Melalui proxy dengan `baseUrl` khusus, fitur ini mungkin tidak didukung.)

**OpenAI / Codex**

```yaml
    - {id: openai, name: OpenAI / Codex, type: openai, model: gpt-5-codex, baseUrl: "https://api.openai.com/v1", apiKey: {env: OPENAI_API_KEY}}
```

Ganti `model` dengan model yang tersedia di akun OpenAI Anda.

**OpenRouter**

```yaml
    - {id: openrouter, name: OpenRouter, type: openai, model: <nama-model-di-openrouter>, baseUrl: "https://openrouter.ai/api/v1", apiKey: {env: OPENROUTER_API_KEY}}
```

**Gemini (endpoint kompatibel OpenAI)**

```yaml
    - {id: gemini, name: Gemini, type: openai, model: <nama-model-gemini>, baseUrl: "https://generativelanguage.googleapis.com/v1beta/openai", apiKey: {env: GEMINI_API_KEY}}
```

**Model lokal — Ollama, vLLM, LM Studio** (data tidak keluar dari jaringan Anda)

```yaml
assistant:
  providers:
    - {id: local, name: Local (Ollama), type: openai, model: llama3.3, baseUrl: "http://127.0.0.1:11434/v1", apiKey: {}, maxTokens: 8000}
egress:
  allowHosts: ["127.0.0.1"]   # wajib untuk alamat lokal/privat (atau allowPrivate: true)
```

> **Perhatian:** Alamat privat, *loopback* (`127.0.0.1`) dan `.internal` diblokir oleh perlindungan SSRF kecuali dicantumkan di `egress.allowHosts` (atau `egress.allowPrivate: true`). Tanpa itu, penyedia lokal tidak akan muncul di pilihan **Model**. Di Docker, `127.0.0.1` di dalam container menunjuk ke container TrackCore itu sendiri; gunakan alamat host atau nama layanan Ollama, dan cantumkan alamat itu di `allowHosts`.

Untuk vLLM atau LM Studio gunakan `baseUrl: http://<host>:<port>/v1`. Penyedia kompatibel OpenAI yang tidak mendukung *streaming* dengan benar otomatis dipakai tanpa streaming.

### Langkah-langkah: mengaktifkan asisten di instalasi Docker Compose

1. Tambahkan atau ubah bagian `assistant:` di `config.yaml`, set `enabled: true`, dan isi penyedia yang dipilih.
2. Simpan kunci API sebagai variabel lingkungan di `.env` (misalnya `ANTHROPIC_API_KEY=...`) atau sebagai berkas rahasia yang dirujuk `apiKey: {file: ...}`. Container `trackcore` menerima `ANTHROPIC_API_KEY` dan `OPENAI_API_KEY` dari `.env` ([Lampiran D](lampiran-d-konfigurasi.md#variabel-rahasia-standar)). Berbeda dengan rahasia lain (misalnya `TRACKCORE_SMTP_PASSWORD`), kunci asisten **tidak** dibaca otomatis: variabel di `.env` baru dipakai bila penyedia di `config.yaml` merujuknya dengan `apiKey: {env: ANTHROPIC_API_KEY}` seperti contoh di atas. `config.yaml` hasil wizard belum berisi bagian `assistant:`.
3. Untuk model lokal, tambahkan alamatnya ke `egress.allowHosts`.
4. Jalankan ulang: `docker compose up -d`.
5. Periksa log server: penyedia yang terblokir atau tanpa kunci dilaporkan saat server mulai.
6. Masuk ke TrackCore, buka **Asisten AI**, dan ajukan pertanyaan uji, misalnya "Berapa jumlah kendaraan saya?".

## Privasi, keamanan, dan audit

Sebelum mengaktifkan penyedia AI di internet, pertimbangkan hal berikut:

- **Yang dikirim ke penyedia:** instruksi sistem, pertanyaan pengguna dan pesan sebelumnya dalam percakapan (maksimal 40 pesan terakhir), konteks permintaan (bahasa, zona waktu, satuan, waktu saat ini), serta hasil pengambilan data yang sudah dipangkas (nama/ID perangkat, posisi, alamat, perjalanan, peristiwa, dll.) yang memang boleh dilihat pengguna. Tidak ada yang dikirim sebelum pengguna bertanya.
- Penyedia di internet (Anthropic, OpenAI, OpenRouter, Google) memproses data tersebut sesuai ketentuan layanan masing-masing. Pastikan hal ini sesuai kebijakan perusahaan dan kontrak dengan pelanggan Anda. **Bila data lokasi tidak boleh keluar dari jaringan perusahaan, gunakan model lokal.**
- Nama perangkat, alamat dan atribut adalah data yang dapat diisi pengguna; asisten diinstruksikan memperlakukan hasil alat sebagai data, bukan perintah (perlindungan *prompt injection*). Dan karena semua alatnya hanya membaca, asisten tidak dapat mengubah apa pun.
- **Yang disimpan di TrackCore:** pertanyaan, teks jawaban, dan ringkasan aktivitas alat — tidak pernah hasil alat mentah atau isi respons penyedia. Dihapus otomatis sesuai `retentionDays`.
- **Audit:** setiap percakapan dicatat di **Log audit** sebagai `assistant.chat` (penyedia, jenis, model, alat yang dipakai, jumlah token, alasan berhenti, berhasil/gagal) **tanpa isi pesan**; penghapusan percakapan dicatat sebagai `assistant.conversation.delete` ([Bab 19](19-administrasi-server.md)).
- **Biaya:** pemakaian dibatasi per pengguna (`requestsPerMinute`, satu percakapan aktif) dan per pesan (`maxToolCalls`, `maxTokens`). Tidak ada anggaran token per tenant atau per penyedia; pantau tagihan di dasbor penyedia Anda.

## Batasan yang perlu diketahui

- Hak akses pengguna tidak diperiksa ulang di tengah satu jawaban yang panjang; pengguna yang dinonaktifkan saat asisten sedang menjawab tetap menerima jawaban tersebut sampai selesai.
- Hasil alat dari pertanyaan sebelumnya tidak disimpan; untuk pertanyaan lanjutan asisten mengambil data ulang bila perlu.
- Jawaban yang terpotong karena `maxTokens` hanya diberi catatan, tidak diulang otomatis.

## Pemecahan masalah

| Gejala / pesan | Penyebab dan solusi |
|---|---|
| **Asisten tidak tersedia** | `assistant.enabled` masih `false`, atau tidak ada penyedia yang dapat dipakai (kunci API kosong, alamat diblokir egress). Periksa `config.yaml` dan log saat server mulai. |
| Model lokal tidak muncul di pilihan **Model** | Alamatnya diblokir perlindungan SSRF. Tambahkan host ke `egress.allowHosts`. |
| **Anda mengirim pesan terlalu cepat. Tunggu sebentar, lalu coba lagi.** | Batas `requestsPerMinute` tercapai. |
| **Jawaban lain masih ditulis. Tunggu hingga selesai, lalu coba lagi.** | Pengguna yang sama sedang menunggu jawaban lain (misalnya di tab lain). |
| **Penyedia AI tidak dapat menjawab. Coba lagi atau pilih model lain.** | Kunci API salah atau kedaluwarsa, kuota penyedia habis, nama model salah, penyedia sedang gangguan atau melewati batas waktu. Periksa log server (berisi penyedia, model, dan alasan, tanpa isi pesan). |
| **Koneksi terputus sebelum jawaban selesai.** | Jaringan pengguna terputus atau reverse proxy menutup koneksi panjang. Pastikan proxy tidak menahan (*buffer*) respons streaming dan batas waktunya cukup panjang. |
| **Asisten berhenti karena mencapai batas pemanggilan alat.** | Pertanyaan terlalu luas. Persempit kendaraan atau rentang waktunya, atau naikkan `maxToolCalls`. |
| Jawaban berakhir dengan catatan terpotong | Naikkan `maxTokens`, atau minta jawaban yang lebih ringkas. |
| Asisten menjawab bahwa sumber data dinonaktifkan | Modul terkait (misalnya perawatan atau laporan) dimatikan di **Admin → Modul**. |
| **Asisten sedang tidak tersedia.** | Asisten dimatikan atau penyedia yang dipilih tidak dapat dipakai saat ini. |
| Model lokal menjawab tanpa memakai data | Model tidak mendukung *tool calling*. Pilih model yang mendukungnya. |

## Lihat juga

- [Bab 15 — Laporan](15-laporan.md)
- [Bab 19 — Administrasi server](19-administrasi-server.md) (log audit, modul)
- [Lampiran D — Referensi konfigurasi](lampiran-d-konfigurasi.md) (`assistant`, `egress`)
