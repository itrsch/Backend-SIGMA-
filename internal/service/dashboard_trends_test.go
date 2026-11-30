package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"

	"github.com/google/uuid"
)

func TestDashboardTrends_NormalizeRange(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"", model.TrendRange1Day},
		{"1d", model.TrendRange1Day},
		{"  1W ", model.TrendRange1Week},
		{"1m", model.TrendRange1Month},
		{"3m", model.TrendRange3Months},
		{"1y", model.TrendRange1Year},
	}

	for _, tc := range valid {
		got, err := NormalizeTrendRange(tc.in)
		if err != nil {
			t.Fatalf("NormalizeTrendRange(%q) error tak terduga: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("NormalizeTrendRange(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	for _, bad := range []string{"today", "yesterday", "7d", "30d", "24h", "week", "month", "year", "all"} {
		if _, err := NormalizeTrendRange(bad); !errors.Is(err, ErrInvalidTrendRange) {
			t.Errorf("NormalizeTrendRange(%q) diharapkan ErrInvalidTrendRange, didapat %v", bad, err)
		}
	}
}

func TestDashboardTrends_ComputeBucket4HWIB(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)

	cases := []struct {
		at        time.Time
		wantStart time.Time
		wantEnd   time.Time
	}{
		{
			at:        time.Date(2026, 11, 30, 0, 1, 0, 0, wib),
			wantStart: time.Date(2026, 11, 30, 0, 0, 0, 0, wib).UTC(),
			wantEnd:   time.Date(2026, 11, 30, 4, 0, 0, 0, wib).UTC(),
		},
		{
			at:        time.Date(2026, 11, 30, 11, 59, 59, 0, wib),
			wantStart: time.Date(2026, 11, 30, 8, 0, 0, 0, wib).UTC(),
			wantEnd:   time.Date(2026, 11, 30, 12, 0, 0, 0, wib).UTC(),
		},
		{
			at:        time.Date(2026, 11, 30, 23, 59, 0, 0, wib),
			wantStart: time.Date(2026, 11, 30, 20, 0, 0, 0, wib).UTC(),
			wantEnd:   time.Date(2026, 12, 1, 0, 0, 0, 0, wib).UTC(),
		},
	}

	for _, tc := range cases {
		gotS, gotE := repository.ComputeTrendBucket4HWIB(tc.at)
		if !gotS.Equal(tc.wantStart) || !gotE.Equal(tc.wantEnd) {
			t.Errorf("ComputeTrendBucket4HWIB(%v) = (%v, %v), want (%v, %v)", tc.at, gotS, gotE, tc.wantStart, tc.wantEnd)
		}
	}
}

func TestDashboardTrends_1DayStartsAtMidnightWIBAndNullFutureSlots(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)
	now := time.Date(2026, 11, 30, 10, 30, 0, 0, wib)

	shuID := uuid.New()
	sensors := []model.Sensor{
		{ID: shuID, SensorName: "Suhu Ruang Server", SensorType: "Suhu", Unit: "Celcius"},
	}

	b0Start, b0End := repository.ComputeTrendBucket4HWIB(time.Date(2026, 11, 30, 1, 0, 0, 0, wib))
	b2Start, b2End := repository.ComputeTrendBucket4HWIB(time.Date(2026, 11, 30, 9, 15, 0, 0, wib))

	rows := []model.SensorTrendSummary{
		{
			ID: uuid.New(), SensorID: shuID, BucketStart: b0Start, BucketEnd: b0End,
			AvgValue: 22.0, MinValue: 21.5, MaxValue: 22.5, SumValue: 2200.0, SampleCount: 100,
		},
		{
			ID: uuid.New(), SensorID: shuID, BucketStart: b2Start, BucketEnd: b2End,
			AvgValue: 23.0, MinValue: 17.0, MaxValue: 35.0, SumValue: 69.0, SampleCount: 3,
		},
	}

	res := buildDashboardTrendsResponse(model.TrendRange1Day, now, sensors, rows)

	wantStartUTC := time.Date(2026, 11, 30, 0, 0, 0, 0, wib).UTC()
	if !res.StartAt.Equal(wantStartUTC) {
		t.Fatalf("1d StartAt = %v, want %v (00:00 WIB)", res.StartAt, wantStartUTC)
	}
	if res.BucketUnit != model.TrendBucketUnit4Hours {
		t.Fatalf("1d BucketUnit = %q, want %q", res.BucketUnit, model.TrendBucketUnit4Hours)
	}
	if len(res.Series) != 1 || len(res.Series[0].Points) != 6 {
		t.Fatalf("expected 1 series with 6 4-hour points, got %+v", res.Series)
	}

	pts := res.Series[0].Points
	// Slot 08:00-12:00 (idx 2): harus mempertahankan min 17.0 dan max 35.0
	if pts[2].Avg == nil || *pts[2].Avg != 23.0 || *pts[2].Min != 17.0 || *pts[2].Max != 35.0 || pts[2].SampleCount != 3 {
		t.Errorf("slot 08:00 tidak akurat: %+v", pts[2])
	}
	// Slot masa depan 12:00, 16:00, 20:00 wajib nil dan sample_count=0
	for _, idx := range []int{3, 4, 5} {
		if pts[idx].Avg != nil || pts[idx].Min != nil || pts[idx].Max != nil || pts[idx].SampleCount != 0 {
			t.Errorf("slot masa depan idx=%d wajib nil, didapat %+v", idx, pts[idx])
		}
	}

	// Pastikan JSON memakai primary key "id" dan null eksplisit (bukan omitempty)
	rawJSON, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("gagal marshal JSON: %v", err)
	}
	jsonStr := string(rawJSON)
	if !strings.Contains(jsonStr, `"avg":null`) {
		t.Errorf("field avg kosong wajib tampil sebagai null di JSON: %s", jsonStr)
	}
	if !strings.Contains(jsonStr, `"sensor_code":"SHU-01"`) || !strings.Contains(jsonStr, `"unit":"°C"`) {
		t.Errorf("metadata sensor tidak sesuai standar: %s", jsonStr)
	}
}

func TestDashboardTrends_WeightedAverageAndAllRanges(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)
	now := time.Date(2026, 11, 30, 14, 0, 0, 0, wib)

	shuID := uuid.New()
	sensors := []model.Sensor{
		{ID: shuID, SensorName: "Suhu Ruang Server", SensorType: "Suhu", Unit: "°C"},
	}

	// Dua slot 4-jam pada hari yang sama dengan jumlah sampel berbeda (100 vs 300)
	// Weighted avg = (2000 + 7200) / 400 = 23.0 (bukan naive (20+24)/2 = 22.0)
	s1, e1 := repository.ComputeTrendBucket4HWIB(time.Date(2026, 11, 29, 0, 30, 0, 0, wib))
	s2, e2 := repository.ComputeTrendBucket4HWIB(time.Date(2026, 11, 29, 8, 30, 0, 0, wib))
	rows := []model.SensorTrendSummary{
		{ID: uuid.New(), SensorID: shuID, BucketStart: s1, BucketEnd: e1, AvgValue: 20.0, MinValue: 18.5, MaxValue: 21.0, SumValue: 2000.0, SampleCount: 100},
		{ID: uuid.New(), SensorID: shuID, BucketStart: s2, BucketEnd: e2, AvgValue: 24.0, MinValue: 22.0, MaxValue: 31.2, SumValue: 7200.0, SampleCount: 300},
	}

	res1w := buildDashboardTrendsResponse(model.TrendRange1Week, now, sensors, rows)
	if len(res1w.Series[0].Points) != 7 || res1w.BucketUnit != model.TrendBucketUnitDay {
		t.Fatalf("1w harus punya 7 titik harian, didapat %d (%s)", len(res1w.Series[0].Points), res1w.BucketUnit)
	}
	ptYesterday := res1w.Series[0].Points[5]
	if ptYesterday.Avg == nil || *ptYesterday.Avg != 23.0 {
		t.Errorf("weighted average harian diharapkan 23.0, didapat %v", ptYesterday.Avg)
	}
	if ptYesterday.Min == nil || *ptYesterday.Min != 18.5 || ptYesterday.Max == nil || *ptYesterday.Max != 31.2 || ptYesterday.SampleCount != 400 {
		t.Errorf("min/max/count harian tidak sesuai: %+v", ptYesterday)
	}

	res1m := buildDashboardTrendsResponse(model.TrendRange1Month, now, sensors, rows)
	if len(res1m.Series[0].Points) != 30 || res1m.BucketUnit != model.TrendBucketUnitDay {
		t.Errorf("1m harus punya 30 titik harian, didapat %d (%s)", len(res1m.Series[0].Points), res1m.BucketUnit)
	}

	res3m := buildDashboardTrendsResponse(model.TrendRange3Months, now, sensors, rows)
	if len(res3m.Series[0].Points) != 13 || res3m.BucketUnit != model.TrendBucketUnitWeek {
		t.Errorf("3m harus punya 13 titik mingguan, didapat %d (%s)", len(res3m.Series[0].Points), res3m.BucketUnit)
	}
	// Minggu terakhir (index 12) harus mencakup 29 Nov dengan weighted avg 23.0
	ptLastWeek := res3m.Series[0].Points[12]
	if ptLastWeek.Avg == nil || *ptLastWeek.Avg != 23.0 || ptLastWeek.SampleCount != 400 {
		t.Errorf("bucket minggu terakhir pada 3m tidak akurat: %+v", ptLastWeek)
	}

	res1y := buildDashboardTrendsResponse(model.TrendRange1Year, now, sensors, rows)
	if len(res1y.Series[0].Points) != 12 || res1y.BucketUnit != model.TrendBucketUnitMonth {
		t.Errorf("1y harus punya 12 titik bulanan, didapat %d (%s)", len(res1y.Series[0].Points), res1y.BucketUnit)
	}
}
