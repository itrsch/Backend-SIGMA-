package model

// Parameter anti-flapping sensor analog (hysteresis deadband & durasi konfirmasi pemulihan)
const (
	SensorHysteresisTemp       = 0.5 // °C
	SensorHysteresisHumidity   = 2.0 // %
	SensorRecoveryDwellSeconds = 120 // 2 menit stabil di zona aman sebelum pulih Normal
)

// Level keparahan dan status kondisi operasional sensor
const (
	SeverityNormal      = "Normal"
	SeverityPeringatan  = "Peringatan"
	SeverityKritis      = "Kritis"
	SeverityMaintenance = "Maintenance"
)

// Status koneksi perangkat IoT
const (
	DeviceStatusOnline  = "Online"
	DeviceStatusOffline = "Offline"
)

// Status penanganan alarm
const (
	AlarmStatusAktif   = "Aktif"
	AlarmStatusDiakui  = "Diakui"
	AlarmStatusSelesai = "Selesai"
)

// Status tiket helpdesk resmi
const (
	TicketStatusAktif   = "Aktif"
	TicketStatusProses  = "Proses"
	TicketStatusSelesai = "Selesai"

	// Alias kompatibilitas sistem
	TicketStatusTerbuka  = TicketStatusAktif
	TicketStatusDiproses = TicketStatusProses
	TicketStatusDitutup  = TicketStatusSelesai
)

// Daftar status tiket resmi
var ValidTicketStatuses = map[string]bool{
	TicketStatusAktif:   true,
	TicketStatusProses:  true,
	TicketStatusSelesai: true,
}

var TicketStatusesList = []string{
	TicketStatusAktif,
	TicketStatusProses,
	TicketStatusSelesai,
}

// Role pengguna sistem
const (
	RoleSuperAdmin  = "Super Admin"
	RoleITSupport   = "IT Support"
	RoleEngineering = "Engineering"
	RoleSecurity    = "Security"
	RoleManajemen   = "Manajemen"
	RoleGuest       = "Guest"
)

// Tipe pegawai pengguna sistem
const (
	EmployeeTypeInternal  = "Internal"
	EmployeeTypeEksternal = "Eksternal"
)

// Daftar seluruh tipe pegawai resmi
var ValidEmployeeTypes = map[string]bool{
	EmployeeTypeInternal:  true,
	EmployeeTypeEksternal: true,
}

// Cek apakah tipe pegawai valid
func IsValidEmployeeType(empType string) bool {
	return ValidEmployeeTypes[empType]
}

// Daftar role resmi yang dapat diberikan pada manajemen pengguna
var ValidUserRoles = map[string]bool{
	RoleSuperAdmin:  true,
	RoleITSupport:   true,
	RoleEngineering: true,
	RoleSecurity:    true,
	RoleManajemen:   true,
}

// Cek apakah role pengguna valid
func IsValidRole(role string) bool {
	return ValidUserRoles[role]
}

// Daftar unit kerja resmi RS Citra Husada
var ValidUserUnits = map[string]bool{
	"IT":              true,
	"Security":        true,
	"IPSRS":           true,
	"Umum RT":         true,
	"Direksi":         true,
	"Pelayanan Medik": true,
	"Penunjang Medik": true,
}

// Cek apakah unit kerja valid
func IsValidUnit(unit string) bool {
	return ValidUserUnits[unit]
}

// Daftar jabatan resmi RS Citra Husada
var ValidUserPositions = map[string]bool{
	"Penanggung Jawab Informasi dan Teknologi": true,
	"IT Support":            true,
	"Koordinator-Security":  true,
	"Security":              true,
	"Ka. Unit-Umum RT":      true,
	"Umum RT":               true,
	"Umum RT-IPSRS":         true,
	"Direktur":              true,
	"Ka. Umum dan Keuangan": true,
	"Ka. Bidang Yanmed":     true,
	"Ka. Bidang Jangmed":    true,
}

// Cek apakah jabatan valid
func IsValidPosition(pos string) bool {
	return ValidUserPositions[pos]
}


// Daftar opsi resmi terurut untuk response API Dropdown UI
var UserRolesList = []string{
	RoleSuperAdmin,
	RoleITSupport,
	RoleEngineering,
	RoleSecurity,
	RoleManajemen,
	RoleGuest,
}

var UserUnitsList = []string{
	"IT",
	"Security",
	"IPSRS",
	"Umum RT",
	"Direksi",
	"Pelayanan Medik",
	"Penunjang Medik",
}

var UserPositionsList = []string{
	"Penanggung Jawab Informasi dan Teknologi",
	"IT Support",
	"Koordinator-Security",
	"Security",
	"Ka. Unit-Umum RT",
	"Umum RT",
	"Umum RT-IPSRS",
	"Direktur",
	"Ka. Umum dan Keuangan",
	"Ka. Bidang Yanmed",
	"Ka. Bidang Jangmed",
}

var UserEmployeeTypesList = []string{
	EmployeeTypeInternal,
	EmployeeTypeEksternal,
}

// Status kunjungan akses ruang server, batas tunggu pra-registrasi (30 menit), dan batas auto-timeout sesi (4 jam)
const (
	ServerAccessStatusPendingEntry     = "Menunggu Masuk"
	ServerAccessStatusInProgress       = "Sedang Berlangsung"
	ServerAccessStatusCompleted        = "Selesai"
	ServerAccessStatusExpired          = "Kedaluwarsa"
	ServerAccessPendingEntryTTLMinutes = 30
	ServerAccessAutoTimeoutHours       = 4
)

// Pilihan tujuan kunjungan resmi ruang server
const (
	PurposeMonitoringServer    = "Monitoring Server"
	PurposeMaintenanceServer   = "Maintenance Server"
	PurposeTroubleshooting     = "Troubleshooting"
	PurposePengelolaanAplikasi = "Pengelolaan Aplikasi"
	PurposePengelolaanDatabase = "Pengelolaan Database"
	PurposePengelolaanKeamanan = "Pengelolaan Keamanan"
	PurposeBackupDanRecovery   = "Backup dan Recovery"
	PurposeMonitoringIntegrasi = "Monitoring Integrasi"
	PurposeAuditSistem         = "Audit Sistem"
	PurposePengembanganSistem  = "Pengembangan Sistem"
)

// Daftar 10 tujuan kunjungan resmi ruang server
var ServerAccessPurposesList = []string{
	PurposeMonitoringServer,
	PurposeMaintenanceServer,
	PurposeTroubleshooting,
	PurposePengelolaanAplikasi,
	PurposePengelolaanDatabase,
	PurposePengelolaanKeamanan,
	PurposeBackupDanRecovery,
	PurposeMonitoringIntegrasi,
	PurposeAuditSistem,
	PurposePengembanganSistem,
}

// Map validasi tujuan kunjungan ruang server
var ValidServerAccessPurposes = map[string]string{
	"monitoring server":      PurposeMonitoringServer,
	"maintenance server":     PurposeMaintenanceServer,
	"troubleshooting":        PurposeTroubleshooting,
	"pengelolaan aplikasi":   PurposePengelolaanAplikasi,
	"pengelolaan database":   PurposePengelolaanDatabase,
	"pengelolaan keamanan":   PurposePengelolaanKeamanan,
	"backup dan recovery":    PurposeBackupDanRecovery,
	"monitoring integrasi":   PurposeMonitoringIntegrasi,
	"audit sistem":           PurposeAuditSistem,
	"audit sistem (guest,kunjungan kemenkes,bpjs,akreditasi rs)":     PurposeAuditSistem,
	"audit sistem (guest, kunjungan kemenkes, bpjs, akreditasi rs)":  PurposeAuditSistem,
	"pengembangan sistem":    PurposePengembanganSistem,
}

// Tipe aksi riwayat backup dan restore database
const (
	RestoreActionExport = "Export"
	RestoreActionImport = "Import"
)

// Kategori, cakupan penerima, jenis event, dan retensi notifikasi web
const (
	NotificationCategoryAll     = "all"
	NotificationCategoryTicket  = "ticket"
	NotificationCategoryGeneral = "general"

	NotificationScopeAll        = "all"
	NotificationScopeAdmin      = "admin"
	NotificationScopeSuperAdmin = "super_admin"
	NotificationScopeUser       = "user"

	NotificationEventSensorStatus       = "sensor_status"
	NotificationEventTicketCreated      = "ticket_created"
	NotificationEventTicketAssigned     = "ticket_assigned"
	NotificationEventTicketInProgress   = "ticket_in_progress"
	NotificationEventTicketResolved     = "ticket_resolved"
	NotificationEventTicketFeedback     = "ticket_feedback_submitted"
	NotificationEventUserCreated        = "user_created"
	NotificationEventUserUpdated        = "user_updated"
	NotificationEventUserDeleted        = "user_deleted"
	NotificationEventThresholdUpdated   = "threshold_updated"
	NotificationEventSensorExported     = "sensor_exported"
	NotificationEventReportExported     = "report_exported"
	NotificationEventHelpdeskExported   = "helpdesk_exported"
	NotificationEventServerAccessExport = "server_access_exported"
	NotificationEventRestoreExported    = "restore_exported"
	NotificationEventRestoreImported    = "restore_imported"

	NotificationRetentionDays = 1
)

// Rentang waktu, resolusi bucket, dan retensi grafik tren lingkungan dashboard
const (
	TrendRange1Day    = "1d"
	TrendRange1Week   = "1w"
	TrendRange1Month  = "1m"
	TrendRange3Months = "3m"

	TrendBucketUnit10Minutes = "10m"
	TrendBucketUnit4Hours    = "4h"
	TrendBucketUnitDay       = "day"

	TrendSummaryRetentionDays = 90
)


