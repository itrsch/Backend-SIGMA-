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

	for _, bad := range []string{"1y", "1Y", "today", "yesterday", "7d", "30d", "24h", "week", "month", "year", "all"} {
		if _, err := NormalizeTrendRange(bad); !errors.Is(err, ErrInvalidTrendRange) {
			t.Errorf("NormalizeTrendRange(%q) diharapkan ErrInvalidTrendRange, didapat %v", bad, err)
		}
	}
}

func TestDashboardTrends_ComputeBucket10MWIB(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)

	cases := []struct {
		at        time.Time
		wantStart time.Time
	}{
		{
			at:        time.Date(2026, 11, 30, 0, 1, 0, 0, wib),
			wantStart: time.Date(2026, 11, 30, 0, 0, 0, 0, wib).UTC(),
		},
		{
			at:        time.Date(2026, 11, 30, 10, 47, 59, 0, wib),
			wantStart: time.Date(2026, 11, 30, 10, 40, 0, 0, wib).UTC(),
		},
		{
			at:        time.Date(2026, 11, 30, 23, 59, 0, 0, wib),
			wantStart: time.Date(2026, 11, 30, 23, 50, 0, 0, wib).UTC(),
		},
	}

	for _, tc := range cases {
		gotS := repository.ComputeTrendBucket10MWIB(tc.at)
		if !gotS.Equal(tc.wantStart) {
			t.Errorf("ComputeTrendBucket10MWIB(%v) = %v, want %v", tc.at, gotS, tc.wantStart)
		}
	}
}

func TestDashboardTrends_1DayStartsAtMidnightWIBAndNullFutureSlots(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)
	now := time.Date(2026, 11, 30, 10, 55, 0, 0, wib)

	shuID := uuid.New()
	sensors := []model.Sensor{
		{ID: shuID, SensorName: "Suhu Ruang Server", SensorType: "Suhu", Unit: "Celcius"},
	}

	b0Start := repository.ComputeTrendBucket10MWIB(time.Date(2026, 11, 30, 0, 5, 0, 0, wib))
	bSpikeStart := repository.ComputeTrendBucket10MWIB(time.Date(2026, 11, 30, 10, 42, 0, 0, wib))

	rows := []model.SensorTrendSummary{
		{
			ID: uuid.New(), SensorID: shuID, BucketStart: b0Start,
			AvgValue: 22.0, SumValue: 2200.0, SampleCount: 100,
		},
		{
			ID: uuid.New(), SensorID: shuID, BucketStart: bSpikeStart,
			AvgValue: 23.0, SumValue: 69.0, SampleCount: 3,
		},
	}

	res := buildDashboardTrendsResponse(model.TrendRange1Day, now, sensors, rows)

	wantStartUTC := time.Date(2026, 11, 30, 0, 0, 0, 0, wib).UTC()
	if !res.StartAt.Equal(wantStartUTC) {
		t.Fatalf("1d StartAt = %v, want %v (00:00 WIB)", res.StartAt, wantStartUTC)
	}
	if res.BucketUnit != model.TrendBucketUnit10Minutes {
		t.Fatalf("1d BucketUnit = %q, want %q", res.BucketUnit, model.TrendBucketUnit10Minutes)
	}
	if len(res.Series) != 1 || len(res.Series[0].Points) != 144 {
		t.Fatalf("expected 1 series with 144 10-minute points, got %d points", len(res.Series[0].Points))
	}

	pts := res.Series[0].Points
	// Slot 10:40 WIB adalah index 10*6 + 4 = 64
	if !pts[64].Timestamp.Equal(bSpikeStart) || pts[64].Avg == nil || *pts[64].Avg != 23.0 {
		t.Errorf("slot 10:40 tidak akurat: %+v", pts[64])
	}
	// Slot masa depan (11:00 s/d 23:50 -> index 66..143) wajib avg nil
	for idx := 66; idx < 144; idx++ {
		if pts[idx].Avg != nil {
			t.Errorf("slot masa depan idx=%d wajib nil, didapat %+v", idx, pts[idx])
		}
	}

	// Pastikan JSON ramping: hanya timestamp & avg, tanpa min/max/bucket_start/bucket_end/sample_count
	rawJSON, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("gagal marshal JSON: %v", err)
	}
	jsonStr := string(rawJSON)
	if !strings.Contains(jsonStr, `"timestamp":`) || !strings.Contains(jsonStr, `"avg":null`) {
		t.Errorf("field timestamp/avg tidak sesuai standar: %s", jsonStr)
	}
	for _, forbidden := range []string{`"min":`, `"max":`, `"bucket_start":`, `"bucket_end":`, `"sample_count":`} {
		if strings.Contains(jsonStr, forbidden) {
			t.Errorf("field terlarang %s masih muncul di JSON: %s", forbidden, jsonStr)
		}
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

	// Dua slot 10-menit pada blok 4-jam yang sama (29 Nov 08:00-12:00 WIB) dengan sampel berbeda (100 vs 300)
	// Weighted avg = (2000 + 7200) / 400 = 23.0 (bukan naive (20+24)/2 = 22.0)
	s1 := repository.ComputeTrendBucket10MWIB(time.Date(2026, 11, 29, 8, 12, 0, 0, wib))
	s2 := repository.ComputeTrendBucket10MWIB(time.Date(2026, 11, 29, 10, 45, 0, 0, wib))
	rows := []model.SensorTrendSummary{
		{ID: uuid.New(), SensorID: shuID, BucketStart: s1, AvgValue: 20.0, SumValue: 2000.0, SampleCount: 100},
		{ID: uuid.New(), SensorID: shuID, BucketStart: s2, AvgValue: 24.0, SumValue: 7200.0, SampleCount: 300},
	}

	// 1w: 7 hari x 6 slot 4-jam = 42 titik
	res1w := buildDashboardTrendsResponse(model.TrendRange1Week, now, sensors, rows)
	if len(res1w.Series[0].Points) != 42 || res1w.BucketUnit != model.TrendBucketUnit4Hours {
		t.Fatalf("1w harus punya 42 titik 4-jam, didapat %d (%s)", len(res1w.Series[0].Points), res1w.BucketUnit)
	}
	// 29 Nov adalah hari index 5 (H-1), slot 08:00-12:00 adalah slot 2 -> index 5*6 + 2 = 32
	pt1w := res1w.Series[0].Points[32]
	if pt1w.Avg == nil || *pt1w.Avg != 23.0 {
		t.Errorf("weighted average 4-jam pada 1w tidak sesuai: %+v", pt1w)
	}

	// 1m: 30 titik harian (H-29 s/d H-0)
	res1m := buildDashboardTrendsResponse(model.TrendRange1Month, now, sensors, rows)
	if len(res1m.Series[0].Points) != 30 || res1m.BucketUnit != model.TrendBucketUnitDay {
		t.Fatalf("1m harus punya 30 titik harian, didapat %d (%s)", len(res1m.Series[0].Points), res1m.BucketUnit)
	}
	// 29 Nov adalah index 28 (H-1)
	pt1m := res1m.Series[0].Points[28]
	if pt1m.Avg == nil || *pt1m.Avg != 23.0 {
		t.Errorf("weighted average harian pada 1m tidak sesuai: %+v", pt1m)
	}

	// 3m: 90 titik harian (H-89 s/d H-0)
	res3m := buildDashboardTrendsResponse(model.TrendRange3Months, now, sensors, rows)
	if len(res3m.Series[0].Points) != 90 || res3m.BucketUnit != model.TrendBucketUnitDay {
		t.Fatalf("3m harus punya 90 titik harian, didapat %d (%s)", len(res3m.Series[0].Points), res3m.BucketUnit)
	}
	// 29 Nov adalah index 88 (H-1)
	pt3m := res3m.Series[0].Points[88]
	if pt3m.Avg == nil || *pt3m.Avg != 23.0 {
		t.Errorf("weighted average harian pada 3m tidak sesuai: %+v", pt3m)
	}
}

func TestDashboardTrends_RetentionCutoff90Days(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)
	now := time.Date(2026, 11, 30, 19, 45, 0, 0, wib)

	if model.TrendSummaryRetentionDays != 90 {
		t.Fatalf("TrendSummaryRetentionDays diharapkan 90, didapat %d", model.TrendSummaryRetentionDays)
	}

	cutoff := GetTrendSummaryRetentionCutoff(now)
	// Cutoff harus di 1 Sep 2026 00:00 WIB (H-90), sehingga seluruh jendela 3m (mulai 2 Sep / H-89) 100% aman
	wantCutoff := time.Date(2026, 9, 1, 0, 0, 0, 0, wib).UTC()
	if !cutoff.Equal(wantCutoff) {
		t.Fatalf("GetTrendSummaryRetentionCutoff = %v, want %v", cutoff, wantCutoff)
	}

	spec3m := computeTrendWindowWIB(model.TrendRange3Months, now)
	if !cutoff.Before(spec3m.startWIB.UTC()) {
		t.Errorf("cutoff retensi (%v) wajib lebih awal dari start jendela 3m (%v) sebagai grace buffer", cutoff, spec3m.startWIB.UTC())
	}
}

func TestDashboardTrends_RoundsAverageToTwoDecimals(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)
	now := time.Date(2026, 12, 8, 10, 55, 0, 0, wib)

	shuID := uuid.New()
	humID := uuid.New()
	sensors := []model.Sensor{
		{ID: shuID, SensorName: "Suhu Ruang Server", SensorType: "Suhu", Unit: "°C"},
		{ID: humID, SensorName: "Kelembapan Ruang Server", SensorType: "Kelembapan", Unit: "%"},
	}

	bStart := repository.ComputeTrendBucket10MWIB(time.Date(2026, 12, 8, 10, 42, 0, 0, wib))
	rows := []model.SensorTrendSummary{
		// 74.022 / 3 = 24.674 -> dibulatkan 2 desimal menjadi 24.67 (bukan 24.7)
		{ID: uuid.New(), SensorID: shuID, BucketStart: bStart, AvgValue: 24.674, SumValue: 74.022, SampleCount: 3},
		// 164.358 / 3 = 54.786 -> dibulatkan 2 desimal menjadi 54.79
		{ID: uuid.New(), SensorID: humID, BucketStart: bStart, AvgValue: 54.786, SumValue: 164.358, SampleCount: 3},
	}

	res := buildDashboardTrendsResponse(model.TrendRange1Day, now, sensors, rows)
	if len(res.Series) != 2 {
		t.Fatalf("diharapkan 2 series, didapat %d", len(res.Series))
	}

	// Slot 10:40 WIB adalah index 10*6 + 4 = 64
	tempPt := res.Series[0].Points[64]
	if tempPt.Avg == nil || *tempPt.Avg != 24.67 {
		t.Errorf("avg suhu diharapkan 24.67, didapat %+v", tempPt)
	}

	humPt := res.Series[1].Points[64]
	if humPt.Avg == nil || *humPt.Avg != 54.79 {
		t.Errorf("avg kelembapan diharapkan 54.79, didapat %+v", humPt)
	}
}
