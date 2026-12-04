package api

import (
	"math"
	"time"
)

// 1.83 (AP G.2): the Agent's own RAM ring of one-minute samples for its
// monitoring rules – independent of the optional history on a volume
// (package monitoring keeps only hourly samples in RAM, and only while it
// records). Only series a rule needs are kept, each at most 24 hours, and
// at most personalMonitorSeriesMax series: about 11.5 KiB per series,
// at most about 3 MiB in all (TestPersonalMonitorRingBounded).

const (
	personalMonitorRingLen   = 24 * 60
	personalMonitorSeriesMax = 256
)

// personalMonitorSeries is one series: slot = minute modulo the length,
// with the minute it holds (0: empty), so that an old slot never counts.
type personalMonitorSeries struct {
	mins [personalMonitorRingLen]int32
	vals [personalMonitorRingLen]float32
	last int32
}

type personalMonitorRing struct {
	series map[string]*personalMonitorSeries
	// full counts samples not kept because the ring had no room for a new
	// series (the rule still works on its current value).
	full int
}

// personalMonitorSample is one sample for the API and the tools.
type personalMonitorSample struct {
	At    time.Time `json:"at"`
	Value float64   `json:"value"`
}

func personalMonitorMinute(at time.Time) int32 { return int32(at.Unix() / 60) }

// add keeps v as the sample of its minute; false when there is no room.
func (r *personalMonitorRing) add(key string, at time.Time, v float64) bool {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return false
	}
	if r.series == nil {
		r.series = map[string]*personalMonitorSeries{}
	}
	s := r.series[key]
	if s == nil {
		if len(r.series) >= personalMonitorSeriesMax {
			r.full++
			return false
		}
		s = &personalMonitorSeries{}
		r.series[key] = s
	}
	m := personalMonitorMinute(at)
	slot := int(m) % personalMonitorRingLen
	if slot < 0 {
		slot += personalMonitorRingLen
	}
	s.mins[slot], s.vals[slot] = m, float32(v)
	if m > s.last {
		s.last = m
	}
	return true
}

// points are the samples of a series in [from, to], oldest first; never
// older than 24 hours before its newest sample.
func (r *personalMonitorRing) points(key string, from, to time.Time) []personalMonitorSample {
	s := r.series[key]
	if s == nil {
		return nil
	}
	lo, hi := personalMonitorMinute(from), personalMonitorMinute(to)
	if oldest := s.last - personalMonitorRingLen + 1; lo < oldest {
		lo = oldest
	}
	if hi > s.last {
		hi = s.last
	}
	var out []personalMonitorSample
	for m := lo; m <= hi; m++ {
		slot := int(m) % personalMonitorRingLen
		if slot < 0 {
			slot += personalMonitorRingLen
		}
		if s.mins[slot] == m && m != 0 {
			out = append(out, personalMonitorSample{At: time.Unix(int64(m)*60, 0).UTC(), Value: float64(s.vals[slot])})
		}
	}
	return out
}

// keep drops every series no rule needs any more.
func (r *personalMonitorRing) keep(needed map[string]bool) {
	for key := range r.series {
		if !needed[key] {
			delete(r.series, key)
		}
	}
}

// personalMonitorStats are min, mean, max and the trend per hour of a
// list of samples (least squares); ok false without samples.
type personalMonitorStats struct {
	Samples int      `json:"samples"`
	Min     float64  `json:"min"`
	Avg     float64  `json:"avg"`
	Max     float64  `json:"max"`
	Last    float64  `json:"last"`
	PerHour *float64 `json:"trendPerHour,omitempty"`
}

func personalMonitorStatsOf(samples []personalMonitorSample) (personalMonitorStats, bool) {
	if len(samples) == 0 {
		return personalMonitorStats{}, false
	}
	st := personalMonitorStats{Samples: len(samples), Min: samples[0].Value, Max: samples[0].Value, Last: samples[len(samples)-1].Value}
	var sum, sx, sy, sxx, sxy float64
	t0 := samples[0].At
	for _, p := range samples {
		sum += p.Value
		st.Min, st.Max = min(st.Min, p.Value), max(st.Max, p.Value)
		x := p.At.Sub(t0).Hours()
		sx, sy, sxx, sxy = sx+x, sy+p.Value, sxx+x*x, sxy+x*p.Value
	}
	n := float64(len(samples))
	st.Avg = sum / n
	if d := n*sxx - sx*sx; len(samples) >= 3 && d > 0 {
		slope := (n*sxy - sx*sy) / d
		slope = math.Round(slope*100) / 100
		st.PerHour = &slope
	}
	st.Min, st.Avg, st.Max, st.Last = round2(st.Min), round2(st.Avg), round2(st.Max), round2(st.Last)
	return st, true
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
