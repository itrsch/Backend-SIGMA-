package config

import (
	"log"
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

type Config struct {
	AppPort            string
	DBHost             string
	DBUser             string
	DBPassword         string
	DBName             string
	DBPort             string
	JWTSecret          string
	MQTTBroker         string
	MQTTClientID       string
	MQTTUser           string
	MQTTPassword       string
	MQTTTopicTelemetry string
	MQTTTopicAlert     string
	TelegramBotToken   string
	TelegramDevMode                 bool
	TelegramDevChatID               string
	TelegramReminderIntervalMinutes int
}

var AppConfig Config

func LoadConfig() {
	// Coba load dari .env, abaikan jika tidak ada (untuk mode production)
	err := godotenv.Load()
	if err != nil {
		log.Println("Peringatan: File .env tidak ditemukan, menggunakan environment OS bawaan")
	}

	intervalMinStr := getEnv("TELEGRAM_REMINDER_INTERVAL_MINUTES", "5")
	intervalMin, err := strconv.Atoi(intervalMinStr)
	if err != nil || intervalMin <= 0 {
		intervalMin = 5
	}

	AppConfig = Config{
		AppPort:                         getEnv("APP_PORT", "8080"),
		DBHost:                          getEnv("DB_HOST", "localhost"),
		DBUser:                          getEnv("DB_USER", "postgres"),
		DBPassword:                      getEnv("DB_PASSWORD", "123"),
		DBName:                          getEnv("DB_NAME", "iot_server_room"),
		DBPort:                          getEnv("DB_PORT", "5432"),
		JWTSecret:                       getEnv("JWT_SECRET", "Rahasia_Super_Aman_Sistem_IoT_123!"),
		MQTTBroker:                      getEnv("MQTT_BROKER", "tcp://192.168.10.195:1883"),
		MQTTClientID:                    getEnv("MQTT_CLIENT_ID", "sigma-backend-subscriber"),
		MQTTUser:                        getEnv("MQTT_USER", "admin"),
		MQTTPassword:                    getEnv("MQTT_PASSWORD", "Zxcvgh56^"),
		MQTTTopicTelemetry:              getEnv("MQTT_TOPIC_TELEMETRY", "server_room/telemetry"),
		MQTTTopicAlert:                  getEnv("MQTT_TOPIC_ALERT", "server_room/alerts"),
		TelegramBotToken:                getEnv("TELEGRAM_BOT_TOKEN", "8937590247:AAFghcbeSxhfRKH5FnD4TgN2CaCyLu31yEQ"),
		TelegramDevMode:                 getEnv("TELEGRAM_DEV_MODE", "true") == "true",
		TelegramDevChatID:               getEnv("TELEGRAM_DEV_CHAT_ID", "5398922591"),
		TelegramReminderIntervalMinutes: intervalMin,
	}
}

func getEnv(key, fallback string) string {
	value, exists := os.LookupEnv(key)
	if !exists {
		return fallback
	}
	return value
}
