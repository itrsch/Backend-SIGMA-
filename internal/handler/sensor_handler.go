package handler

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"server-room-auth/internal/model"
	"server-room-auth/internal/service"
	"server-room-auth/pkg/response"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type SensorHandler struct {
	sensorService *service.SensorService
}

func NewSensorHandler(service *service.SensorService) *SensorHandler {
	return &SensorHandler{sensorService: service}
}

func (h *SensorHandler) AcknowledgeCriticalAlarm(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil || id == uuid.Nil {
		response.Error(c, http.StatusBadRequest, "ID alarm tidak valid", "ERR_INVALID_ALARM_ID", "")
		return
	}
	if h == nil || h.sensorService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Layanan alarm belum tersedia", "ERR_SERVICE_UNAVAILABLE", "")
		return
	}
	if err := h.sensorService.AcknowledgeCriticalAlarm(id); err != nil {
		if errors.Is(err, service.ErrCriticalAlarmNotFound) {
			response.Error(c, http.StatusNotFound, err.Error(), "ERR_ALARM_NOT_FOUND", "")
			return
		}
		response.Error(c, http.StatusInternalServerError, "Gagal mengakui alarm", "ERR_ACKNOWLEDGE_ALARM", "")
		return
	}
	response.Success(c, http.StatusOK, "Alarm telah diakui untuk ditangani", gin.H{"id": id})
}

// Ambil data sensor dashboard
func (h *SensorHandler) GetDashboardSensors(c *gin.Context) {
	if h.sensorService == nil {
		response.Success(c, http.StatusOK, "Berhasil mengambil data dashboard", []any{})
		return
	}

	data, err := h.sensorService.GetDashboardData()
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil data sensor dashboard", "ERR_FETCH_DASHBOARD", err.Error())
		return
	}

	response.Success(c, http.StatusOK, "Berhasil mengambil data dashboard", data)
}

// Ambil riwayat telemetri sensor
func (h *SensorHandler) GetSensorHistory(c *gin.Context) {
	if h.sensorService == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Riwayat data sensor berhasil dimuat",
			"sensor": gin.H{
				"id":          "-",
				"sensor_code": "-",
				"sensor_name": "-",
				"unit":        "-",
				"status":      model.DeviceStatusOffline,
			},
			"pagination": response.PaginationMeta{
				CurrentPage:  1,
				PerPage:      8,
				TotalRecords: 0,
				TotalPages:   0,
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
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil riwayat sensor", "ERR_FETCH_SENSOR_HISTORY", err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"message":    "Riwayat data sensor berhasil dimuat",
		"sensor":     res.Sensor,
		"pagination": res.Pagination,
		"data":       res.Data,
	})
}

// Ambil konfigurasi ambang batas sensor saat ini
func (h *SensorHandler) GetSensorThreshold(c *gin.Context) {
	if h.sensorService == nil {
		response.Success(c, http.StatusOK, "Data konfigurasi threshold sensor berhasil dimuat", nil)
		return
	}

	sensorQuery := c.Param("id")
	if sensorQuery == "" {
		sensorQuery = c.Query("sensor_id")
	}
	if sensorQuery == "" {
		sensorQuery = c.Query("sensor_code")
	}
	if sensorQuery == "" {
		sensorQuery = c.Query("sensor_name")
	}
	if strings.TrimSpace(sensorQuery) == "" {
		response.Error(c, http.StatusBadRequest, "Parameter sensor_id atau sensor_code wajib diisi", "ERR_MISSING_SENSOR_ID", "")
		return
	}

	res, err := h.sensorService.GetSensorThreshold(sensorQuery)
	if err != nil {
		response.Error(c, http.StatusNotFound, err.Error(), "ERR_SENSOR_NOT_FOUND", "")
		return
	}

	response.Success(c, http.StatusOK, "Data konfigurasi threshold sensor berhasil dimuat", res)
}

// Perbarui konfigurasi ambang batas sensor
func (h *SensorHandler) UpdateSensorThreshold(c *gin.Context) {
	if h.sensorService == nil {
		response.Success(c, http.StatusOK, "Threshold ambang batas sensor berhasil diperbarui", nil)
		return
	}

	var req service.UpdateSensorThresholdRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Format request threshold tidak valid", "ERR_INVALID_PAYLOAD", err.Error())
		return
	}

	if strings.TrimSpace(req.ID) == "" && strings.TrimSpace(req.SensorID) == "" && c.Param("id") != "" {
		req.ID = c.Param("id")
	}

	var updatedBy uuid.UUID
	if uidStr := c.GetString("user_id"); uidStr != "" {
		if parsed, err := uuid.Parse(uidStr); err == nil {
			updatedBy = parsed
		}
	}

	res, err := h.sensorService.UpdateSensorThresholds(req, updatedBy)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error(), "ERR_UPDATE_THRESHOLD", "")
		return
	}

	response.Success(c, http.StatusOK, "Threshold ambang batas sensor berhasil diperbarui", res)
}

// Export riwayat sensor ke format Excel (.xlsx) atau PDF (.pdf)
func (h *SensorHandler) ExportSensorHistory(c *gin.Context) {
	format := strings.ToLower(strings.TrimSpace(c.DefaultQuery("format", "xlsx")))
	if format != "xlsx" && format != "pdf" {
		response.Error(c, http.StatusBadRequest, "Format ekspor tidak didukung. Format yang didukung: xlsx, pdf", "ERR_UNSUPPORTED_EXPORT_FORMAT", "")
		return
	}

	if h.sensorService == nil {
		response.Success(c, http.StatusOK, "Export riwayat data sensor berhasil digenerate", nil)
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

	fileBytes, fileName, contentType, err := h.sensorService.ExportSensorHistory(sensorQuery, startDate, endDate, format)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengekspor riwayat sensor", "ERR_EXPORT_SENSOR", err.Error())
		return
	}

	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Transfer-Encoding", "binary")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", fileName))
	c.Header("Content-Type", contentType)
	c.Header("Content-Length", fmt.Sprintf("%d", len(fileBytes)))

	c.Data(http.StatusOK, contentType, fileBytes)
}

// Import riwayat sensor dari file (.xlsx atau .pdf)
func (h *SensorHandler) ImportSensorHistory(c *gin.Context) {
	if h.sensorService == nil {
		response.Success(c, http.StatusOK, "Import riwayat data sensor berhasil diproses", nil)
		return
	}

	file, fileHeader, err := c.Request.FormFile("file")
	if err != nil {
		response.Error(c, http.StatusBadRequest, "File tidak ditemukan dalam request. Pastikan field form 'file' telah disertakan.", "ERR_MISSING_FILE", "")
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	if ext != ".xlsx" && ext != ".pdf" {
		response.Error(c, http.StatusBadRequest, "Format file tidak didukung. Format yang didukung: .xlsx, .pdf", "ERR_UNSUPPORTED_FILE_FORMAT", "")
		return
	}

	result, err := h.sensorService.ImportSensorHistory(file, fileHeader.Filename)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error(), "ERR_IMPORT_SENSOR", "")
		return
	}

	msg := fmt.Sprintf("Berhasil mengimpor %d baris data riwayat sensor (%d data baru disimpan, %d data duplikat dilewati)",
		result.TotalRows, result.ImportedRows, result.SkippedRows)
	response.Success(c, http.StatusOK, msg, result)
}

// Ambil daftar alarm
func (h *SensorHandler) GetAlarms(c *gin.Context) {
	if h.sensorService == nil {
		response.Success(c, http.StatusOK, "Daftar alarm/peringatan berhasil dimuat", []any{})
		return
	}

	status := c.Query("status")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))

	alarms, err := h.sensorService.GetAlarms(status, limit)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil daftar alarm", "ERR_FETCH_ALARMS", err.Error())
		return
	}

	response.Success(c, http.StatusOK, "Daftar alarm/peringatan berhasil dimuat", alarms)
}

// GetActiveCriticalAlarm mengambil data alarm kritis aktif terbaru untuk modal popup
func (h *SensorHandler) GetActiveCriticalAlarm(c *gin.Context) {
	alarms, err := h.sensorService.GetUnassignedCriticalAlarms()
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal memuat alarm kritis aktif", "ERR_FETCH_ACTIVE_ALARM", err.Error())
		return
	}
	if c.Query("all") == "true" {
		response.Success(c, http.StatusOK, "Data alarm kritis aktif berhasil dimuat", alarms)
		return
	}
	var newest *service.ActiveCriticalAlarmResponse
	if len(alarms) > 0 {
		newest = &alarms[0]
	}
	response.Success(c, http.StatusOK, "Data alarm kritis aktif berhasil dimuat", newest)
}

// Ambil data tabel Manajemen Sensor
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
		response.Error(c, http.StatusInternalServerError, "Gagal memuat data manajemen sensor", "ERR_FETCH_SENSOR_MANAGEMENT", err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Data manajemen sensor berhasil dimuat",
		"summary": res.Summary,
		"data":    res.Data,
	})
}
