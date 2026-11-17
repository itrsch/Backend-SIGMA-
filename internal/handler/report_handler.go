package handler

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"server-room-auth/internal/service"
	"server-room-auth/pkg/response"

	"github.com/gin-gonic/gin"
)

type ReportHandler struct {
	reportService *service.ReportService
}

func NewReportHandler(reportService *service.ReportService) *ReportHandler {
	return &ReportHandler{reportService: reportService}
}

// GetReportStatistics menangani permintaan data statistik diagram donat laporan eksekutif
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

// ExportReport menangani unduhan berkas laporan eksekutif resmi (.xlsx atau .pdf)
func (h *ReportHandler) ExportReport(c *gin.Context) {
	if h.reportService == nil {
		response.Error(c, http.StatusInternalServerError, "Layanan ekspor laporan belum diinisialisasi", "ERR_SERVICE_UNAVAILABLE", "")
		return
	}

	format := c.Query("format")
	sensorFilter := c.Query("sensor")
	startDate := c.Query("start_date")
	endDate := c.Query("end_date")

	fileBytes, filename, err := h.reportService.ExportReport(format, sensorFilter, startDate, endDate)
	if err != nil {
		if errors.Is(err, service.ErrUnsupportedExportFormat) {
			response.Error(c, http.StatusBadRequest, err.Error(), "ERR_UNSUPPORTED_EXPORT_FORMAT", "")
			return
		}
		response.Error(c, http.StatusInternalServerError, "Gagal menghasilkan berkas ekspor laporan", "ERR_EXPORT_FAILED", err.Error())
		return
	}

	contentType := "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	if strings.HasSuffix(strings.ToLower(filename), ".pdf") {
		contentType = "application/pdf"
	}

	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.Header("Content-Type", contentType)
	c.Data(http.StatusOK, contentType, fileBytes)
}

// ImportReport menangani unggahan berkas laporan tiket insiden (.xlsx atau .pdf)
func (h *ReportHandler) ImportReport(c *gin.Context) {
	if h.reportService == nil {
		response.Error(c, http.StatusInternalServerError, "Layanan impor laporan belum diinisialisasi", "ERR_SERVICE_UNAVAILABLE", "")
		return
	}

	file, err := c.FormFile("file")
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Berkas laporan wajib diunggah (form field: 'file')", "ERR_INVALID_PAYLOAD", err.Error())
		return
	}

	openedFile, err := file.Open()
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Gagal membuka berkas yang diunggah", "ERR_READ_FILE_FAILED", err.Error())
		return
	}
	defer openedFile.Close()

	fileBytes, err := io.ReadAll(openedFile)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal membaca isi berkas", "ERR_READ_FILE_FAILED", err.Error())
		return
	}

	res, err := h.reportService.ImportReport(fileBytes, file.Filename)
	if err != nil {
		if errors.Is(err, service.ErrUnsupportedImportFormat) {
			response.Error(c, http.StatusBadRequest, err.Error(), "ERR_UNSUPPORTED_IMPORT_FORMAT", "")
			return
		}
		response.Error(c, http.StatusInternalServerError, "Gagal memproses impor berkas laporan", "ERR_IMPORT_FAILED", err.Error())
		return
	}

	response.Success(c, http.StatusOK, "Impor laporan tiket insiden selesai diproses", res)
}

