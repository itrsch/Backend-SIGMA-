package handler

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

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
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Berhasil mengambil data dashboard",
			"data":    []any{},
		})
		return
	}

	data, err := h.sensorService.GetDashboardData()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "Gagal mengambil data sensor dashboard",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Berhasil mengambil data dashboard",
		"data":    data,
	})
}

// Mengembalikan riwayat telemetri sensor (Detail Status Perangkat -> Tab Riwayat)
func (h *SensorHandler) GetSensorHistory(c *gin.Context) {
	if h.sensorService == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Riwayat data sensor berhasil dimuat",
			"sensor": gin.H{
				"sensor_id":   "-",
				"sensor_code": "-",
				"sensor_name": "-",
				"unit":        "-",
				"status":      "Offline",
			},
			"pagination": gin.H{
				"current_page": 1,
				"limit":        8,
				"total_rows":   0,
				"total_pages":  0,
			},
			"data": []any{},
		})
		return
	}

	sensorID := c.Query("sensor_id")
	if sensorID == "" {
		sensorID = c.Query("sensor_code")
	}
	startDate := c.Query("start_date")
	endDate := c.Query("end_date")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "8"))

	res, err := h.sensorService.GetSensorHistoryData(sensorID, startDate, endDate, page, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "Gagal mengambil riwayat sensor: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"message":    "Riwayat data sensor berhasil dimuat",
		"sensor":     res.Sensor,
		"pagination": res.Pagination,
		"total":      res.Total,
		"data":       res.Data,
	})
}

// Export riwayat sensor ke format Excel (.xlsx) atau PDF (.pdf)
func (h *SensorHandler) ExportSensorHistory(c *gin.Context) {
	if h.sensorService == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Export riwayat data sensor berhasil digenerate",
		})
		return
	}

	sensorQuery := c.Query("sensor_code")
	if sensorQuery == "" {
		sensorQuery = c.Query("sensor_id")
	}
	if sensorQuery == "" {
		sensorQuery = c.Query("sensors")
	}

	startDate := c.Query("start_date")
	endDate := c.Query("end_date")
	format := c.DefaultQuery("format", "excel")

	fileBytes, fileName, contentType, err := h.sensorService.ExportSensorHistory(sensorQuery, startDate, endDate, format)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "Gagal mengekspor riwayat sensor: " + err.Error(),
		})
		return
	}

	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Transfer-Encoding", "binary")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", fileName))
	c.Header("Content-Type", contentType)
	c.Header("Content-Length", fmt.Sprintf("%d", len(fileBytes)))

	c.Data(http.StatusOK, contentType, fileBytes)
}

// ImportSensorHistory menangani upload file riwayat sensor (.xlsx atau .pdf)
func (h *SensorHandler) ImportSensorHistory(c *gin.Context) {
	if h.sensorService == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Import riwayat data sensor berhasil diproses",
		})
		return
	}

	file, fileHeader, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   "File tidak ditemukan dalam request. Pastikan field form 'file' telah disertakan.",
		})
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	if ext != ".xlsx" && ext != ".pdf" {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   "Format file tidak didukung. Format yang didukung: .xlsx, .pdf",
		})
		return
	}

	result, err := h.sensorService.ImportSensorHistory(file, fileHeader.Filename)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("Berhasil mengimpor %d baris data riwayat sensor (%d data baru disimpan, %d data duplikat dilewati)",
			result.TotalRows, result.ImportedRows, result.SkippedRows),
		"data": result,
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
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "Gagal mengambil daftar alarm",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Daftar alarm/peringatan berhasil dimuat",
		"data":    alarms,
	})
}

// Mengembalikan data tabel Manajemen Sensor (tabel 9 sensor + KPI summary)
func (h *SensorHandler) GetSensorManagement(c *gin.Context) {
	if h.sensorService == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Data manajemen sensor berhasil dimuat",
			"summary": gin.H{
				"total_sensor": 0,
				"online":       0,
				"offline":      0,
			},
			"data": []any{},
		})
		return
	}

	search := c.Query("search")
	if search == "" {
		search = c.Query("q")
	}
	sensorType := c.Query("sensor_type")
	if sensorType == "" {
		sensorType = c.Query("type")
	}
	status := c.Query("status")

	res, err := h.sensorService.GetSensorManagementData(search, sensorType, status)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Gagal memuat data manajemen sensor: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Data manajemen sensor berhasil dimuat",
		"summary": res.Summary,
		"data":    res.Data,
	})
}

