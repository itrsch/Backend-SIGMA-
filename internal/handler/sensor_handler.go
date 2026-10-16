package handler

import (
	"net/http"
	"strconv"

	"server-room-auth/internal/service"

	"github.com/gin-gonic/gin"
)

type SensorHandler struct {
	sensorService *service.SensorService
}

func NewSensorHandler(service *service.SensorService) *SensorHandler {
	return &SensorHandler{sensorService: service}
}

// Mengembalikan data sensor dashboard
func (h *SensorHandler) GetDashboardSensors(c *gin.Context) {
	if h.sensorService == nil {
		c.JSON(http.StatusOK, gin.H{"message": "Berhasil mengambil data dashboard", "data": []any{}})
		return
	}

	data, err := h.sensorService.GetDashboardData()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal mengambil data sensor dashboard"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Berhasil mengambil data dashboard",
		"data":    data,
	})
}

// Mengembalikan riwayat telemetri sensor
func (h *SensorHandler) GetSensorHistory(c *gin.Context) {
	if h.sensorService == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Riwayat data sensor berhasil dimuat",
			"data":    []any{},
		})
		return
	}

	sensorID := c.Query("sensor_id")
	limitStr := c.DefaultQuery("limit", "100")
	limit, _ := strconv.Atoi(limitStr)

	histories, err := h.sensorService.GetSensorHistory(sensorID, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal mengambil riwayat sensor"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Riwayat data sensor berhasil dimuat",
		"data":    histories,
	})
}

// Mengembalikan daftar alarm
func (h *SensorHandler) GetAlarms(c *gin.Context) {
	if h.sensorService == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Daftar alarm/peringatan berhasil dimuat",
			"data":    []any{},
		})
		return
	}

	status := c.Query("status")
	limitStr := c.DefaultQuery("limit", "50")
	limit, _ := strconv.Atoi(limitStr)

	alarms, err := h.sensorService.GetAlarms(status, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal mengambil daftar alarm"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Daftar alarm/peringatan berhasil dimuat",
		"data":    alarms,
	})
}

