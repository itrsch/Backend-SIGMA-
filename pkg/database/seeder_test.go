package database

import (
	"strings"
	"testing"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
)

func buildTestMasterEntities() ([]model.Sensor, []model.User) {
	sensors := []model.Sensor{
		{ID: uuid.New(), SensorName: "Suhu Ruang Server", SensorType: "Suhu", Unit: "°C"},
		{ID: uuid.New(), SensorName: "Suhu Rak Server", SensorType: "Suhu", Unit: "°C"},
		{ID: uuid.New(), SensorName: "Kelembapan Ruang Server", SensorType: "Kelembapan", Unit: "%"},
		{ID: uuid.New(), SensorName: "Kelembapan Rak Server", SensorType: "Kelembapan", Unit: "%"},
		{ID: uuid.New(), SensorName: "Pintu Ruang Server", SensorType: "Pintu", Unit: "Boolean"},
		{ID: uuid.New(), SensorName: "Deteksi Gerakan", SensorType: "Gerakan", Unit: "Boolean"},
		{ID: uuid.New(), SensorName: "Deteksi Getaran", SensorType: "Getaran", Unit: "Boolean"},
		{ID: uuid.New(), SensorName: "Deteksi Asap", SensorType: "Asap", Unit: "Boolean"},
		{ID: uuid.New(), SensorName: "Deteksi Kebocoran Air", SensorType: "Kebocoran Air", Unit: "Boolean"},
	}

	users := []model.User{
		{ID: uuid.New(), NIK: "0432.00000", Nama: "Nabil", Role: model.RoleSuperAdmin, IsActive: true},
		{ID: uuid.New(), NIK: "0715.02124", Nama: "Agung Sunaryo, S.Kom", Role: model.RoleSuperAdmin, IsActive: true},
		{ID: uuid.New(), NIK: "0518.02163", Nama: "Rani Ekasari Pratiwi, Amd.", Role: model.RoleITSupport, IsActive: true},
		{ID: uuid.New(), NIK: "0416.02134", Nama: "Ali Ridho Arifi", Role: model.RoleEngineering, IsActive: true},
		{ID: uuid.New(), NIK: "0220.02199", Nama: "M. Imron", Role: model.RoleEngineering, IsActive: true},
		{ID: uuid.New(), NIK: "0220.02202", Nama: "Suhartono", Role: model.RoleSecurity, IsActive: true},
	}

	return sensors, users
}

func TestCohesiveDemoSeeder_InvariantsAcrossClockTimes(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	// Uji di 3 jam berbeda (dini hari, siang, mendekati tengah malam) agar bebas bentrok waktu
	testClocks := []time.Time{
		time.Date(2026, 11, 28, 0, 30, 0, 0, loc),
		time.Date(2026, 11, 28, 12, 40, 0, 0, loc),
		time.Date(2026, 11, 28, 23, 55, 0, 0, loc),
	}

	for _, now := range testClocks {
		sensors, users := buildTestMasterEntities()
		ds, err := buildCohesiveDemoDataset(now, sensors, users)
		if err != nil {
			t.Fatalf("buildCohesiveDemoDataset(%v) gagal: %v", now, err)
		}

		sensorByID := make(map[uuid.UUID]model.Sensor, len(sensors))
		for _, s := range sensors {
			sensorByID[s.ID] = s
		}
		userByID := make(map[uuid.UUID]model.User, len(users))
		for _, u := range users {
			userByID[u.ID] = u
		}
		telByID := make(map[uuid.UUID]model.SensorTelemetry, len(ds.Telemetries))
		telBySensor := make(map[uuid.UUID][]model.SensorTelemetry)
		for _, tel := range ds.Telemetries {
			if tel.RecordedAt.After(now) {
				t.Errorf("[%v] telemetri berada di masa depan: %v", now, tel.RecordedAt)
			}
			telByID[tel.ID] = tel
			telBySensor[tel.SensorID] = append(telBySensor[tel.SensorID], tel)
		}

		// 1. Verifikasi Alarm merujuk ke Telemetri valid
		alarmByID := make(map[uuid.UUID]model.Alarm, len(ds.Alarms))
		alarmByTelID := make(map[uuid.UUID]model.Alarm, len(ds.Alarms))
		for _, a := range ds.Alarms {
			if a.TriggeredAt.After(now) {
				t.Errorf("[%v] alarm berada di masa depan: %v", now, a.TriggeredAt)
			}
			tel, ok := telByID[a.SensorTelemetryID]
			if !ok {
				t.Errorf("[%v] alarm %s merujuk ke telemetri tidak dikenal", now, a.ID)
			} else if tel.SensorID != a.SensorID {
				t.Errorf("[%v] sensor_id alarm tidak cocok dengan sensor_id telemetri", now)
			}
			alarmByID[a.ID] = a
			alarmByTelID[a.SensorTelemetryID] = a
		}

		// 2. Verifikasi 4 Aturan Emas Telemetri (interval 4 jam rutin Normal & 15 menit anomali berlanjut)
		for sID, list := range telBySensor {
			sName := sensorByID[sID].SensorName
			curStatus := model.SeverityNormal
			for i, tel := range list {
				a, hasAlarm := alarmByTelID[tel.ID]
				if i > 0 {
					gap := tel.RecordedAt.Sub(list[i-1].RecordedAt)
					if !hasAlarm && curStatus == model.SeverityNormal {
						// Snapshot rutin Normal wajib >= 4 jam dari pencatatan sebelumnya
						if gap < 4*time.Hour {
							t.Errorf("[%v] sensor %s melanggar interval normal 4 jam: gap=%v (%v -> %v)",
								now, sName, gap, list[i-1].RecordedAt, tel.RecordedAt)
						}
					} else if !hasAlarm && curStatus != model.SeverityNormal {
						// Anomali berlanjut wajib >= 15 menit dari pencatatan sebelumnya
						if gap < 15*time.Minute {
							t.Errorf("[%v] sensor %s melanggar interval anomali 15 menit: gap=%v", now, sName, gap)
						}
					}
				}
				if hasAlarm {
					curStatus = a.AlarmLevel
				}
			}
		}

		// 3. Verifikasi Integritas Tiket Helpdesk, Linimasa, & Aktor
		if len(ds.Tickets) != 5 {
			t.Fatalf("[%v] diharapkan 5 tiket (TKT-01..TKT-05), didapat %d", now, len(ds.Tickets))
		}
		ticketByID := make(map[uuid.UUID]model.HelpdeskTicket, len(ds.Tickets))
		historiesByTicket := make(map[uuid.UUID][]model.HelpdeskTicketHistory)
		for _, h := range ds.TicketHistories {
			historiesByTicket[h.TicketID] = append(historiesByTicket[h.TicketID], h)
		}

		var cntAktif, cntProses, cntSelesai int
		for _, tk := range ds.Tickets {
			ticketByID[tk.ID] = tk
			al, ok := alarmByID[tk.AlarmID]
			if !ok {
				t.Errorf("[%v] tiket %s merujuk ke alarm tidak dikenal", now, tk.TicketNumber)
			} else if al.AlarmLevel != model.SeverityKritis {
				t.Errorf("[%v] tiket %s hanya boleh berasal dari alarm Kritis, didapat %s", now, tk.TicketNumber, al.AlarmLevel)
			}
			if tk.AssignedTo != nil {
				pic := userByID[*tk.AssignedTo]
				if pic.Role != model.RoleSecurity && pic.Role != model.RoleEngineering {
					t.Errorf("[%v] PIC tiket %s wajib Security/Engineering, didapat %s", now, tk.TicketNumber, pic.Role)
				}
			}
			switch tk.Status {
			case model.TicketStatusAktif:
				cntAktif++
			case model.TicketStatusProses:
				cntProses++
			case model.TicketStatusSelesai:
				cntSelesai++
				if tk.AssignedBy == nil || tk.ClosedBy == nil || *tk.AssignedBy != *tk.ClosedBy {
					t.Errorf("[%v] tiket selesai %s wajib memiliki ClosedBy == AssignedBy", now, tk.TicketNumber)
				}
				if al.Status != model.AlarmStatusSelesai || al.ResolvedAt == nil {
					t.Errorf("[%v] alarm tiket selesai %s wajib berstatus Selesai", now, tk.TicketNumber)
				}
				hasFeedback := false
				for _, h := range historiesByTicket[tk.ID] {
					if h.Action == "Umpan balik" {
						hasFeedback = true
					}
				}
				if !hasFeedback {
					t.Errorf("[%v] tiket selesai %s wajib memiliki riwayat Umpan balik", now, tk.TicketNumber)
				}
			}
		}
		if cntAktif != 1 || cntProses != 1 || cntSelesai != 3 {
			t.Errorf("[%v] distribusi status tiket tidak sesuai (Aktif=%d, Proses=%d, Selesai=%d)", now, cntAktif, cntProses, cntSelesai)
		}

		// 4. Verifikasi Integritas Notifikasi Web & Retensi 28 Hari (nol orphan reference_id, event_type valid, & deskripsi bersih)
		cutoff28d := now.AddDate(0, 0, -model.NotificationRetentionDays)
		var notifTicketCount, notifGeneralCount, notifActivityCount int
		for _, n := range ds.Notifications {
			if n.CreatedAt.After(now) {
				t.Errorf("[%v] notifikasi %q berada di masa depan: %v", now, n.Title, n.CreatedAt)
			}
			if n.CreatedAt.Before(cutoff28d) {
				t.Errorf("[%v] notifikasi %q melampaui retensi 28 hari", now, n.Title)
			}
			if strings.TrimSpace(n.EventType) == "" {
				t.Errorf("[%v] notifikasi %q wajib memiliki event_type", now, n.Title)
			}
			if strings.Contains(n.Description, "Harap segera ditindaklanjuti") {
				t.Errorf("[%v] notifikasi %q memiliki deskripsi tidak bersih: %q", now, n.Title, n.Description)
			}
			switch n.Category {
			case model.NotificationCategoryTicket:
				notifTicketCount++
				if n.ReferenceID == nil {
					t.Errorf("[%v] notifikasi tiket %q tidak boleh memiliki reference_id nil", now, n.Title)
					continue
				}
				if n.TargetScope != model.NotificationScopeAdmin && n.TargetScope != model.NotificationScopeUser {
					t.Errorf("[%v] notifikasi tiket %q wajib target_scope=admin atau user", now, n.Title)
				}
				if n.TargetScope == model.NotificationScopeUser {
					if n.TargetUserID == nil || *n.TargetUserID == uuid.Nil {
						t.Errorf("[%v] notifikasi tiket PIC %q wajib memiliki target_user_id valid", now, n.Title)
					}
					if n.Status != model.TicketStatusAktif {
						t.Errorf("[%v] notifikasi tiket PIC %q wajib berstatus Aktif, didapat %s", now, n.Title, n.Status)
					}
				}
				tk, ok := ticketByID[*n.ReferenceID]
				if !ok {
					t.Errorf("[%v] reference_id notifikasi tiket %q tidak ditemukan di helpdesk_tickets", now, n.Title)
				} else if n.TicketNumber == nil || *n.TicketNumber != tk.TicketNumber {
					t.Errorf("[%v] ticket_number notifikasi %q tidak cocok dengan tiket %s", now, n.Title, tk.TicketNumber)
				}
			case model.NotificationCategoryGeneral:
				notifGeneralCount++
				if n.EventType == model.NotificationEventSensorStatus {
					if n.TargetScope != model.NotificationScopeAll {
						t.Errorf("[%v] notifikasi sensor %q wajib target_scope=all", now, n.Title)
					}
					if n.ReferenceID == nil {
						t.Errorf("[%v] notifikasi sensor %q wajib memiliki reference_id", now, n.Title)
						continue
					}
					if _, ok := sensorByID[*n.ReferenceID]; !ok {
						t.Errorf("[%v] reference_id notifikasi sensor %q tidak ditemukan di sensors", now, n.Title)
					}
					if n.SensorCode == nil || *n.SensorCode == "" {
						t.Errorf("[%v] notifikasi sensor %q wajib memiliki sensor_code", now, n.Title)
					}
				} else {
					// Notifikasi aktivitas sistem personal (User CRUD, Threshold, Export/Import)
					notifActivityCount++
					if n.TargetScope != model.NotificationScopeUser {
						t.Errorf("[%v] notifikasi aktivitas %q wajib target_scope=user, didapat %q", now, n.Title, n.TargetScope)
					}
					if n.TargetUserID == nil {
						t.Errorf("[%v] notifikasi aktivitas %q wajib memiliki target_user_id", now, n.Title)
					} else if _, ok := userByID[*n.TargetUserID]; !ok {
						t.Errorf("[%v] target_user_id notifikasi aktivitas %q tidak ditemukan di users", now, n.Title)
					}
					if n.Status != "" {
						t.Errorf("[%v] notifikasi aktivitas %q wajib tanpa status (kosong), didapat %q", now, n.Title, n.Status)
					}
					if n.EventType == model.NotificationEventThresholdUpdated {
						if n.ReferenceID == nil {
							t.Errorf("[%v] notifikasi threshold wajib memiliki reference_id sensor", now)
						} else if _, ok := sensorByID[*n.ReferenceID]; !ok {
							t.Errorf("[%v] reference_id notifikasi threshold tidak ditemukan di sensors", now)
						}
					}
					if n.EventType == model.NotificationEventUserUpdated || n.EventType == model.NotificationEventUserCreated {
						if n.ReferenceID == nil {
							t.Errorf("[%v] notifikasi pengguna wajib memiliki reference_id user", now)
						} else if _, ok := userByID[*n.ReferenceID]; !ok {
							t.Errorf("[%v] reference_id notifikasi pengguna tidak ditemukan di users", now)
						}
					}
				}
			default:
				t.Errorf("[%v] kategori notifikasi tidak dikenal: %q", now, n.Category)
			}
		}
		if notifTicketCount == 0 || notifGeneralCount == 0 || notifActivityCount == 0 {
			t.Errorf("[%v] notifikasi harus mencakup ticket (%d), general (%d), dan aktivitas personal (%d)", now, notifTicketCount, notifGeneralCount, notifActivityCount)
		}

		// 5. Verifikasi ServerAccess & Aturan Mode Maintenance (tidak ada anomali MOV-01/VBR-01 saat ruangan berisi petugas)
		if len(ds.ServerAccesses) != 4 {
			t.Errorf("[%v] diharapkan 4 sesi ServerAccess PIC, didapat %d", now, len(ds.ServerAccesses))
		}
		for _, sa := range ds.ServerAccesses {
			if _, ok := userByID[sa.UserID]; !ok {
				t.Errorf("[%v] server_access merujuk ke user tidak dikenal", now)
			}
			if sa.Purpose == nil {
				t.Errorf("[%v] server_access wajib memiliki purpose resmi", now)
			}
			if sa.ExitTime == nil || !sa.ExitTime.After(sa.EntryTime) {
				t.Errorf("[%v] server_access wajib selesai dengan exit_time > entry_time", now)
			}
			for _, a := range ds.Alarms {
				sName := sensorByID[a.SensorID].SensorName
				if (sName == "Deteksi Gerakan" || sName == "Deteksi Getaran") &&
					a.AlarmLevel != model.SeverityNormal &&
					!a.TriggeredAt.Before(sa.EntryTime) && !a.TriggeredAt.After(*sa.ExitTime) {
					t.Errorf("[%v] pelanggaran mode Maintenance: alarm %s (%s) muncul saat PIC berada di ruang server", now, sName, a.AlarmLevel)
				}
			}
		}
	}
}
