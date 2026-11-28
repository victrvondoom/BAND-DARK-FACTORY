package engine

import (
	"math"
	"sort"
	"time"
)

// Shipment is one shipped order as metrics see it.
type Shipment struct {
	Order        int
	CreatedAt    time.Time
	ShippedAt    time.Time
	Darkness     int
	Submissions  int
	HumanChanges int
	Audited      bool
	Regressed    bool
}

// Bucket is one slice of the time series.
type Bucket struct {
	Bucket          time.Time `json:"bucket"`
	Shipped         int       `json:"shipped"`
	FirstPass       int       `json:"first_pass"`
	ByDarkness      [5]int    `json:"by_darkness"`
	HumanMinutes    float64   `json:"human_minutes"`
	BaselineMinutes float64   `json:"baseline_minutes"`
	CycleP50H       float64   `json:"cycle_p50_h"`
	cycles          []float64
}

// HistBin is one bar of the cycle-time histogram.
type HistBin struct {
	Lo float64 `json:"lo"`
	Hi float64 `json:"hi"`
	N  int     `json:"n"`
}

// Metrics are the factory's numbers over a window.
type Metrics struct {
	WindowHours     float64   `json:"window_hours"`
	GeneratedAt     time.Time `json:"generated_at"`
	Shipped         int       `json:"shipped"`
	FPY             float64   `json:"fpy"`
	ReworkRate      float64   `json:"rework_rate"`
	CycleP50H       float64   `json:"cycle_p50_h"`
	CycleP90H       float64   `json:"cycle_p90_h"`
	DarknessIndex   float64   `json:"darkness_index"`
	AvgDarkness     float64   `json:"avg_darkness"`
	HumanMinutes    float64   `json:"human_minutes"`
	BaselineMinutes float64   `json:"baseline_minutes"`
	SavedMinutes    float64   `json:"saved_minutes"`
	Escapes         int       `json:"escapes"`
	EscapeRate      float64   `json:"escape_rate"`
	Andons          int       `json:"andons"`
	Series          []Bucket  `json:"series"`
	CycleHistogram  []HistBin `json:"cycle_histogram"`
}

// HumanMinutes estimates the human time one shipment cost.
func HumanMinutes(s Shipment, p Policy) float64 {
	m := p.Cost.ByDarkness[clampLevel(s.Darkness)] + float64(s.HumanChanges)*p.Cost.Changes
	if s.Audited {
		m += p.Cost.Audit
	}
	return m
}

// Compute builds the window's metrics. Shipments outside [now-window, now]
// are ignored; andons counts stops in the window.
func Compute(ships []Shipment, andons int, window, bucket time.Duration, p Policy, now time.Time) Metrics {
	m := Metrics{WindowHours: window.Hours(), GeneratedAt: now, Andons: andons, Series: []Bucket{}, CycleHistogram: []HistBin{}}
	if bucket <= 0 {
		bucket = time.Hour
	}
	from := now.Add(-window)
	start := from.Truncate(bucket)
	n := int(now.Sub(start)/bucket) + 1
	if n > 2000 {
		n = 2000
	}
	buckets := make([]Bucket, n)
	for i := range buckets {
		buckets[i].Bucket = start.Add(time.Duration(i) * bucket)
	}
	var cycles []float64
	var darkSum float64
	var dark, firstPass, reworkLoops int
	for _, s := range ships {
		if s.ShippedAt.Before(from) || s.ShippedAt.After(now) {
			continue
		}
		m.Shipped++
		d := clampLevel(s.Darkness)
		darkSum += float64(d)
		if d >= 3 {
			dark++
		}
		fp := s.Submissions == 1 && s.HumanChanges == 0
		if fp {
			firstPass++
		}
		reworkLoops += max(0, s.Submissions-1) + s.HumanChanges
		if s.Regressed {
			m.Escapes++
		}
		hm := HumanMinutes(s, p)
		m.HumanMinutes += hm
		m.BaselineMinutes += p.Cost.Baseline
		c := s.ShippedAt.Sub(s.CreatedAt).Hours()
		cycles = append(cycles, c)
		i := int(s.ShippedAt.Sub(start) / bucket)
		if i >= 0 && i < len(buckets) {
			b := &buckets[i]
			b.Shipped++
			if fp {
				b.FirstPass++
			}
			b.ByDarkness[d]++
			b.HumanMinutes += hm
			b.BaselineMinutes += p.Cost.Baseline
			b.cycles = append(b.cycles, c)
		}
	}
	for i := range buckets {
		buckets[i].CycleP50H = r2(quantile(buckets[i].cycles, 0.5))
		buckets[i].HumanMinutes = r2(buckets[i].HumanMinutes)
	}
	m.Series = buckets
	if m.Shipped > 0 {
		f := float64(m.Shipped)
		m.FPY = r2(float64(firstPass) / f)
		m.ReworkRate = r2(float64(reworkLoops) / f)
		m.DarknessIndex = r2(float64(dark) / f)
		m.AvgDarkness = r2(darkSum / f)
		m.EscapeRate = r2(float64(m.Escapes) / f)
	}
	m.CycleP50H = r2(quantile(cycles, 0.5))
	m.CycleP90H = r2(quantile(cycles, 0.9))
	m.HumanMinutes = r2(m.HumanMinutes)
	m.BaselineMinutes = r2(m.BaselineMinutes)
	m.SavedMinutes = r2(math.Max(0, m.BaselineMinutes-m.HumanMinutes))
	m.CycleHistogram = histogram(cycles, 8)
	return m
}

func quantile(xs []float64, q float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	pos := q * float64(len(s)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	return s[lo] + (s[hi]-s[lo])*(pos-float64(lo))
}

func histogram(xs []float64, bins int) []HistBin {
	out := []HistBin{}
	if len(xs) == 0 {
		return out
	}
	hi := 0.0
	for _, x := range xs {
		hi = math.Max(hi, x)
	}
	width := math.Max(0.5, math.Ceil(hi/float64(bins)*2)/2)
	for i := 0; i < bins; i++ {
		out = append(out, HistBin{Lo: float64(i) * width, Hi: float64(i+1) * width})
	}
	for _, x := range xs {
		i := int(x / width)
		if i >= bins {
			i = bins - 1
		}
		out[i].N++
	}
	return out
}
