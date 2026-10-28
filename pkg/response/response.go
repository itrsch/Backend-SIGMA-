package response

import "github.com/gin-gonic/gin"

// Metadata paginasi seragam
type PaginationMeta struct {
	CurrentPage  int   `json:"current_page"`
	PerPage      int   `json:"per_page"`
	TotalRecords int64 `json:"total_records"`
	TotalPages   int   `json:"total_pages"`
}

// Kirim response sukses standar
func Success(c *gin.Context, statusCode int, message string, data any) {
	res := gin.H{
		"success": true,
		"message": message,
	}
	if data != nil {
		res["data"] = data
	}
	c.JSON(statusCode, res)
}

// Kirim response sukses dengan paginasi
func SuccessWithPagination(c *gin.Context, statusCode int, message string, data any, pagination PaginationMeta) {
	c.JSON(statusCode, gin.H{
		"success":    true,
		"message":    message,
		"data":       data,
		"pagination": pagination,
	})
}

// Kirim response error standar
func Error(c *gin.Context, statusCode int, message string, errorCode string, details string) {
	res := gin.H{
		"success": false,
		"message": message,
	}
	if errorCode != "" {
		res["error_code"] = errorCode
	}
	if details != "" {
		res["details"] = details
	}
	c.JSON(statusCode, res)
}
