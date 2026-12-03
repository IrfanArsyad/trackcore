# Lampiran A — Daftar protokol & port lengkap

Lampiran ini berisi daftar lengkap protokol alat GPS yang didukung TrackCore: pengenal protokol, port bawaan, transport, perintah yang dapat dikirim, contoh merek/alat, dan status verifikasinya. Gunakan lampiran ini saat memilih port untuk alat baru ([Bab 03](03-perangkat-gps.md)) atau saat merencanakan migrasi dari Traccar ([Bab 20](20-migrasi-traccar.md)).

Data di lampiran ini diambil dari manifest setiap adaptor protokol di kode TrackCore dan dicocokkan dengan daftar yang dilaporkan server (**Admin → Protokol & port**). Semua port bawaan sama dengan port bawaan Traccar 6.17.0, sehingga alat yang sudah mengirim ke server Traccar cukup diarahkan ke alamat server TrackCore dengan port yang sama.

## Cara membaca tabel

- **Protokol (id)** — nama protokol seperti di konfigurasi (`protocols.<id>`) dan di halaman **Admin → Protokol & port**.
- **Port bawaan** — port yang dipakai bila administrator tidak mengubahnya. Port dapat diganti di halaman Admin atau di `config.yaml`.
- **Transport** — **TCP** (sambungan tetap), **UDP** (paket lepas tanpa sambungan) atau **HTTP** (permintaan web, dipakai ponsel). Protokol dengan dua transport mendengarkan TCP dan UDP di nomor port yang sama.
- **Aktif bawaan** — "Ya" berarti protokol diaktifkan oleh wizard setup ([Bab 01](01-instalasi.md)). Protokol lain harus diaktifkan dulu oleh Administrator server.
- **Status verifikasi** — jumlah vektor uji resmi proyek Traccar (contoh data alat asli beserta hasil yang diharapkan) yang lulus diuji pada adaptor TrackCore.

> **Perhatian:** Semua protokol di bawah ini **sudah diverifikasi terhadap vektor uji Traccar 6.17.0**, tetapi **belum diverifikasi dengan alat fisik**. Variasi firmware di lapangan bisa berbeda dari contoh uji. Sebelum memindahkan seluruh armada, uji satu atau dua unit nyata dari setiap tipe alat, misalnya dengan memantau **Admin → Koneksi** dan **Admin → Inspeksi paket** ([Bab 19](19-administrasi-server.md)).

## Protokol yang didukung (42)

| No. | Protokol (id) | Alat / merek umum | Port bawaan | Transport | Aktif bawaan | Status verifikasi |
|---|---|---|---|---|---|---|
| 1 | `apel` | Apel | 5041 | TCP | – | Traccar tidak punya vektor aktif; 4 contoh turunan lulus |
| 2 | `aplicom` | Aplicom seri D/E/F/H | 5049 | TCP | – | Lulus 28 vektor |
| 3 | `armoli` | Armoli | 5238 | TCP | – | Lulus 6 vektor |
| 4 | `atrack` | ATrack seri AX/AK/AT | 5044 | TCP, UDP | – | Lulus 39 vektor |
| 5 | `b2316` | Gelang pintar (*smart band*) B2316 | 5230 | UDP | – | Lulus 2 vektor |
| 6 | `bce` | BCE (FMS/*black box*) | 5080 | TCP | – | Lulus 18 vektor |
| 7 | `carscop` | Carscop | 5040 | TCP | – | Lulus 10 vektor |
| 8 | `dsf22` | DSF22 | 5236 | TCP, UDP | – | Lulus 6 vektor |
| 9 | `dualcam` | Kamera Teltonika DualCam | 5232 | TCP | – | Lulus 8 vektor |
| 10 | `envotech` | Envotech | 5240 | TCP | – | Lulus 5 vektor |
| 11 | `flexapi` | InHand (FlexAPI) | 5235 | TCP | – | Lulus 10 vektor |
| 12 | `galileo` | Galileosky | 5034 | TCP | – | Lulus 19 vektor |
| 13 | `gl200` | Queclink GL200 dan keluarga GV/GL/GT | 5004 | TCP, UDP | – | Lulus 219 vektor |
| 14 | `gps103` | GPS103, TK103-2, Coban | 5001 | TCP, UDP | – | Lulus 83 vektor |
| 15 | `gt02` | GT02 | 5022 | TCP | – | Lulus 9 vektor |
| 16 | `gt06` | Concox/Jimi keluarga GT06 | 5023 | TCP | Ya | Lulus 198 vektor |
| 17 | `h02` | Alat berprotokol H02 | 5013 | TCP, UDP | – | Lulus 106 vektor |
| 18 | `hoopo` | Hoopo | 5231 | TCP | – | Lulus 2 vektor |
| 19 | `jido` | Jido | 5237 | TCP | – | Lulus 2 vektor |
| 20 | `jt600` | JT600, JT701 | 5014 | TCP | – | Lulus 56 vektor |
| 21 | `jt808` | Alat standar JT/T 808 dan variannya | 5015 | TCP | – | Lulus 137 vektor |
| 22 | `manpower` | ManPower | 5042 | TCP | – | Lulus 3 vektor |
| 23 | `meitrack` | Meitrack seri MVT/T/TC/P | 5020 | TCP, UDP | – | Lulus 55 vektor |
| 24 | `navis` | Navis/NTCB (keluarga Navtelecom "Signal") | 5019 | TCP | – | Lulus 29 vektor (1 vektor juga dinonaktifkan di Traccar) |
| 25 | `naviset` | Naviset GT-10/GT-20 | 5194 | TCP | – | Lulus 6 vektor |
| 26 | `osmand` | Traccar Client, OsmAnd (ponsel) | 5055 | HTTP | Ya | Lulus 15 vektor |
| 27 | `progress` | Progress | 5012 | TCP | – | Lulus 1 vektor, ditambah data sintetis |
| 28 | `pt502` | PT502, PT600 | 5017 | TCP | – | Lulus 35 vektor |
| 29 | `ruptela` | Ruptela FM-Eco/FM-Pro/FM-Tco/Trace | 5046 | TCP | – | Lulus 18 vektor |
| 30 | `skypatrol` | Skypatrol | 5021 | UDP | – | Lulus 6 vektor |
| 31 | `startek` | iStartek (dijual juga dengan nama iStartrack) | 5222 | TCP | – | Lulus 18 vektor |
| 32 | `stb` | Lemari baterai STB | 5229 | TCP | – | Lulus 3 vektor |
| 33 | `suntech` | Suntech ST200/ST300/ST340/ST400/ST500/ST600/ST900/SA200 | 5011 | TCP | – | Lulus 86 vektor |
| 34 | `techtocruz` | TechtoCruz | 5234 | TCP | – | Lulus 4 vektor |
| 35 | `teltonika` | Teltonika FMxxx/GH/TAT/FT | 5027 | TCP, UDP | Ya | Lulus 61 vektor |
| 36 | `teratrack` | Segel elektronik (*e-seal*) TeraTrack | 5239 | TCP | – | Lulus 2 vektor |
| 37 | `tk103` | TK103, Coban | 5002 | TCP, UDP | – | Lulus 100 vektor |
| 38 | `topflytech` | Topflytech (protokol teks lama) | 5047 | TCP | – | Lulus 1 vektor |
| 39 | `tr20` | TR20 | 5018 | TCP, UDP | – | Lulus 9 vektor |
| 40 | `v680` | V680 | 5016 | TCP, UDP | – | Lulus 20 vektor |
| 41 | `wialon` | Alat berprotokol Wialon IPS | 5039 | TCP, UDP | – | Lulus 27 vektor |
| 42 | `xexun2` | Xexun (XEXUN2) | 5233 | TCP | – | Lulus 12 vektor |

Catatan untuk beberapa baris:

- **`apel`, `progress`, `topflytech`** — proyek Traccar hanya menyediakan sedikit (atau tidak ada) contoh uji aktif untuk protokol ini. TrackCore menambahkan contoh turunan dan sintetis dari kode sumber Traccar, tetapi tingkat keyakinannya lebih rendah daripada protokol lain. Uji dengan alat nyata sangat dianjurkan.
- **`dualcam`** adalah protokol transfer kamera Teltonika DualCam, bukan pelacak posisi biasa.
- **`b2316`**, **`stb`** dan **`teratrack`** adalah perangkat khusus (gelang pintar, lemari baterai, segel elektronik) yang juga didukung Traccar.
- **`osmand`** dipakai oleh aplikasi ponsel. Satuan kecepatan pada format permintaan sederhana secara bawaan adalah knot; administrator dapat mengubahnya dengan opsi `protocols.osmand.options.speed` (`kn`, `kmh`, `mps`, `mph`). Sambungan terenkripsi tersedia dengan `protocols.osmand.tls`.
- **`gt06`** membaca waktu sebagai UTC kecuali alat melaporkan zona waktunya; opsi `protocols.gt06.options.timezone` tersedia bila alat mengirim waktu lokal.
- **`teltonika`** lewat TCP mengenali alat dari IMEI saat login; lewat UDP setiap paket membawa IMEI.

> **Catatan:** Di server TrackCore, protokol diaktifkan per baris di `config.yaml` (`protocols.<id>.enabled: true`) atau di halaman **Admin → Protokol & port**. Tanpa konfigurasi sama sekali, tidak ada protokol yang aktif. Contoh konfigurasi `config/config.example.yaml` mencantumkan `gt06`, `teltonika` dan `osmand` dalam keadaan nonaktif sebagai contoh; wizard setup mengaktifkan ketiganya. Lihat [Lampiran D](lampiran-d-konfigurasi.md).

## Perintah yang didukung per protokol

Kolom berikut memakai nama perintah seperti yang tampil di dialog kirim perintah ([Bab 11](11-perintah.md)).

| Protokol | Jumlah | Perintah yang didukung |
|---|---|---|
| `apel` | 0 | – (tidak ada) |
| `aplicom` | 1 | Kustom |
| `armoli` | 0 | – (tidak ada) |
| `atrack` | 1 | Kustom |
| `b2316` | 0 | – (tidak ada) |
| `bce` | 1 | Kontrol output |
| `carscop` | 0 | – (tidak ada) |
| `dsf22` | 0 | – (tidak ada) |
| `dualcam` | 1 | Kustom |
| `envotech` | 0 | – (tidak ada) |
| `flexapi` | 0 | – (tidak ada) |
| `galileo` | 2 | Kustom, Kontrol output |
| `gl200` | 5 | Minta posisi, Matikan mesin, Hidupkan kembali mesin, Identifikasi perangkat, Mulai ulang perangkat |
| `gps103` | 9 | Kustom, Minta posisi, Pelaporan berkala, Hentikan pelaporan, Matikan mesin, Hidupkan kembali mesin, Aktifkan alarm, Nonaktifkan alarm, Minta foto |
| `gt02` | 0 | – (tidak ada) |
| `gt06` | 3 | Kustom, Hidupkan kembali mesin, Matikan mesin |
| `h02` | 5 | Aktifkan alarm, Nonaktifkan alarm, Matikan mesin, Hidupkan kembali mesin, Pelaporan berkala |
| `hoopo` | 0 | – (tidak ada) |
| `jido` | 0 | – (tidak ada) |
| `jt600` | 4 | Hidupkan kembali mesin, Matikan mesin, Atur zona waktu, Mulai ulang perangkat |
| `jt808` | 21 | Kustom, Konfigurasi, Mulai ulang perangkat, Pelaporan berkala, Minta posisi, Hentikan pelaporan, Aktifkan alarm, Nonaktifkan alarm, Abaikan alarm, Matikan mesin, Hidupkan kembali mesin, Atur koneksi, Matikan daya, Reset ke setelan pabrik, Pesan, Pesan suara, Minta foto, Atur batas kecepatan, Kontrol output, Mulai video, Hentikan video |
| `manpower` | 0 | – (tidak ada) |
| `meitrack` | 8 | Aktifkan alarm, Nonaktifkan alarm, Kustom, Hidupkan kembali mesin, Matikan mesin, Minta posisi, Minta foto, Kirim SMS |
| `navis` | 1 | Kustom |
| `naviset` | 1 | Kustom |
| `osmand` | 1 | Kustom (diserahkan saat ponsel melapor berikutnya) |
| `progress` | 1 | Kustom |
| `pt502` | 5 | Kustom, Atur zona waktu, Alarm kecepatan, Kontrol output, Minta foto |
| `ruptela` | 10 | Kustom, Matikan mesin, Hidupkan kembali mesin, Minta foto, Konfigurasi, Minta versi, Pembaruan firmware, Kontrol output, Atur koneksi, Atur odometer |
| `skypatrol` | 0 | – (tidak ada) |
| `startek` | 4 | Kustom, Kontrol output, Matikan mesin, Hidupkan kembali mesin |
| `stb` | 0 | – (tidak ada) |
| `suntech` | 8 | Kustom, Kontrol output, Mulai ulang perangkat, Minta posisi, Matikan mesin, Hidupkan kembali mesin, Aktifkan alarm, Nonaktifkan alarm |
| `techtocruz` | 0 | – (tidak ada) |
| `teltonika` | 3 | Kustom, Matikan mesin, Hidupkan kembali mesin |
| `teratrack` | 0 | – (tidak ada) |
| `tk103` | 18 | Kustom, Status perangkat, Identifikasi perangkat, Mode tidur dalam, Mode hemat daya, Alarm SOS, Atur koneksi, Atur nomor SOS, Minta posisi, Pelaporan berkala, Hentikan pelaporan, Minta versi, Matikan daya, Mulai ulang perangkat, Atur odometer, Matikan mesin, Hidupkan kembali mesin, Kontrol output |
| `topflytech` | 0 | – (tidak ada) |
| `tr20` | 0 | – (tidak ada) |
| `v680` | 0 | – (tidak ada) |
| `wialon` | 5 | Kustom, Mulai ulang perangkat, Kirim USSD, Identifikasi perangkat, Kontrol output |
| `xexun2` | 4 | Kustom, Pelaporan berkala, Matikan daya, Mulai ulang perangkat |

> **Perhatian:** Perintah **Matikan mesin** memutus aliran bahan bakar/kelistrikan kendaraan. Pada protokol `gt06` dan `teltonika`, alat tidak mengaitkan balasan dengan permintaan tertentu, sehingga pengiriman ulang dapat menjalankan perintah dua kali. Ikuti prosedur persetujuan perintah berisiko di [Bab 11](11-perintah.md).

## Protokol yang dipakai simulator

Simulator bawaan (`trackcore simulate`, [Bab 22](22-simulator.md)) dapat meniru tiga protokol: `gt06` (TCP), `teltonika` (TCP atau UDP) dan `osmand` (HTTP).

## Protokol Traccar yang belum didukung (226)

Traccar 6.17.0 mengenal 268 protokol. Selain 42 protokol di atas, ada 226 protokol yang **belum memiliki adaptor TrackCore**. Protokol ini tampil di **Admin → Protokol & port** bila filter **Tampilkan** diubah ke **Hanya inventaris** atau **Semua protokol**, dengan keterangan bahwa protokol tersebut tidak dapat diaktifkan. Bila alat Anda memakai salah satu protokol ini, alat tersebut belum dapat dihubungkan ke TrackCore.

Daftar lengkapnya (id protokol dan port bawaan Traccar):

adm (5092), ais (5130), alematics (5140), anytrek (5177), appello (5109), aquila (5089), ardi01 (5075), arknav (5107), arknavx8 (5119), arnavi (5100), astra (5103), at2000 (5128), auro (5096), austinnb (5158), autofon (5077), autograde (5120), autotrack (5172), avema (5171), avl301 (5085), blackkite (5091), blue (5206), box (5065), bstpl (5241), bws (5260), c2stek (5181), calamp (5082), carcell (5114), cartrack (5061), castel (5086), cautela (5160), cellocator (5033), cguard (5123), cityeasy (5088), continental (5161), cradlepoint (5118), dingtek (5208), disha (5097), dmt (5137), dmthttp (5139), dolphin (5219), dragino (5253), dway (5150), easytrack (5056), eelink (5064), egts (5162), enfora (5008), ennfu (5220), eseal (5169), esky (5147), extremtrac (5126), fifotrack (5124), fleetguide (5254), flespi (5149), flexcomm (5142), flexiblereport (5227), flextrack (5090), fox (5105), freedom (5066), freematics (5170), futureway (5213), g1rus (5244), gator (5052), genx (5148), gl100 (5003), gl601 (5257), globalsat (5043), globalstar (5185), gnx (5106), gosafe (5078), gotop (5050), gps056 (5141), gpsgate (5026), gpsmarker (5057), gpsmta (5038), granit (5113), gs100 (5223), gt30 (5131), haicom (5063), homtecs (5104), huasheng (5111), hunterpro (5116), hyn600 (5258), idpl (5110), intellitrac (5037), iotm (5218), its (5179), ivt401 (5153), jimiphoto (5267), jmak (5259), jpkorjar (5122), jt1078 (5263), kenji (5102), khd (5058), l100 (5112), laipac (5048), leafspy (5193), m2c (5157), m2m (5054), maestro (5129), mavlink2 (5224), maxpb (5221), megastek (5024), meiligao (5009), mictrack (5191), milesmate (5176), minifinder (5062), minifinder2 (5187), mobilogix (5216), moovbox (5212), motor (5202), mta6 (5028), mtx (5083), mxt (5087), navigil (5025), ndtpv6 (5243), neos (5183), net (5215), niot (5210), noran (5053), nto (5250), nvs (5101), nyitech (5182), obddongle (5115), oigo (5121), oko (5152), omnicomm (5203), opengts (5159), orbcomm (tanpa port), orion (5070), outsafe (5200), owntracks (5144), pacifictrack (5198), pathaway (5099), piligrim (5059), plugin (5192), polte (5214), portman (5211), positrex (5252), pretrace (5133), pricol (5134), pst (5207), pt215 (5197), pt3000 (5045), pt60 (5164), pui (5249), r12w (5226), r16h (5266), racedynamics (5195), radar (5188), radshid (5265), ramac (5251), raveon (5117), recoda (5151), retranslator (5167), rftrack (5245), riti (5071), robotrack (5163), rst (5196), s168 (5204), sabertek (5166), sanav (5051), sanul (5186), satsol (5184), sigfox (5154), siwi (5135), smartcar (5262), smartsole (5178), smokey (5125), snapper (5256), solarpowered (5201), spot (5156), starcom (5190), starlink (5136), stl060 (5060), supermate (5108), svias (5168), swiftech (5217), t55 (5005), t57 (5155), t622iridium (5248), t800x (5094), taip (5031), techtlt (5189), tek (5173), telemax (5165), telic (5067), teltonikairidium (5268), thinkpower (5228), thinkrace (5098), thuraya (5242), tk102 (5036), tlt2h (5030), tlv (5146), tmg (5132), topin (5199), totem (5007), tr900 (5074), trackbox (5068), trakmate (5127), tramigo (5073), transync (5247), trv (5010), tt8850 (5079), ttnhttp (5261), tytan (5084), tzone (5029), ulbotech (5072), upro (5095), uux (5225), valtrack (5255), visiontek (5069), vlt (5246), vnet (5205), vt200 (5143), vtfms (5145), watch (5093), wli (5209), wondex (5032), wristband (5174), xexun (5006), xexun3 (5264), xirgo (5081), xrb28 (5180), xt013 (5076), xt2400 (5138), ywt (5035)

> **Tips:** Perhatikan protokol yang namanya mirip: `xexun2` didukung tetapi `xexun` dan `xexun3` belum; `gl200` didukung tetapi `gl100` dan `gl601` belum; `jt808` didukung tetapi `jt1078` belum. Pastikan protokol alat Anda sesuai, misalnya dengan melihat port yang dipakai alat tersebut di server Traccar lama.

## Lihat juga

- [Bab 03 — Menghubungkan perangkat GPS](03-perangkat-gps.md)
- [Bab 11 — Perintah ke perangkat](11-perintah.md)
- [Bab 19 — Administrasi server](19-administrasi-server.md)
- [Bab 20 — Migrasi dari Traccar](20-migrasi-traccar.md)
- [Bab 22 — Simulator & uji coba tanpa alat](22-simulator.md)
- [Lampiran D — Konfigurasi](lampiran-d-konfigurasi.md)
