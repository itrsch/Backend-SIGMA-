# SIGMA Backend

Backend untuk sistem pemantauan dan keamanan ruang server RS Citra Husada Jember. Layanan ini dibangun dengan Go (`Gin` + `GORM` + `PostgreSQL`), terhubung ke perangkat IoT ESP32 melalui MQTT, mesin akses pintu Hikvision, serta Bot Telegram untuk notifikasi dan pengecekan cepat.

---

## Yang Dibutuhkan

- **Go** (mengacu `go.mod`: Go `1.26.3`)
- **PostgreSQL**
- **MQTT Broker** (misalnya Mosquitto) untuk menerima data sensor ESP32
- **Token Bot Telegram** dari `@BotFather` (opsional, jika ingin notifikasi dan bot aktif)

---

## Cara Menjalankan di Lokal

### 1. Siapkan file `.env`

Buat file `.env` di dalam folder `Backend/`. Variabel utama yang dibaca oleh aplikasi (`internal/config/config.go`):

```env
APP_PORT=8081

# Database PostgreSQL
DB_HOST=localhost
DB_PORT=5432
DB_USER=postgres
DB_PASSWORD=password_db
DB_NAME=iot_server_room

# Wajib diisi sebelum server dijalankan
JWT_SECRET=ganti_dengan_secret_yang_panjang_dan_acak

# Opsional: kosongkan saat dev, isi origin spesifik saat production (pisahkan dengan koma)
CORS_ALLOWED_ORIGINS=
# TRUSTED_PROXIES=127.0.0.1,::1,172.16.0.0/12

# Broker MQTT
MQTT_BROKER=tcp://localhost:1883
MQTT_CLIENT_ID=sigma-backend-subscriber
MQTT_USER=
MQTT_PASSWORD=
MQTT_TOPIC_TELEMETRY=server_room/telemetry
MQTT_TOPIC_ALERT=server_room/alerts

# Bot Telegram
TELEGRAM_BOT_TOKEN=
TELEGRAM_REMINDER_INTERVAL_MINUTES=15

# Integrasi Mesin Pintu Hikvision (opsional)
HIKVISION_HOST=
HIKVISION_USER=
HIKVISION_PASSWORD=
HIKVISION_ALLOWED_IPS=
HIKVISION_WEBHOOK_SECRET=
```

> Jika `JWT_SECRET` kosong, server langsung berhenti saat startup.

### 2. Jalankan server

Dari folder `Backend`:

```powershell
go run ./cmd/server
```

Saat server menyala:
- Skema tabel dan index PostgreSQL otomatis dibuat/diperbarui.
- Data awal akun pengguna dan 10 sensor ruang server otomatis disiapkan jika masih kosong.
- Worker MQTT, pemantau offline perangkat, pengingat tiket, listener Bot Telegram, pemantau Hikvision, dan pembersihan data kedaluwarsa berjalan otomatis di latar belakang.

### 3. Build dan jalankan unit test

```powershell
go build ./...
go test ./...
```

---

## Cara Kerja Utama

### 1. Sensor Ruang Server (10 Sensor)
Sistem memantau 10 sensor: `Suhu Ruang Server`, `Suhu Rak Server`, `Kelembapan Ruang Server`, `Kelembapan Rak Server`, `Pintu Ruang Server`, `Deteksi Gerakan`, `Deteksi Getaran Plafon`, `Deteksi Getaran Rak`, `Deteksi Asap`, dan `Deteksi Kebocoran Air`.

- **Kondisi normal:** dicatat ke riwayat setiap 4 jam agar database tidak penuh, sedangkan data grafik tren diringkas per 10 menit WIB (`1d`, `1w`, `1m`, `3m`) dan disimpan hingga 90 hari.
- **Kondisi anomali (`Peringatan` / `Kritis`):** langsung dicatat ke database beserta alarm; jika kondisi masih berlanjut, diperbarui setiap 15 menit.
- **Anti-flapping:** sensor suhu dan kelembapan memakai *hysteresis* dan jeda konfirmasi pemulihan 2 menit sebelum dinyatakan kembali normal.
- **Offline:** perangkat dianggap `Offline` jika tidak mengirim sinyal lebih dari 30 detik.

### 2. Helpdesk & Notifikasi
- Alarm berlevel `Kritis` otomatis membuka tiket Helpdesk (`TKT-XX`) jika belum ada tiket terbuka untuk sensor yang sama.
- Alur tiket: `Aktif` -> ditugaskan ke PIC -> PIC menekan **Kerjakan** (`Proses` / tampil sebagai `Diproses`) -> PIC mengirim umpan balik -> diselesaikan oleh penugas (`Selesai`).
- Notifikasi dikirim ke Telegram dan ke kotak notifikasi web (disimpan 28 hari).

### 3. Perintah Bot Telegram
Bot hanya merespons staf aktif yang Chat ID Telegram-nya sudah terdaftar di data user:
- `/start` atau `/help` — menampilkan daftar perintah
- `/status` — ringkasan status online/offline dan kondisi tiap sensor
- `/datasensor` — nilai pembacaan terkini seluruh sensor
- `/helpdesk` — daftar tiket terbuka terbaru (khusus `Super Admin` dan `IT Support`)

### 4. Akses Ruang Server & Mode Maintenance
- Petugas mengisi tujuan masuk terlebih dahulu di web sebelum menempelkan sidik jari pada mesin Hikvision (batas tunggu 30 menit).
- Selama petugas tercatat berada di dalam ruangan (`Sedang Berlangsung`), sensor gerak dan getaran otomatis masuk mode `Maintenance` agar aktivitas kerja tidak memicu alarm palsu. Sesi yang lupa ditutup otomatis berakhir setelah 4 jam.

### 5. Ekspor Dokumen & Backup
- **Riwayat Sensor:** PDF (`.pdf`)
- **Helpdesk:** PDF (`.pdf`)
- **Report:** Infografik PNG (`.png`) dan Excel (`.xlsx`)
- **Server Access:** Excel (`.xlsx`)
- **Restore Database:** Ekspor dan impor `.sql` khusus `Super Admin`

---

## Ringkasan Endpoint & Hak Akses

Semua rute di bawah `/api/secure/*` wajib menyertakan header:

```text
Authorization: Bearer <token_jwt>
```

Format respons mengikuti pola seragam `{"success": true/false, "message": "...", "data": ...}` (ditambah `pagination` untuk daftar berhalaman atau `error_code` saat gagal).

| Modul | Endpoint Utama | Role yang Diizinkan |
| :--- | :--- | :--- |
| **Autentikasi & Sesi** | `POST /api/login`, `POST /api/secure/logout`, `GET/POST /api/secure/ping`, `POST /api/secure/session/leave` | Login publik (rate-limited); sesi untuk semua user login |
| **Webhook Pintu** | `POST /api/external/hikvision/events` | Mesin Hikvision (IP allowlist / webhook secret) |
| **Dashboard** | `GET /api/secure/dashboard/sensors`, `GET /api/secure/dashboard/trends` | Semua 6 role |
| **Sensor** | `GET /api/secure/sensor/management`, `/history`, `/threshold`<br>`POST/PUT /api/secure/sensor/threshold`<br>`GET /api/secure/sensor/export` | Baca: semua kecuali Security<br>Ubah threshold: Super Admin, IT Support<br>Export PDF: Super Admin, IT Support, Guest |
| **Alarm** | `GET /api/secure/alarm/list`, `/history`<br>`GET/POST /api/secure/alarm/active-critical`<br>`POST /api/secure/alarm/:id/acknowledge` | List/History: semua kecuali Guest<br>Popup kritis: semua 6 role<br>Acknowledge: Super Admin, IT Support |
| **Report** | `GET /api/secure/report/statistics`, `GET /api/secure/report/export` | Super Admin, IT Support |
| **Manajemen User** | `GET /api/secure/users`, `GET /api/secure/users/:id`<br>`POST/PUT/DELETE /api/secure/users...`, `POST /api/secure/users/:id/signature` | Lihat: Super Admin, IT Support<br>Tambah/Ubah/Hapus/TTD: Super Admin |
| **Helpdesk** | `GET /api/secure/helpdesk/tickets`, `/tickets/:id`, `POST/PUT .../work`, `.../feedback`<br>`POST /tickets`, `.../assign`, `.../resolve`, `GET /export` | Lihat, kerjakan, umpan balik: semua kecuali Guest<br>Buat, tugaskan, selesaikan, export PDF: Super Admin, IT Support |
| **Audit Log** | `GET /api/secure/audit/logs` | Super Admin |
| **Server Access** | `GET /api/secure/server-access/active`, `POST/PUT .../purpose`<br>`GET /api/secure/server-access/history`, `/export` | Input tujuan: semua kecuali Guest<br>Riwayat & Export XLSX: Super Admin |
| **Restore Database** | `GET /api/secure/restore/history`, `/export`, `POST /import` | Super Admin |
| **Notifikasi Web** | `GET /api/secure/notifications`, `/unread-count`, `PATCH /read-all`, `/:id/read` | Semua 6 role (isi difilter otomatis per role) |

---

## Struktur Folder

```text
Backend/
├── cmd/server/        # Entry point aplikasi dan wiring dependency
├── internal/
│   ├── config/        # Pembacaan konfigurasi .env
│   ├── model/         # Struct tabel database & konstanta sistem
│   ├── repository/    # Query dan transaksi PostgreSQL
│   ├── service/       # Logika bisnis, worker MQTT, bot Telegram, generator ekspor
│   ├── handler/       # HTTP handler Gin
│   ├── middleware/    # JWT auth, RBAC role, rate limiter, trusted proxy, Hikvision auth
│   └── router/        # Pengaturan rute API & CORS
├── pkg/
│   ├── database/      # Koneksi DB, index, dan seeder
│   ├── jwt/           # Pembuatan & verifikasi token JWT
│   ├── response/      # Wrapper respons JSON standar
│   ├── telegram/      # Pengirim pesan & templat notifikasi Telegram
│   └── utils/         # Hash password, pengolah gambar TTD, kalimat telemetri
└── assets/            # Aset kop surat dan logo untuk dokumen PDF/PNG/XLSX
```
