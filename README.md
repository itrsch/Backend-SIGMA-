# SIGMA Backend - IoT Server Room Monitoring & Security

Backend service untuk Sistem Pemantauan & Keamanan Ruang Server On-Premise **RS Citra Husada Jember**.
Dibangun menggunakan bahasa pemrograman **Golang**, framework **Gin**, ORM **GORM**, database **PostgreSQL**, serta protokol **MQTT (Paho MQTT)** untuk integrasi real-time perangkat IoT ESP32.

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
     - Suhu Ruangan 1 & Suhu Ruangan 2 (°C)
     - Kelembapan Ruangan 1 & Kelembapan Ruangan 2 (%)
     - Deteksi Asap (PPM / Boolean)
     - Keamanan Pintu (Boolean)
     - Sensor Getaran Rak (Boolean)
     - Kebocoran Air (Boolean)
     - Sensor Gerakan PIR (Boolean)
   - **Mekanisme Time View (Jadwal 6x4):** Telemetri rutin disimpan per interval 4 jam untuk menghemat kapasitas database.
   - **Emergency Bypass:** Kondisi abnormal yang melanggar ambang batas (WARNING, CRITICAL, EMERGENCY) otomatis langsung dicatat detik itu juga dan memicu sistem Alarm.
3. **Database Seeder Otomatis:**
   - Menyediakan 25 akun staf rumah sakit (berdasarkan dokumen resmi) + 1 akun Guest.
   - Konfigurasi ambang batas (*threshold*) untuk masing-masing sensor.
4. **CORS Enabled:**
   - Dikonfigurasi dengan `AllowAllOrigins: true` untuk kelancaran integrasi frontend selama masa pengembangan.

---

## 🚀 Panduan Menjalankan Server (Setup & Run)

### 1. Prasyarat
- **Go (Golang)** versi 1.20 ke atas.
- **PostgreSQL** versi 13 ke atas.
- **MQTT Broker** (misal Mosquitto pada IP `192.168.10.195` port `1883` atau localhost).

### 2. Konfigurasi Lingkungan (`.env`)
Salin file `.env.example` menjadi `.env`, lalu sesuaikan kredensial database dan broker MQTT:
```env
APP_PORT=8080

# Konfigurasi Database
DB_HOST=localhost
DB_PORT=5432
DB_USER=postgres
DB_PASSWORD=123
DB_NAME=iot_server_room

# Keamanan JWT
JWT_SECRET=super_secret_jwt_key_here

# Konfigurasi MQTT Broker
MQTT_BROKER=tcp://192.168.10.195:1883
MQTT_CLIENT_ID=sigma-backend-subscriber
MQTT_TOPIC_TELEMETRY=server_room/telemetry
MQTT_TOPIC_ALERT=server_room/alerts
```

### 3. Menjalankan Server
```bash
go run cmd/server/main.go
```
*Server akan berjalan di `http://localhost:8080`. Tabel database dan data seeder pengguna/sensor otomatis disiapkan.*

### 4. Reset & Migrasi Ulang Database (Jika Diperlukan)
Untuk membersihkan data dan me-reset konfigurasi awal:
```bash
go run scripts/drop_tables.go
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
    "nik": "0715.02124",
    "password": "rsch123"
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
      "tipe_pegawai": "internal",
      "id_telegram": "@Wicwiky"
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
        "sensor_name": "Suhu Ruangan 1",
        "unit": "°C",
        "current_value": 22.5,
        "status": "NORMAL",
        "min_threshold": 18,
        "max_threshold": 24,
        "last_updated": "2026-10-02T09:30:00Z"
      },
      {
        "sensor_id": "b3e1501c-7f55-46a2-b91c-15a9526732ef",
        "sensor_name": "Deteksi Asap",
        "unit": "Boolean",
        "current_value": 0,
        "status": "OFFLINE",
        "min_threshold": 0,
        "max_threshold": 0,
        "last_updated": "2026-09-29T14:30:00Z"
      },
      {
        "sensor_id": "8f31b26c-31a4-44b2-9a3b-15b9487723af",
        "sensor_name": "Sensor Getaran",
        "unit": "Boolean",
        "current_value": 0,
        "status": "NORMAL",
        "min_threshold": 0,
        "max_threshold": 2,
        "last_updated": "2026-10-02T12:00:00Z"
      }
    ]
  }
  ```
  *(Catatan Sensor Getaran & Gerakan: Unit tetap `Boolean` (`0` atau `1`), namun penentuan status dievaluasi berdasarkan durasi aktif: Normal $\le 2$ detik, Peringatan $3 - 4$ detik, Kritis $\ge 5$ detik).*

---

### 3. Riwayat Telemetri Sensor (Grafik & Tren)
- **Method:** `GET`
- **Endpoint:** `/api/secure/sensor/history`
- **Query Parameter (Opsional):**
  - `sensor_id`: Filter berdasarkan UUID sensor tertentu
  - `limit`: Jumlah data maksimal yang diambil (default: 100)
  - Contoh: `/api/secure/sensor/history?sensor_id=90ba95ba-7b7d-419b-a7eb-6c84b1220a2e&limit=50`
- **Hak Akses:** Super Admin, IT Support, Engineering, Guest

---

### 4. Daftar & Riwayat Alarm (Peringatan Bahaya)
- **Method:** `GET`
- **Endpoint:** `/api/secure/alarm/list` atau `/api/secure/alarm/history`
- **Query Parameter (Opsional):**
  - `status`: Filter status alarm (`ACTIVE`, `ACKNOWLEDGED`, `RESOLVED`)
  - `limit`: Jumlah data maksimal (default: 50)
  - Contoh: `/api/secure/alarm/list?status=ACTIVE`
- **Hak Akses:** Super Admin, IT Support, Security, Engineering, Manajemen

---

### 5. Riwayat Akses Pintu (Access Log Hikvision)
- **Method:** `GET`
- **Endpoint:** `/api/secure/audit/access-logs`
- **Query Parameter (Opsional):**
  - `limit`: Jumlah baris (default: 50)
- **Hak Akses:** Super Admin, IT Support
- **Format Data:** Memuat riwayat sidik jari (*Fingerprint*) dan tombol darurat (*Exit Button*) lengkap dengan data pengguna dan sensor pintu terkait.

---

## 🛡️ Matriks Hak Akses (RBAC)

| Menu / Fitur | Super Admin | IT Support | Engineering | Security | Manajemen | Guest |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: |
| **Dashboard Status & Sensor** | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Riwayat Sensor & Data Monitoring** | ✅ | ✅ | ✅ | ❌ | ❌ | ✅ |
| **Ubah Ambang Batas (Threshold)** | ✅ | ✅ | ❌ | ❌ | ❌ | ❌ |
| **Alarm / Peringatan** | ✅ | ✅ | ✅ | ✅ | ✅ | ❌ |
| **Manajemen Pengguna (CRUD Users)** | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ |
| **Helpdesk (Lihat & Update Tiket)** | ✅ | ✅ | ✅ | ✅ | ✅ | ❌ |
| **Helpdesk (Buat Tiket Baru & Import)** | ✅ | ✅ | ❌ | ❌ | ❌ | ❌ |
| **Audit Log & Access Log Pintu** | ✅ | ✅ | ❌ | ❌ | ❌ | ❌ |
