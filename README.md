# SIGMA Backend - IoT Server Room Monitoring & Security

Backend service untuk Sistem Pemantauan & Keamanan Ruang Server On-Premise **RS Citra Husada Jember**.
Dibangun menggunakan bahasa pemrograman **Golang**, framework **Gin**, ORM **GORM**, database **PostgreSQL**, serta protokol **MQTT (Paho MQTT)** untuk integrasi real-time perangkat IoT ESP32 dan **Telegram Bot API** untuk sistem notifikasi alarm & otomatisasi tiket helpdesk.

---

## 🛠️ Fitur Utama

1. **Autentikasi & Otorisasi Ketat (RBAC):**
   - Autentikasi berbasis token **JWT** (`golang-jwt/jwt/v5`) dengan masa berlaku 24 jam.
   - Keamanan hashing password menggunakan **bcrypt**.
   - **Rate Limiter:** Mencegah brute-force dengan memblokir IP setelah 3x gagal login secara bertingkat (1m, 2m, 4m, dst).
   - **Role-Based Access Control (RBAC):** Mendukung 6 level pengguna (*Super Admin, IT Support, Engineering, Security, Manajemen, Guest*).

2. **Monitoring IoT Real-Time (ESP32 via MQTT):**
   - Berlangganan (Subscribe) ke broker MQTT (`server_room/telemetry` & `server_room/alerts`).
   - Pemantauan 9 sensor utama:
     - Suhu Ruang Server & Suhu Rak Server (°C)
     - Kelembapan Ruang Server & Kelembapan Rak Server (%)
     - Deteksi Asap (Boolean)
     - Pintu Ruang Server (Boolean)
     - Deteksi Getaran (Boolean)
     - Deteksi Kebocoran Air (Boolean)
     - Deteksi Gerakan (Boolean)
   - **Mekanisme Time View (Jadwal 6x4):** Telemetri rutin disimpan per interval 4 jam untuk menghemat kapasitas database.
   - **Emergency Bypass:** Kondisi abnormal yang melanggar ambang batas (Peringatan, Kritis, Darurat) otomatis langsung dicatat detik itu juga dan memicu sistem Alarm & Notifikasi.

3. **Notifikasi Telegram Bot Real-Time (`@citrahusada_iot_bot`):**
   - **Peringatan Anomali Sensor:** Mengirim notifikasi otomatis saat terjadi bahaya level `Peringatan`, `Kritis`, dan `Darurat`.
   - **Format HTML Elegan & Estetik:** Tata letak rapi, sejajar, menggunakan ikon IoT intuitif (`📟`, `⚡`, `📊`, `🎯`, `🕒`, `🎫`) tanpa adanya informasi yang duplikat.
   - **Perintah Interaktif Bot (Long Polling):**
     - `/status` — Memeriksa status real-time seluruh sensor di ruang server.
     - `/suhu` — Ringkasan cepat sensor suhu & kelembapan.
     - `/helpdesk` — Daftar tiket helpdesk yang masih berstatus OPEN.
   - **Anti-Spam Cooldown:** Penahanan notifikasi selama 5 menit per sensor untuk mencegah spam.

4. **Otomatisasi Tiket Helpdesk:**
   - **Auto-Ticket Generation:** Anomali level `Kritis` dan `Darurat` otomatis membuat tiket Helpdesk baru (`#HD-YYYYMMDDHHMMSS`) di PostgreSQL.
   - **Integrasi Langsung:** Nomor tiket otomatis dicantumkan pada notifikasi Telegram tanpa keterangan status berlebih.
   - Level `Peringatan` dikirim ke Telegram sebagai peringatan dini tanpa membuat tiket Helpdesk agar antrean helpdesk tetap efisien.

5. **Database Seeder Otomatis:**
   - Menyediakan 25 akun staf rumah sakit (berdasarkan dokumen resmi) + 1 akun Guest.
   - Konfigurasi ambang batas (*threshold*) untuk masing-masing sensor.

6. **CORS Enabled:**
   - Dikonfigurasi dengan `AllowAllOrigins: true` untuk kelancaran integrasi frontend selama masa pengembangan.

---

## 🚀 Panduan Menjalankan Server (Setup & Run)

### 1. Prasyarat
- **Go (Golang)** versi 1.20 ke atas.
- **PostgreSQL** versi 13 ke atas.
- **MQTT Broker** (misal Mosquitto pada IP `192.168.100.4` port `1883` atau localhost).
- **Telegram Bot Token** (dari `@BotFather`).

### 2. Konfigurasi Lingkungan (`.env`)
Salin file `.env.example` menjadi `.env`, lalu sesuaikan kredensial database, broker MQTT, dan bot Telegram:
```env
APP_PORT=8080

# Konfigurasi Database
DB_HOST=localhost
DB_PORT=5432
DB_USER=
DB_PASSWORD=
DB_NAME=iot_server_room

# Keamanan JWT
JWT_SECRET=super_secret_jwt_key_here

# Konfigurasi MQTT Broker
MQTT_BROKER=tcp://192.168.100.4:1883
MQTT_CLIENT_ID=sigma-backend-subscriber
MQTT_TOPIC_TELEMETRY=server_room/telemetry
MQTT_TOPIC_ALERT=server_room/alerts

# Konfigurasi Telegram Bot
TELEGRAM_BOT_TOKEN=your_telegram_bot_token_here
TELEGRAM_DEV_MODE=true
TELEGRAM_DEV_CHAT_ID=your_chat_id_here
```

### 3. Menjalankan Server
```bash
go run cmd/server/main.go
```
*Server akan berjalan di `http://localhost:8080`. Tabel database, seeder pengguna/sensor, serta Telegram Bot Command Listener otomatis aktif.*

### 4. Reset & Migrasi Ulang Database (Jika Diperlukan)
Untuk membersihkan data dan me-reset konfigurasi awal:
```bash
go run scripts/drop_tables.go
```

---

## 📱 Contoh Tampilan Notifikasi Telegram

```text
🚨 NOTIFIKASI ALARM KRITIS
🏥 RS CITRA HUSADA • RUANG SERVER
━━━━━━━━━━━━━━━━━━━━━━━━━━
📋 Judul          : Peringatan Suhu Melebihi Batas Normal
📟 Perangkat      : Suhu Ruang Server
⚡ Tingkat Bahaya : Kritis
📊 Nilai Sensor   : 32.50 °C
🎯 Ambang Batas   : 18.00 – 27.00 °C
🕒 Waktu Kejadian : 06 Okt 2026, 14:28:15 WIB
━━━━━━━━━━━━━━━━━━━━━━━━━━
🎫 Tiket Helpdesk : #HD-20261006142815
━━━━━━━━━━━━━━━━━━━━━━━━━━
```

---

## 📖 Panduan API untuk Tim Frontend

Base URL: `http://localhost:8080`

### 1. Autentikasi (Login)
- **Method:** `POST`
- **Endpoint:** `/api/login`
- **Request Body (JSON):**
  ```json
  {
    "nik": "",
    "password": ""
  }
  ```
  *(Catatan: Akun Guest menggunakan `nik: "guest"` dan `password: "guest123"`)*
- **Response Sukses (200 OK):**
  ```json
  {
    "message": "Login berhasil",
    "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
    "user": {
      "id": "c1f7b...",
      "nik": "0715.02124",
      "nama": "Agung Sunaryo, S.Kom",
      "role": "Super Admin",
      "jabatan": "Penanggung Jawab Informasi dan Teknologi",
      "unit": "IT",
      "id_telegram": "@"
    }
  }
  ```

> **Semua Endpoint Terproteksi Wajib Mengirimkan Header:**  
> `Authorization: Bearer <token_jwt>`

---

### 2. Dashboard Pemantauan Sensor (Real-time Snapshot)
- **Method:** `GET`
- **Endpoint:** `/api/secure/dashboard/sensors`
- **Hak Akses:** Super Admin, IT Support, Engineering, Security, Manajemen, Guest
- **Response Sukses (200 OK):**
  ```json
  {
    "message": "Berhasil mengambil data dashboard",
    "data": [
      {
        "sensor_id": "90ba95ba-7b7d-419b-a7eb-6c84b1220a2e",
        "sensor_name": "Suhu Ruang Server",
        "unit": "°C",
        "current_value": 22.5,
        "status": "Normal",
        "min_threshold": 18,
        "max_threshold": 24,
        "last_updated": "2026-10-02T09:30:00Z"
      }
    ]
  }
  ```

---

### 3. Riwayat Telemetri Sensor (Detail Status Perangkat -> Tab Riwayat)
- **Method:** `GET`
- **Endpoint:** `/api/secure/sensor/history`
- **Hak Akses:** `Super Admin`, `IT Support`, `Engineering`, `Guest`
- **Query Parameter (Opsional):**
  - `sensor_id` : Kode sensor (`SHU-01`, `SHU-02`, `HUM-01`, `HUM-02`) atau UUID database (default: `SHU-01`)
  - `start_date` : Filter tanggal awal (format: `YYYY-MM-DD` atau ISO 8601)
  - `end_date` : Filter tanggal akhir (format: `YYYY-MM-DD` atau ISO 8601)
  - `page` : Halaman data (default: `1`)
  - `limit` : Jumlah baris per halaman (default: `8`)
- **Format Respons JSON (Bersih & Profesional):**
  ```json
  {
    "success": true,
    "message": "Riwayat data sensor berhasil dimuat",
    "sensor": {
      "sensor_id": "SHU-01",
      "sensor_name": "Suhu Ruang Server",
      "unit": "°C",
      "is_online": true,
      "status": "Online"
    },
    "pagination": {
      "current_page": 1,
      "limit": 8,
      "total_rows": 33,
      "total_pages": 5
    },
    "data": [
      {
        "id": "01f1855a-bd66-4b7e-8401-8945b2006aa7",
        "sensor_value": 29.39,
        "kondisi": "Peringatan",
        "recorded_at": "2026-10-20T15:17:05.133492+07:00"
      }
    ]
  }
  ```
- **Logika Ingestion & Penyimpanan ke Database:**
  - **Kondisi SELAIN Normal (Peringatan / Kritis / Darurat):** Selalu disimpan ke database setiap kali paket data diterima dari perangkat IoT (real-time stream).
  - **Transisi Pulih ke Normal (Recovery Checkpoint):** Begitu status pulih kembali Normal, langsung disimpan 1 kali seketika ke database sebagai penanda pemulihan, dan mereset titik awal 4 jam berikutnya.
  - **Kondisi Terus-menerus Normal:** Hanya disimpan 1 kali setiap interval 4 jam (Time View 6x4) untuk efisiensi penyimpanan database.

---

### 4. Daftar & Riwayat Alarm (Peringatan Bahaya)
- **Method:** `GET`
- **Endpoint:** `/api/secure/alarm/list` atau `/api/secure/alarm/history`
- **Query Parameter (Opsional):** `status`, `limit`

---

### 5. Riwayat Akses Pintu (Access Log Hikvision)
- **Method:** `GET`
- **Endpoint:** `/api/secure/audit/access-logs`

---

### 6. Manajemen Pengguna - Melihat Data Pengguna (View All Users)
- **Method:** `GET`
- **Endpoint:** `/api/secure/users`
- **Hak Akses:** `Super Admin` dan `IT Support`
- **Query Parameter (Opsional):**
  - `search` / `q` : Filter pencarian berdasarkan nama, username, email, NIK, atau role
  - `role` : Filter role tertentu (`Super Admin`, `IT Support`, `Engineering`, `Security`, `Manajemen`, `Guest`)
  - `status` : Filter status (`Aktif` / `Nonaktif`)
  - `page` : Halaman data (default: `1`)
  - `limit` : Jumlah data per halaman (default: `10`)
- **Fitur Khusus:**
  - Menyediakan `summary` 3 card KPI: `total_pengguna`, `user_aktif`, `total_role`
  - Menyediakan `pagination` metadata
  - Format waktu Indonesia WIB (`terakhir_login`, `created_at_text`)

---

### 7. Manajemen Pengguna - Membuat Data Pengguna (Create User)
- **Method:** `POST`
- **Endpoint:** `/api/secure/users`
- **Hak Akses:** `Super Admin` ONLY (IT Support & Role lain akan menerima HTTP `403 Forbidden`)
- **Body JSON:**
  ```json
  {
    "nama_lengkap": "Andreas Dwi Ananda",
    "email": "andredwi@rscitrahusada.id",
    "nik": "0715.02199",
    "username": "andredwi",
    "nomor_telepon": "081234567891",
    "id_telegram": "@andredwi",
    "role": "IT Support",
    "status": "Aktif",
    "password": "Password123",
    "konfirmasi_password": "Password123"
  }
  ```

### 8. Manajemen Pengguna - Melihat Detail Pengguna (Detail User)
- **Method:** `GET`
- **Endpoint:** `/api/secure/users/:id` (bisa menggunakan UUID `id` atau `nik`)
- **Hak Akses:** `Super Admin` dan `IT Support`
- **Response `200 OK`:** Mengembalikan data detail lengkap pengguna (nama lengkap, username, NIK, email, no_hp, role, jabatan, unit, status, tanggal dibuat, terakhir login).

---

### 9. Manajemen Pengguna - Mengubah Data Pengguna (Update User)
- **Method:** `PUT`
- **Endpoint:** `/api/secure/users/:id` (bisa menggunakan UUID `id` atau `nik`)
- **Hak Akses:** `Super Admin` ONLY (IT Support & Role lain menerima HTTP `403 Forbidden`)
- **Body JSON:**
  ```json
  {
    "nama_lengkap": "Andi Pratama",
    "email": "andi.pratama@rs-citrahusada.id",
    "username": "andipratama",
    "nomor_telepon": "081234567890",
    "id_telegram": "@jaoao",
    "role": "IT Support",
    "status": "Aktif",
    "jabatan": "Staf IT",
    "password_baru": "PasswordBaru123",
    "konfirmasi_password": "PasswordBaru123"
  }
  ```
  *(Catatan: `password_baru` bersifat opsional. Jika dikosongkan, password lama tidak akan diubah).*

---

### 10. Manajemen Pengguna - Menghapus Pengguna (Delete User)
- **Method:** `DELETE`
- **Endpoint:** `/api/secure/users/:id` (bisa menggunakan UUID `id` atau `nik`)
- **Hak Akses:** `Super Admin` ONLY (IT Support & Role lain menerima HTTP `403 Forbidden`)
- **Fitur Keamanan:**
  - Dilengkapi *safety guard* pencegahan hapus akun sendiri (*self-delete prevention*) bagi Super Admin yang sedang aktif login.
  - Mencegah penghapusan satu-satunya akun Super Admin aktif di dalam sistem.

---

### 11. Manajemen Sensor - Menampilkan Data Tabel Sensor (Sensor Management)
- **Method:** `GET`
- **Endpoint:** `/api/secure/sensor/management`
- **Hak Akses:** `Super Admin`, `IT Support`, `Engineering`, `Guest` (Security & Manajemen Forbidden)
- **Query Parameter (Opsional):**
  - `search` / `q` : Filter pencarian (berdasarkan nama sensor, sensor ID, atau kondisi)
  - `sensor_type` / `type` : Filter jenis sensor (`Suhu`, `Kelembapan`, `Asap`, `Pintu`, `Getaran`, `Kebocoran Air`, `Gerakan`)
  - `status` : Filter status (`Online`, `Offline`, `Normal`, `Peringatan`, `Kritis`, `Darurat`)
- **Format Respons JSON:**
  ```json
  {
    "success": true,
    "message": "Data manajemen sensor berhasil dimuat",
    "summary": {
      "total_sensor": 9,
      "online": 6,
      "offline": 3
    },
    "data": [
      {
        "id": "003727fa-d85a-4eda-8eb5-67f0e1ec6297",
        "sensor_id": "SHU-01",
        "sensor_name": "Suhu Ruang Server",
        "sensor_type": "Suhu",
        "unit": "°C",
        "kondisi": "27.5 °C",
        "raw_value": 27.50,
        "status": "Peringatan",
        "is_online": true,
        "last_update": "2026-10-23T14:20:00+07:00",
        "threshold_saat_ini": "Normal: ≤26 °C | Peringatan: 27 - 29 °C | Kritis: ≥ 30 °C",
        "threshold_list": [
          { "level": "Normal", "label": "Normal: ≤26 °C" },
          { "level": "Peringatan", "label": "Peringatan: 27 - 29 °C" },
          { "level": "Kritis", "label": "Kritis: ≥ 30 °C" }
        ]
      }
    ]
  }
  ```
- **Karakteristik & Konsistensi Data:**
  - `lokasi` telah dihapus total dari payload (sesuai arahan perbaikan desain).
  - Teks kondisi sensor boolean 100% konsisten:
    - Normal (0) = `"Tidak Terdeteksi"` (kecuali Pintu = `"Tertutup"`).
    - Aktif (1) = `"Terdeteksi"` (kecuali Pintu = `"Terbuka"`).
  - Jika sensor offline / belum mengirim data: `kondisi` = `"-"`, `last_update` = `null`.

---

## 🛡️ Matriks Hak Akses (RBAC)

| Menu / Fitur | Super Admin | IT Support | Engineering | Security | Manajemen | Guest |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: |
| **Dashboard Status & Sensor** | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Manajemen Sensor: Lihat Tabel Data** | ✅ | ✅ | ✅ | ❌ | ❌ | ✅ |
| **Riwayat Sensor & Data Monitoring** | ✅ | ✅ | ✅ | ❌ | ❌ | ✅ |
| **Ubah Ambang Batas (Threshold)** | ✅ | ✅ | ❌ | ❌ | ❌ | ❌ |
| **Alarm / Peringatan** | ✅ | ✅ | ✅ | ✅ | ✅ | ❌ |
| **Manajemen Pengguna: Lihat & Detail** | ✅ | ✅ | ❌ | ❌ | ❌ | ❌ |
| **Manajemen Pengguna: Tambah Pengguna** | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ |
| **Manajemen Pengguna: Ubah Data** | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ |
| **Manajemen Pengguna: Hapus Pengguna** | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ |
| **Helpdesk (Lihat & Update Tiket)** | ✅ | ✅ | ✅ | ✅ | ✅ | ❌ |
| **Helpdesk (Buat Tiket Baru & Import)** | ✅ | ✅ | ❌ | ❌ | ❌ | ❌ |
| **Audit Log & Access Log Pintu** | ✅ | ✅ | ❌ | ❌ | ❌ | ❌ |
