package service

import (
	"errors"
	"math"
	"strings"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
)

var ErrInvalidTrendRange = errors.New("parameter range tidak valid (gunakan: 1d, 1w, 1m, 3m, 1y)")

var canonicalEnvironmentSensorNames = []string{
	"Suhu Ruang Server",
	"Suhu Rak Server",
	"Kelembapan Ruang Server",
	"Kelembapan Rak Server",
}

type TrendPointDTO struct {
	BucketStart time.Time `json:"bucket_start"`
	BucketEnd   time.Time `json:"bucket_end"`
	Avg         *float64  `json:"avg"`
	Min         *float64  `json:"min"`
	Max         *float64  `json:"max"`
	SampleCount int64     `json:"sample_count"`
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
		model.TrendRange3Months,
		model.TrendRange1Year:
		return clean, nil
	default:
		return "", ErrInvalidTrendRange
	}
}

type trendWindowSpec struct {
	startWIB   time.Time
	endWIB     time.Time
	bucketUnit string
	buckets    [][2]time.Time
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
		buckets := make([][2]time.Time, 0, 7)
		for i := 0; i < 7; i++ {
			bs := start.AddDate(0, 0, i)
			buckets = append(buckets, [2]time.Time{bs, bs.AddDate(0, 0, 1)})
		}
		return trendWindowSpec{startWIB: start, endWIB: end, bucketUnit: model.TrendBucketUnitDay, buckets: buckets}

	case model.TrendRange1Month:
		start := todayStart.AddDate(0, 0, -29)
		end := todayStart.AddDate(0, 0, 1)
		buckets := make([][2]time.Time, 0, 30)
		for i := 0; i < 30; i++ {
			bs := start.AddDate(0, 0, i)
			buckets = append(buckets, [2]time.Time{bs, bs.AddDate(0, 0, 1)})
		}
		return trendWindowSpec{startWIB: start, endWIB: end, bucketUnit: model.TrendBucketUnitDay, buckets: buckets}

	case model.TrendRange3Months:
		start := todayStart.AddDate(0, 0, -90)
		end := todayStart.AddDate(0, 0, 1)
		buckets := make([][2]time.Time, 0, 13)
		for i := 0; i < 13; i++ {
			bs := start.AddDate(0, 0, i*7)
			buckets = append(buckets, [2]time.Time{bs, bs.AddDate(0, 0, 7)})
		}
		return trendWindowSpec{startWIB: start, endWIB: end, bucketUnit: model.TrendBucketUnitWeek, buckets: buckets}

	case model.TrendRange1Year:
		thisMonthStart := time.Date(nowWIB.Year(), nowWIB.Month(), 1, 0, 0, 0, 0, wib)
		start := thisMonthStart.AddDate(0, -11, 0)
		end := thisMonthStart.AddDate(0, 1, 0)
		buckets := make([][2]time.Time, 0, 12)
		for i := 0; i < 12; i++ {
			bs := start.AddDate(0, i, 0)
			buckets = append(buckets, [2]time.Time{bs, bs.AddDate(0, 1, 0)})
		}
		return trendWindowSpec{startWIB: start, endWIB: end, bucketUnit: model.TrendBucketUnitMonth, buckets: buckets}

	default: // 1d (Hari ini mulai 00:00 WIB)
		start := todayStart
		end := todayStart.AddDate(0, 0, 1)
		buckets := make([][2]time.Time, 0, 6)
		for i := 0; i < 6; i++ {
			bs := start.Add(time.Duration(i*4) * time.Hour)
			buckets = append(buckets, [2]time.Time{bs, bs.Add(4 * time.Hour)})
		}
		return trendWindowSpec{startWIB: start, endWIB: end, bucketUnit: model.TrendBucketUnit4Hours, buckets: buckets}
	}
}

func round1Decimal(v float64) float64 {
	return math.Round(v*10) / 10
}

// Ambil data grafik tren lingkungan multi-periode untuk 4 sensor suhu & kelembapan
func (s *SensorService) GetDashboardTrends(rawRange string) (*DashboardTrendsResponse, error) {
	return s.getDashboardTrendsAt(rawRange, time.Now())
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

	rows, err := s.sensorRepo.GetTrendSummaries(sensorIDs, spec.startWIB.UTC(), spec.endWIB.UTC())
	if err != nil {
		return nil, err
	}

	return buildDashboardTrendsResponse(rangeKey, now, orderedSensors, rows), nil
}

// Susun respons grafik tren dari baris ringkasan 4 jam dengan weighted average
func buildDashboardTrendsResponse(
	rangeKey string,
	now time.Time,
	orderedSensors []model.Sensor,
	rows []model.SensorTrendSummary,
) *DashboardTrendsResponse {
	spec := computeTrendWindowWIB(rangeKey, now)

	rowsBySensor := make(map[uuid.UUID][]model.SensorTrendSummary, len(orderedSensors))
	for _, r := range rows {
		rowsBySensor[r.SensorID] = append(rowsBySensor[r.SensorID], r)
	}

	type bucketAcc struct {
		sum   float64
		count int64
		min   float64
		max   float64
	}

	series := make([]TrendSeriesItemDTO, 0, len(orderedSensors))
	for _, sensor := range orderedSensors {
		accs := make([]bucketAcc, len(spec.buckets))
		for _, r := range rowsBySensor[sensor.ID] {
			rowUTC := r.BucketStart.UTC()
			for idx, b := range spec.buckets {
				bStartUTC := b[0].UTC()
				bEndUTC := b[1].UTC()
				if !rowUTC.Before(bStartUTC) && rowUTC.Before(bEndUTC) {
					if accs[idx].count == 0 {
						accs[idx].min = r.MinValue
						accs[idx].max = r.MaxValue
					} else {
						if r.MinValue < accs[idx].min {
							accs[idx].min = r.MinValue
						}
						if r.MaxValue > accs[idx].max {
							accs[idx].max = r.MaxValue
						}
					}
					accs[idx].sum += r.SumValue
					accs[idx].count += r.SampleCount
					break
				}
			}
		}

		points := make([]TrendPointDTO, 0, len(spec.buckets))
		for idx, b := range spec.buckets {
			pt := TrendPointDTO{
				BucketStart: b[0].UTC(),
				BucketEnd:   b[1].UTC(),
				SampleCount: accs[idx].count,
			}
			if accs[idx].count > 0 {
				avgVal := round1Decimal(accs[idx].sum / float64(accs[idx].count))
				minVal := round1Decimal(accs[idx].min)
				maxVal := round1Decimal(accs[idx].max)
				pt.Avg = &avgVal
				pt.Min = &minVal
				pt.Max = &maxVal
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
