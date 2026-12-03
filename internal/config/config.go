package config

import (
	"log"
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

const (
	DefaultJWTSecret      = "Rahasia_Super_Aman_Sistem_IoT_123!"
	DefaultTrustedProxies = "127.0.0.1,::1,172.16.0.0/12"
)

type Config struct {
	AppPort                         string
	DBHost                          string
	DBUser                          string
	DBPassword                      string
	DBName                          string
	DBPort                          string
	JWTSecret                       string
	CORSAllowedOrigins              string
	TrustedProxies                  string
	MQTTBroker                      string
	MQTTClientID                    string
	MQTTUser                        string
	MQTTPassword                    string
	MQTTTopicTelemetry              string
	MQTTTopicAlert                  string
	TelegramBotToken                string
	TelegramReminderIntervalMinutes int
	HikvisionHost                   string
	HikvisionUser                   string
	HikvisionPassword               string
	HikvisionAllowedIPs             string
	HikvisionWebhookSecret          string
}

var AppConfig Config

func LoadConfig() {
	// Coba load dari .env di root direktori atau relative path (misal jika dijalankan dari cmd/server)
	if err := godotenv.Load(); err != nil {
		if err2 := godotenv.Load("../../.env"); err2 != nil {
			if err3 := godotenv.Load("../.env"); err3 != nil {
				log.Println("Peringatan: File .env tidak ditemukan, menggunakan environment OS bawaan")
			}
		}
	}

	intervalMinStr := getEnv("TELEGRAM_REMINDER_INTERVAL_MINUTES", "15")
	intervalMin, err := strconv.Atoi(intervalMinStr)
	if err != nil || intervalMin <= 0 {
		intervalMin = 15
	}

	AppConfig = Config{
		AppPort:                         getEnv("APP_PORT", "8081"),
		DBHost:                          getEnv("DB_HOST", "localhost"),
		DBUser:                          getEnv("DB_USER", "postgres"),
		DBPassword:                      getEnv("DB_PASSWORD", "123"),
		DBName:                          getEnv("DB_NAME", "iot_server_room"),
		DBPort:                          getEnv("DB_PORT", "5432"),
		JWTSecret:                       getEnv("JWT_SECRET", DefaultJWTSecret),
		CORSAllowedOrigins:              getEnv("CORS_ALLOWED_ORIGINS", ""),
		TrustedProxies:                  getEnv("TRUSTED_PROXIES", DefaultTrustedProxies),
		MQTTBroker:                      getEnv("MQTT_BROKER", "tcp://192.168.10.195:1883"),
		MQTTClientID:                    getEnv("MQTT_CLIENT_ID", "sigma-backend-subscriber"),
		MQTTUser:                        getEnv("MQTT_USER", "admin"),
		MQTTPassword:                    getEnv("MQTT_PASSWORD", "Zxcvgh56^"),
		MQTTTopicTelemetry:              getEnv("MQTT_TOPIC_TELEMETRY", "server_room/telemetry"),
		MQTTTopicAlert:                  getEnv("MQTT_TOPIC_ALERT", "server_room/alerts"),
		TelegramBotToken:                getEnv("TELEGRAM_BOT_TOKEN", "8937590247:AAFghcbeSxhfRKH5FnD4TgN2CaCyLu31yEQ"),
		TelegramReminderIntervalMinutes: intervalMin,
		HikvisionHost:                   getEnv("HIKVISION_HOST", "http://192.168.10.197"),
		HikvisionUser:                   getEnv("HIKVISION_USER", "admin"),
		HikvisionPassword:               getEnv("HIKVISION_PASSWORD", "teratai22"),
		HikvisionAllowedIPs:             getEnv("HIKVISION_ALLOWED_IPS", ""),
		HikvisionWebhookSecret:          getEnv("HIKVISION_WEBHOOK_SECRET", ""),
	}
}

func getEnv(key, fallback string) string {
	value, exists := os.LookupEnv(key)
	if !exists {
		return fallback
	}
	return value
}
