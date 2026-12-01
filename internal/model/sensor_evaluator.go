package model

import "sort"

// Evaluasi status kondisi sensor berdasarkan konfigurasi database atau aturan standar
func EvaluateSensorCondition(sensorType string, val float64, durSec float64, configs []SensorConfiguration) (string, float64, float64) {
	if len(configs) > 0 {
		checkVal := val
		switch sensorType {
		case "Pintu":
			if val <= 0 {
				return SeverityNormal, 0.0, 4.0
			}
			if durSec > 0 {
				checkVal = durSec / 60.0
			}
		case "Getaran":
			if val <= 0 {
				return SeverityNormal, 0.0, 4.0
			}
			if durSec > 0 {
				checkVal = durSec
			}
		}

		// Evaluasi presisi untuk Sensor Suhu (batas satu sisi: Normal -> Peringatan -> Kritis)
		if sensorType == "Suhu" {
			var normCfg, warnCfg, critCfg SensorConfiguration
			var hasNorm, hasWarn, hasCrit bool
			for _, c := range configs {
				switch c.SeverityLevel {
				case SeverityNormal:
					normCfg = c
					hasNorm = true
				case SeverityPeringatan:
					warnCfg = c
					hasWarn = true
				case SeverityKritis:
					critCfg = c
					hasCrit = true
				}
			}
			if hasCrit && checkVal >= critCfg.MinThreshold {
				return SeverityKritis, critCfg.MinThreshold, critCfg.MaxThreshold
			}
			if hasWarn && checkVal >= warnCfg.MinThreshold {
				return SeverityPeringatan, warnCfg.MinThreshold, warnCfg.MaxThreshold
			}
			if hasNorm {
				return SeverityNormal, normCfg.MinThreshold, normCfg.MaxThreshold
			}
		}

		// Evaluasi presisi untuk Sensor Kelembapan (batas dua sisi: bawah & atas)
		if sensorType == "Kelembapan" {
			sorted := make([]SensorConfiguration, len(configs))
			copy(sorted, configs)
			sort.Slice(sorted, func(i, j int) bool {
				return sorted[i].MinThreshold < sorted[j].MinThreshold
			})

			var kritisList, warnList []SensorConfiguration
			var normCfg SensorConfiguration
			hasNorm := false
			for _, c := range sorted {
				switch c.SeverityLevel {
				case SeverityKritis:
					kritisList = append(kritisList, c)
				case SeverityPeringatan:
					warnList = append(warnList, c)
				case SeverityNormal:
					normCfg = c
					hasNorm = true
				}
			}

			if len(kritisList) >= 2 && len(warnList) >= 2 && hasNorm {
				critLow := kritisList[0]
				critHigh := kritisList[len(kritisList)-1]
				warnLow := warnList[0]
				warnHigh := warnList[len(warnList)-1]

				if checkVal < warnLow.MinThreshold {
					return SeverityKritis, critLow.MinThreshold, critLow.MaxThreshold
				}
				if checkVal >= critHigh.MinThreshold {
					return SeverityKritis, critHigh.MinThreshold, critHigh.MaxThreshold
				}
				if checkVal >= warnLow.MinThreshold && checkVal < normCfg.MinThreshold {
					return SeverityPeringatan, warnLow.MinThreshold, warnLow.MaxThreshold
				}
				if checkVal >= warnHigh.MinThreshold && checkVal < critHigh.MinThreshold {
					return SeverityPeringatan, warnHigh.MinThreshold, warnHigh.MaxThreshold
				}
				return SeverityNormal, normCfg.MinThreshold, normCfg.MaxThreshold
			}
		}

		// Evaluasi umum untuk sensor lainnya
		for _, c := range configs {
			if c.SeverityLevel == SeverityKritis {
				if (checkVal >= c.MinThreshold && checkVal <= c.MaxThreshold) || (c.MaxThreshold >= 100.0 && checkVal >= c.MinThreshold) {
					return SeverityKritis, c.MinThreshold, c.MaxThreshold
				}
			}
		}
		for _, c := range configs {
			if c.SeverityLevel == SeverityPeringatan {
				if (checkVal >= c.MinThreshold && checkVal <= c.MaxThreshold) || (c.MaxThreshold >= 100.0 && checkVal >= c.MinThreshold) {
					return SeverityPeringatan, c.MinThreshold, c.MaxThreshold
				}
			}
		}
		for _, c := range configs {
			if c.SeverityLevel == SeverityNormal {
				if checkVal >= c.MinThreshold && checkVal <= c.MaxThreshold {
					return SeverityNormal, c.MinThreshold, c.MaxThreshold
				}
			}
		}
	}

	// Fallback ke aturan standar
	switch sensorType {
	case "Suhu":
		if val >= 30.0 {
			return SeverityKritis, 30.0, 100.0
		} else if val > 26.0 {
			return SeverityPeringatan, 27.0, 29.0
		}
		return SeverityNormal, 0.0, 26.0

	case "Kelembapan":
		if val <= 29.0 {
			return SeverityKritis, 0.0, 29.0
		} else if val >= 71.0 {
			return SeverityKritis, 71.0, 100.0
		} else if val >= 30.0 && val < 40.0 {
			return SeverityPeringatan, 30.0, 39.0
		} else if val > 60.0 && val <= 70.0 {
			return SeverityPeringatan, 61.0, 70.0
		}
		return SeverityNormal, 40.0, 60.0

	case "Asap", "Kebocoran Air", "Gerakan":
		if val >= 1.0 {
			return SeverityKritis, 1.0, 1.0
		}
		return SeverityNormal, 0.0, 0.0

	case "Pintu":
		if val >= 1.0 {
			if durSec >= 300.0 || (durSec == 0 && val >= 5.0) {
				return SeverityPeringatan, 5.0, 100.0
			}
		}
		return SeverityNormal, 0.0, 4.0

	case "Getaran":
		if val >= 1.0 {
			if durSec >= 5.0 || (durSec == 0 && val >= 5.0) {
				return SeverityKritis, 5.0, 100.0
			}
		}
		return SeverityNormal, 0.0, 4.0

	default:
		if val > 0 {
			return SeverityPeringatan, 1.0, 100.0
		}
		return SeverityNormal, 0.0, 100.0
	}
}
