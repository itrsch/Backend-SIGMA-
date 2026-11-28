package handler

import (
	"errors"
	"net/http"
	"strings"

	"server-room-auth/internal/service"
	"server-room-auth/pkg/response"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type ReportHandler struct {
	reportService *service.ReportService
}

func NewReportHandler(reportService *service.ReportService) *ReportHandler {
	return &ReportHandler{reportService: reportService}
}

// GetReportStatistics menangani permintaan data statistik diagram donat laporan tiket insiden dan kondisi sensor
func (h *ReportHandler) GetReportStatistics(c *gin.Context) {
	if h.reportService == nil {
		response.Success(c, http.StatusOK, "Data statistik laporan berhasil dimuat", gin.H{})
		return
	}

	sensorFilter := c.Query("sensor")
	startDate := c.Query("start_date")
	endDate := c.Query("end_date")

	data, err := h.reportService.GetReportStatistics(sensorFilter, startDate, endDate)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal memuat data statistik laporan", "ERR_REPORT_STATS_FAILED", err.Error())
		return
	}

	response.Success(c, http.StatusOK, "Data statistik laporan berhasil dimuat", data)
}

// ExportReport menangani unduhan berkas laporan tiket insiden dan kondisi sensor resmi dalam format gambar (.png) atau lembar kerja Excel (.xlsx)
func (h *ReportHandler) ExportReport(c *gin.Context) {
	if h.reportService == nil {
		response.Error(c, http.StatusInternalServerError, "Layanan ekspor laporan belum diinisialisasi", "ERR_SERVICE_UNAVAILABLE", "")
		return
	}

	format := c.Query("format")
	sensorFilter := c.Query("sensor")
	startDate := c.Query("start_date")
	endDate := c.Query("end_date")

	actorID, _ := uuid.Parse(strings.TrimSpace(c.GetString("user_id")))
	fileBytes, filename, err := h.reportService.ExportReport(format, sensorFilter, startDate, endDate, actorID)
	if err != nil {
		if errors.Is(err, service.ErrUnsupportedExportFormat) {
			response.Error(c, http.StatusBadRequest, err.Error(), "ERR_UNSUPPORTED_EXPORT_FORMAT", "")
			return
		}
		response.Error(c, http.StatusInternalServerError, "Gagal menghasilkan berkas ekspor grafik laporan", "ERR_EXPORT_FAILED", err.Error())
		return
	}

	contentType := "image/png"
	if strings.HasSuffix(strings.ToLower(filename), ".xlsx") {
		contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.Header("Content-Type", contentType)
	c.Data(http.StatusOK, contentType, fileBytes)
}
