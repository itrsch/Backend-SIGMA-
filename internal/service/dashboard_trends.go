package service

import (
	"errors"
	"math"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"

	"github.com/google/uuid"
)

var ErrInvalidTrendRange = errors.New("parameter range tidak valid (gunakan: 1d, 1w, 1m, 3m)")

var canonicalEnvironmentSensorNames = []string{
	"Suhu Ruang Server",
	"Suhu Rak Server",
	"Kelembapan Ruang Server",
	"Kelembapan Rak Server",
}

type TrendPointDTO struct {
	Timestamp time.Time `json:"timestamp"`
	Avg       *float64  `json:"avg"`
}

type TrendSeriesItemDTO struct {
	ID         uuid.UUID       `json:"id"`
	SensorCode string          `json:"sensor_code"`
	SensorName string          `json:"sensor_name"`
	SensorType string          `json:"sensor_type"`
	Unit       string          `json:"unit"`
	Points     []TrendPointDTO `json:"points"`
}

type DashboardTrendsResponse struct {
	Range      string               `json:"range"`
	BucketUnit string               `json:"bucket_unit"`
	StartAt    time.Time            `json:"start_at"`
	EndAt      time.Time            `json:"end_at"`
	Series     []TrendSeriesItemDTO `json:"series"`
}

// Validasi dan normalisasi parameter range grafik tren
func NormalizeTrendRange(raw string) (string, error) {
	clean := strings.ToLower(strings.TrimSpace(raw))
	if clean == "" {
		return model.TrendRange1Day, nil
	}
	switch clean {
	case model.TrendRange1Day,
		model.TrendRange1Week,
		model.TrendRange1Month,
		model.TrendRange3Months:
		return clean, nil
	default:
		return "", ErrInvalidTrendRange
	}
}

type trendWindowSpec struct {
	startWIB   time.Time
	endWIB     time.Time
	bucketUnit string
	buckets    []time.Time
}

// Susun rentang waktu dan kerangka bucket kalender WIB sesuai range
func computeTrendWindowWIB(rangeKey string, now time.Time) trendWindowSpec {
	wib := time.FixedZone("WIB", 7*3600)
	nowWIB := now.In(wib)
	todayStart := time.Date(nowWIB.Year(), nowWIB.Month(), nowWIB.Day(), 0, 0, 0, 0, wib)

	switch rangeKey {
	case model.TrendRange1Week:
		start := todayStart.AddDate(0, 0, -6)
		end := todayStart.AddDate(0, 0, 1)
		buckets := make([]time.Time, 0, 42)
		for i := 0; i < 42; i++ {
			buckets = append(buckets, start.Add(time.Duration(i*4)*time.Hour))
		}
		return trendWindowSpec{startWIB: start, endWIB: end, bucketUnit: model.TrendBucketUnit4Hours, buckets: buckets}

	case model.TrendRange1Month:
		start := todayStart.AddDate(0, 0, -29)
		end := todayStart.AddDate(0, 0, 1)
		buckets := make([]time.Time, 0, 30)
		for i := 0; i < 30; i++ {
			buckets = append(buckets, start.AddDate(0, 0, i))
		}
		return trendWindowSpec{startWIB: start, endWIB: end, bucketUnit: model.TrendBucketUnitDay, buckets: buckets}

	case model.TrendRange3Months:
		start := todayStart.AddDate(0, 0, -89)
		end := todayStart.AddDate(0, 0, 1)
		buckets := make([]time.Time, 0, 90)
		for i := 0; i < 90; i++ {
			buckets = append(buckets, start.AddDate(0, 0, i))
		}
		return trendWindowSpec{startWIB: start, endWIB: end, bucketUnit: model.TrendBucketUnitDay, buckets: buckets}

	default: // 1d (Hari ini mulai 00:00 WIB, interval 10 menit)
		start := todayStart
		end := todayStart.AddDate(0, 0, 1)
		buckets := make([]time.Time, 0, 144)
		for i := 0; i < 144; i++ {
			buckets = append(buckets, start.Add(time.Duration(i*10)*time.Minute))
		}
		return trendWindowSpec{startWIB: start, endWIB: end, bucketUnit: model.TrendBucketUnit10Minutes, buckets: buckets}
	}
}

func round2Decimals(v float64) float64 {
	return math.Round(v*100) / 100
}

// Ambil data grafik tren lingkungan multi-periode untuk 4 sensor suhu & kelembapan
func (s *SensorService) GetDashboardTrends(rawRange string) (*DashboardTrendsResponse, error) {
	return s.getDashboardTrendsAt(rawRange, time.Now())
}

// Hitung batas waktu retensi ringkasan tren (today 00:00 WIB - 90 hari dalam UTC)
func GetTrendSummaryRetentionCutoff(now time.Time) time.Time {
	wib := time.FixedZone("WIB", 7*3600)
	nowWIB := now.In(wib)
	todayStart := time.Date(nowWIB.Year(), nowWIB.Month(), nowWIB.Day(), 0, 0, 0, 0, wib)
	return todayStart.AddDate(0, 0, -model.TrendSummaryRetentionDays).UTC()
}

// Bersihkan baris ringkasan tren grafik yang melampaui masa retensi 90 hari
func (s *SensorService) PurgeExpiredTrendSummaries() (int64, error) {
	if s == nil || s.sensorRepo == nil {
		return 0, nil
	}
	cutoff := GetTrendSummaryRetentionCutoff(time.Now())
	return s.sensorRepo.PurgeTrendSummariesOlderThan(cutoff)
}

func (s *SensorService) getDashboardTrendsAt(rawRange string, now time.Time) (*DashboardTrendsResponse, error) {
	rangeKey, err := NormalizeTrendRange(rawRange)
	if err != nil {
		return nil, err
	}

	spec := computeTrendWindowWIB(rangeKey, now)

	if s == nil || s.sensorRepo == nil {
		return &DashboardTrendsResponse{
			Range:      rangeKey,
			BucketUnit: spec.bucketUnit,
			StartAt:    spec.startWIB.UTC(),
			EndAt:      spec.endWIB.Add(-time.Second).UTC(),
			Series:     []TrendSeriesItemDTO{},
		}, nil
	}

	allSensors, err := s.sensorRepo.GetAllSensorsWithConfig()
	if err != nil {
		return nil, err
	}

	sensorByName := make(map[string]model.Sensor, len(allSensors))
	for _, sensor := range allSensors {
		sensorByName[sensor.SensorName] = sensor
	}

	orderedSensors := make([]model.Sensor, 0, len(canonicalEnvironmentSensorNames))
	sensorIDs := make([]uuid.UUID, 0, len(canonicalEnvironmentSensorNames))
	for _, name := range canonicalEnvironmentSensorNames {
		if sensor, ok := sensorByName[name]; ok {
			orderedSensors = append(orderedSensors, sensor)
			sensorIDs = append(sensorIDs, sensor.ID)
		}
	}

	rows, err := s.sensorRepo.GetAggregatedTrendSummaries(sensorIDs, spec.startWIB.UTC(), spec.endWIB.UTC(), spec.bucketUnit)
	if err != nil {
		return nil, err
	}

	return buildDashboardTrendsResponse(rangeKey, now, orderedSensors, rows), nil
}

// Susun respons grafik tren dari baris ringkasan dengan weighted average dan O(1) lookup
func buildDashboardTrendsResponse(
	rangeKey string,
	now time.Time,
	orderedSensors []model.Sensor,
	rows []model.SensorTrendSummary,
) *DashboardTrendsResponse {
	spec := computeTrendWindowWIB(rangeKey, now)

	bucketIdxByStart := make(map[int64]int, len(spec.buckets))
	for idx, bStart := range spec.buckets {
		bucketIdxByStart[bStart.UTC().Unix()] = idx
	}

	rowsBySensor := make(map[uuid.UUID][]model.SensorTrendSummary, len(orderedSensors))
	for _, r := range rows {
		rowsBySensor[r.SensorID] = append(rowsBySensor[r.SensorID], r)
	}

	type bucketAcc struct {
		sum   float64
		count int64
	}

	resolveBucketStart := func(at time.Time) time.Time {
		switch spec.bucketUnit {
		case model.TrendBucketUnit4Hours:
			return repository.ComputeTrendBucket4HWIB(at)
		case model.TrendBucketUnitDay:
			return repository.ComputeTrendBucketDayWIB(at)
		default:
			return repository.ComputeTrendBucket10MWIB(at)
		}
	}

	series := make([]TrendSeriesItemDTO, 0, len(orderedSensors))
	for _, sensor := range orderedSensors {
		accs := make([]bucketAcc, len(spec.buckets))
		for _, r := range rowsBySensor[sensor.ID] {
			if r.SampleCount <= 0 {
				continue
			}
			targetStart := resolveBucketStart(r.BucketStart)
			idx, ok := bucketIdxByStart[targetStart.UTC().Unix()]
			if !ok {
				continue
			}
			accs[idx].sum += r.SumValue
			accs[idx].count += r.SampleCount
		}

		points := make([]TrendPointDTO, 0, len(spec.buckets))
		for idx, bStart := range spec.buckets {
			pt := TrendPointDTO{
				Timestamp: bStart.UTC(),
			}
			if accs[idx].count > 0 {
				avgVal := round2Decimals(accs[idx].sum / float64(accs[idx].count))
				pt.Avg = &avgVal
			}
			points = append(points, pt)
		}

		unit := sensor.Unit
		if strings.EqualFold(unit, "Celcius") || strings.EqualFold(unit, "Celsius") {
			unit = "°C"
		}

		series = append(series, TrendSeriesItemDTO{
			ID:         sensor.ID,
			SensorCode: ResolveSensorCode(sensor.SensorName),
			SensorName: sensor.SensorName,
			SensorType: sensor.SensorType,
			Unit:       unit,
			Points:     points,
		})
	}

	return &DashboardTrendsResponse{
		Range:      rangeKey,
		BucketUnit: spec.bucketUnit,
		StartAt:    spec.startWIB.UTC(),
		EndAt:      spec.endWIB.Add(-time.Second).UTC(),
		Series:     series,
	}
}
