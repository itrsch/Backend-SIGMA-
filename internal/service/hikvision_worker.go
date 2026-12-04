package service

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"server-room-auth/internal/config"
)

// HikvisionWorker memantau event autentikasi mesin Hikvision DS-K1T804 secara real-time via ISAPI
type HikvisionWorker struct {
	serverAccessService *ServerAccessService
	host                string
	username            string
	password            string
	httpClient          *http.Client

	mu            sync.RWMutex
	empNameMap    map[string]string
	seenSerials   map[int]bool
	lastSerialNo  int
	isInitialized bool

	stopCh chan struct{}
}

type isapiEventItem struct {
	Major            int    `json:"major"`
	Minor            int    `json:"minor"`
	Time             string `json:"time"`
	CardNo           string `json:"cardNo"`
	DoorNo           int    `json:"doorNo"`
	EmployeeNoString string `json:"employeeNoString"`
	SerialNo         int    `json:"serialNo"`
	UserType         string `json:"userType"`
}

type isapiAcsEventResp struct {
	AcsEvent struct {
		SearchID           string           `json:"searchID"`
		ResponseStatusStrg string           `json:"responseStatusStrg"`
		NumOfMatches       int              `json:"numOfMatches"`
		TotalMatches       int              `json:"totalMatches"`
		InfoList           []isapiEventItem `json:"InfoList"`
	} `json:"AcsEvent"`
}

type isapiUserInfoResp struct {
	UserInfoSearch struct {
		TotalMatches int `json:"totalMatches"`
		UserInfo     []struct {
			EmployeeNo string `json:"employeeNo"`
			Name       string `json:"name"`
		} `json:"UserInfo"`
	} `json:"UserInfoSearch"`
}

func NewHikvisionWorker(serverAccessService *ServerAccessService) *HikvisionWorker {
	host := strings.TrimRight(strings.TrimSpace(config.AppConfig.HikvisionHost), "/")
	if host != "" && !strings.HasPrefix(host, "http://") && !strings.HasPrefix(host, "https://") {
		host = "http://" + host
	}

	user := strings.TrimSpace(config.AppConfig.HikvisionUser)
	pass := config.AppConfig.HikvisionPassword

	// Peta fallback awal sesuai daftar user yang terdaftar di mesin Hikvision DS-K1T804BEF
	defaultEmpMap := map[string]string{
		"1":        "Agung Sunaryo, S.Kom",
		"2":        "Mufid",
		"3":        "Haris Arifin, S.Kom",
		"4":        "Rani Ekasari Pratiwi, Amd.",
		"5":        "Dr. Fatkhur Ruli Malik Qilsi",
		"08":       "Ageng Supriadi",
		"8":        "Ageng Supriadi",
		"10":       "Dimas Adi Firmansyah",
		"11":       "Mochamad Roni",
		"12":       "Rahmat Riyanto",
		"13":       "Hadi Wijaya",
		"14":       "Gesti Holila",
		"15":       "Bella Kurnia Crista",
		"16":       "Abdul Wahab",
		"17":       "Angga Prahanian Syah",
		"18":       "Ali Ridho Arifi",
		"19":       "M. Imron",
		"20":       "Didit Purwanto",
		"22":       "Riski Adi Putra",
		"23":       "Nabil",
		"00000024": "Arifin Efendi",
		"24":       "Arifin Efendi",
	}

	return &HikvisionWorker{
		serverAccessService: serverAccessService,
		host:                host,
		username:            user,
		password:            pass,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
		empNameMap:  defaultEmpMap,
		seenSerials: make(map[int]bool),
		stopCh:      make(chan struct{}),
	}
}

// Start menjalankan goroutine pemantau mesin Hikvision di latar belakang
func (w *HikvisionWorker) Start() {
	if strings.TrimSpace(w.host) == "" {
		log.Println("[HIKVISION] Worker nonaktif (HIKVISION_HOST belum disetel)")
		return
	}

	go func() {
		w.tryInitBaseline()

		ticker := time.NewTicker(1500 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				if !w.isReady() {
					w.tryInitBaseline()
					continue
				}
				w.pollRecentWindowEvents()
			case <-w.stopCh:
				return
			}
		}
	}()
}

// Stop menghentikan goroutine worker secara aman
func (w *HikvisionWorker) Stop() {
	select {
	case <-w.stopCh:
	default:
		close(w.stopCh)
	}
}

func (w *HikvisionWorker) isReady() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.isInitialized
}

func (w *HikvisionWorker) tryInitBaseline() {
	// 1. Sinkronkan daftar pengguna dari mesin Hikvision
	userCount := w.syncDeviceUsers()

	// 2. Ambil event dalam 15 menit terakhir sebagai baseline
	loc := time.FixedZone("WIB", 7*3600)
	now := time.Now().In(loc)
	startTime := now.Add(-15 * time.Minute)
	endTime := now.Add(24 * time.Hour)

	events, err := w.fetchAuthEventsInWindow(startTime, endTime)
	if err != nil {
		log.Printf("[HIKVISION] Menunggu koneksi ke perangkat %s (%v)", w.host, err)
		return
	}

	w.mu.Lock()
	var latestAuthEvent *isapiEventItem
	for i := range events {
		ev := events[i]
		w.seenSerials[ev.SerialNo] = true
		if ev.SerialNo > w.lastSerialNo {
			w.lastSerialNo = ev.SerialNo
		}
		latestAuthEvent = &events[i]
	}
	w.isInitialized = true
	w.mu.Unlock()

	log.Printf("[HIKVISION] Terhubung ke %s (users=%d)", w.host, userCount)

	// Jika ada tap terbaru dalam 10 menit terakhir dan tabel server_accesses masih kosong, proses tap terakhir tersebut
	if latestAuthEvent != nil && w.serverAccessService != nil {
		items, _, errHist := w.serverAccessService.GetAccessHistory(1, 1, "", "", "")
		if errHist == nil && len(items) == 0 {
			w.dispatchAuthEvent(*latestAuthEvent)
		}
	}
}

func (w *HikvisionWorker) syncDeviceUsers() int {
	pos := 0
	batchSize := 20
	synced := 0

	for {
		reqBody := fmt.Sprintf(`{"UserInfoSearchCond":{"searchID":"1","searchResultPosition":%d,"maxResults":%d}}`, pos, batchSize)
		respBytes, status, err := w.doDigestPost("/ISAPI/AccessControl/UserInfo/Search?format=json", []byte(reqBody))
		if err != nil || status != http.StatusOK {
			break
		}

		var parsed isapiUserInfoResp
		if err := json.Unmarshal(respBytes, &parsed); err != nil {
			break
		}

		items := parsed.UserInfoSearch.UserInfo
		if len(items) == 0 {
			break
		}

		w.mu.Lock()
		for _, u := range items {
			empNo := strings.TrimSpace(u.EmployeeNo)
			name := strings.TrimSpace(u.Name)
			if empNo != "" && name != "" {
				w.empNameMap[empNo] = name
				trimmedZero := strings.TrimLeft(empNo, "0")
				if trimmedZero != "" {
					w.empNameMap[trimmedZero] = name
				}
				synced++
			}
		}
		w.mu.Unlock()

		pos += len(items)
		if pos >= parsed.UserInfoSearch.TotalMatches {
			break
		}
	}

	w.mu.RLock()
	totalKnown := len(w.empNameMap)
	w.mu.RUnlock()
	if synced > 0 {
		return synced
	}
	return totalKnown
}

// fetchAuthEventsInWindow mengambil seluruh event autentikasi user (major == 5) pada rentang waktu tertentu
func (w *HikvisionWorker) fetchAuthEventsInWindow(startWIB, endWIB time.Time) ([]isapiEventItem, error) {
	// Mesin Hikvision DS-K1T804 menggunakan label zona waktu +08:00 pada jam dinding lokal WIB
	startStr := startWIB.Format("2006-01-02T15:04:05") + "+08:00"
	endStr := endWIB.Format("2006-01-02T15:04:05") + "+08:00"

	pos := 0
	batchSize := 30
	var authEvents []isapiEventItem

	for {
		reqBody := fmt.Sprintf(
			`{"AcsEventCond":{"searchID":"1","searchResultPosition":%d,"maxResults":%d,"major":5,"minor":0,"startTime":"%s","endTime":"%s"}}`,
			pos, batchSize, startStr, endStr,
		)
		respBytes, status, err := w.doDigestPost("/ISAPI/AccessControl/AcsEvent?format=json", []byte(reqBody))
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("status http %d", status)
		}

		var parsed isapiAcsEventResp
		if err := json.Unmarshal(respBytes, &parsed); err != nil {
			return nil, err
		}

		list := parsed.AcsEvent.InfoList
		if len(list) == 0 {
			break
		}

		for _, ev := range list {
			empNo := strings.TrimSpace(ev.EmployeeNoString)
			if ev.Major == 5 && empNo != "" && !isFailedAuthMinor(ev.Minor) {
				authEvents = append(authEvents, ev)
			}
		}

		pos += len(list)
		if pos >= parsed.AcsEvent.TotalMatches || len(list) < 10 {
			// Pada firmware Hikvision DS-K1T804, seluruh event dengan employeeNoString berada di halaman-halaman awal sebelum door open/close
			if pos >= parsed.AcsEvent.TotalMatches {
				break
			}
		}
		if pos >= 90 {
			break
		}
	}

	// Urutkan berdasarkan SerialNo secara kronologis (ascending)
	sort.Slice(authEvents, func(i, j int) bool {
		return authEvents[i].SerialNo < authEvents[j].SerialNo
	})

	return authEvents, nil
}

func (w *HikvisionWorker) pollRecentWindowEvents() {
	loc := time.FixedZone("WIB", 7*3600)
	now := time.Now().In(loc)
	startTime := now.Add(-5 * time.Minute)
	endTime := now.Add(24 * time.Hour)

	events, err := w.fetchAuthEventsInWindow(startTime, endTime)
	if err != nil || len(events) == 0 {
		return
	}

	for _, ev := range events {
		w.mu.Lock()
		alreadySeen := w.seenSerials[ev.SerialNo]
		if !alreadySeen {
			w.seenSerials[ev.SerialNo] = true
			if ev.SerialNo > w.lastSerialNo {
				w.lastSerialNo = ev.SerialNo
			}
		}
		w.mu.Unlock()

		if !alreadySeen {
			w.dispatchAuthEvent(ev)
		}
	}
}

func (w *HikvisionWorker) dispatchAuthEvent(ev isapiEventItem) {
	empNo := strings.TrimSpace(ev.EmployeeNoString)
	if empNo == "" {
		return
	}

	userName := w.resolveEmployeeName(empNo)
	verifyMode := mapMinorToVerifyMode(ev.Minor)
	eventTime := parseHikvisionWallClockWIB(ev.Time)

	dto, actionType, err := w.serverAccessService.ProcessHikvisionDirectEvent(userName, empNo, verifyMode, eventTime)
	if err != nil {
		log.Printf("[HIKVISION] Gagal memproses tap (user=%q, emp_no=%s): %v", userName, empNo, err)
		return
	}

	if dto != nil && (actionType == "ENTRY" || actionType == "EXIT") {
		log.Printf("[HIKVISION] Akses tercatat: action=%s user=%q role=%q mode=%s time=%s",
			actionType, dto.Name, dto.Role, verifyMode, eventTime.Format("02-01-2006 15:04:05"))
	}
}

func (w *HikvisionWorker) resolveEmployeeName(empNo string) string {
	clean := strings.TrimSpace(empNo)
	w.mu.RLock()
	name, ok := w.empNameMap[clean]
	if !ok {
		name, ok = w.empNameMap[strings.TrimLeft(clean, "0")]
	}
	w.mu.RUnlock()

	if ok && name != "" {
		return name
	}

	// Jika belum ada di cache, sinkronkan ulang dari mesin Hikvision
	w.syncDeviceUsers()

	w.mu.RLock()
	name, ok = w.empNameMap[clean]
	if !ok {
		name = w.empNameMap[strings.TrimLeft(clean, "0")]
	}
	w.mu.RUnlock()

	if name != "" {
		return name
	}
	return clean
}

// isFailedAuthMinor mendeteksi kode minor kegagalan verifikasi pada standar ISAPI Hikvision
func isFailedAuthMinor(minor int) bool {
	switch minor {
	case 8, 9, 10, 39, 49, 76, 154:
		return true
	default:
		return false
	}
}

// mapMinorToVerifyMode menerjemahkan kode minor Hikvision menjadi mode autentikasi
func mapMinorToVerifyMode(minor int) string {
	switch minor {
	case 38, 40, 43, 45:
		return "Fingerprint"
	case 75:
		return "Face"
	case 1, 2:
		return "Card"
	default:
		return "HIKVision"
	}
}

// parseHikvisionWallClockWIB mengekstrak jam dinding dari mesin Hikvision langsung sebagai WIB (UTC+7)
func parseHikvisionWallClockWIB(raw string) time.Time {
	loc := time.FixedZone("WIB", 7*3600)
	clean := strings.TrimSpace(raw)
	if len(clean) >= 19 {
		wallClock := clean[:19]
		if t, err := time.ParseInLocation("2006-01-02T15:04:05", wallClock, loc); err == nil {
			return t
		}
	}
	return time.Now().In(loc)
}

// doDigestPost mengeksekusi HTTP POST dengan autentikasi RFC 2617 HTTP Digest ke perangkat Hikvision
func (w *HikvisionWorker) doDigestPost(uriPath string, body []byte) ([]byte, int, error) {
	fullURL := w.host + uriPath

	// Langkah 1: Kirim request awal untuk mendapatkan tantangan (challenge) Digest
	req1, err := http.NewRequest(http.MethodPost, fullURL, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req1.Header.Set("Content-Type", "application/json")

	resp1, err := w.httpClient.Do(req1)
	if err != nil {
		return nil, 0, err
	}
	defer resp1.Body.Close()

	if resp1.StatusCode != http.StatusUnauthorized {
		respBytes, _ := io.ReadAll(resp1.Body)
		return respBytes, resp1.StatusCode, nil
	}
	_, _ = io.Copy(io.Discard, resp1.Body)

	wwwAuth := resp1.Header.Get("WWW-Authenticate")
	if wwwAuth == "" {
		return nil, resp1.StatusCode, fmt.Errorf("header WWW-Authenticate kosong")
	}

	// Langkah 2: Hitung Authorization Digest header
	parsedURL, err := url.Parse(fullURL)
	reqURI := uriPath
	if err == nil && parsedURL.RequestURI() != "" {
		reqURI = parsedURL.RequestURI()
	}

	authHeader := buildDigestAuthHeader(http.MethodPost, reqURI, w.username, w.password, wwwAuth)

	req2, err := http.NewRequest(http.MethodPost, fullURL, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Authorization", authHeader)

	resp2, err := w.httpClient.Do(req2)
	if err != nil {
		return nil, 0, err
	}
	defer resp2.Body.Close()

	respBytes, err := io.ReadAll(resp2.Body)
	return respBytes, resp2.StatusCode, err
}

func buildDigestAuthHeader(method, uri, username, password, wwwAuth string) string {
	params := parseDigestParams(wwwAuth)
	realm := params["realm"]
	nonce := params["nonce"]
	qop := params["qop"]
	opaque := params["opaque"]

	if strings.Contains(qop, ",") {
		parts := strings.Split(qop, ",")
		qop = strings.TrimSpace(parts[0])
	}

	ha1 := md5Hex(fmt.Sprintf("%s:%s:%s", username, realm, password))
	ha2 := md5Hex(fmt.Sprintf("%s:%s", method, uri))

	nc := "00000001"
	cnonce := generateCnonce()

	var responseHash string
	if qop != "" {
		responseHash = md5Hex(fmt.Sprintf("%s:%s:%s:%s:%s:%s", ha1, nonce, nc, cnonce, qop, ha2))
	} else {
		responseHash = md5Hex(fmt.Sprintf("%s:%s:%s", ha1, nonce, ha2))
	}

	header := fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s"`,
		username, realm, nonce, uri, responseHash)
	if qop != "" {
		header += fmt.Sprintf(`, qop=%s, nc=%s, cnonce="%s"`, qop, nc, cnonce)
	}
	if opaque != "" {
		header += fmt.Sprintf(`, opaque="%s"`, opaque)
	}
	return header
}

func parseDigestParams(header string) map[string]string {
	result := make(map[string]string)
	trimmed := strings.TrimSpace(header)
	if strings.HasPrefix(strings.ToLower(trimmed), "digest ") {
		trimmed = strings.TrimSpace(trimmed[7:])
	}

	parts := strings.Split(trimmed, ",")
	for _, p := range parts {
		kv := strings.SplitN(strings.TrimSpace(p), "=", 2)
		if len(kv) == 2 {
			key := strings.ToLower(strings.TrimSpace(kv[0]))
			val := strings.Trim(strings.TrimSpace(kv[1]), `"`)
			result[key] = val
		}
	}
	return result
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func generateCnonce() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "0a4f113b"
	}
	return hex.EncodeToString(b)
}
