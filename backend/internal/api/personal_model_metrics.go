package api

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"sort"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

// 1.83 (AP I.1, I.6): the self-test of each local model and how reliably
// it called tools, NAS-wide per model. Both live in small files on the
// Agent's volume next to the account files (never on the stick): the
// self-test when it ran, the counts once a day and when titand stops.
// Between those the counts are only in RAM; a crash loses that day's part.
const (
	personalModelHealthFile  = "model-health.json"
	personalModelMetricsFile = "model-metrics.json"
	personalModelMetricsDays = 14
	personalModelSamples     = 512
	personalModelFileMax     = 1 << 20
)

// personalModelCounts are the counts of one model for a day or a week.
type personalModelCounts struct {
	Answers     int `json:"answers"`
	Native      int `json:"native"`
	Text        int `json:"text"`
	Repaired    int `json:"repaired"`
	Corrections int `json:"corrections"`
	Failed      int `json:"failed"`
	NoTool      int `json:"noTool"`
	Rounds      int `json:"rounds"`
	// MedianMs is the median time of a round with the model. Over several
	// days (or parts of a day around a restart) it is the mean of the daily
	// medians weighted by their rounds: an estimate, not an exact median.
	MedianMs int `json:"medianMs"`
}

type personalModelDay struct {
	Day string `json:"day"`
	personalModelCounts
}

type personalModelLive struct {
	day     string
	counts  personalModelCounts
	samples []int
}

type personalModelHealthStore struct {
	Models map[string]*personalModelFixtureResult `json:"models"`
}

type personalModelMetricsStore struct {
	Models map[string][]personalModelDay `json:"models"`
}

// personalVolume runs fn on the root of the Agent's data, under the same
// lock as the account transactions.
func (s *Server) personalVolume(fn func(*os.Root) error) error {
	s.personal.mu.Lock()
	defer s.personal.mu.Unlock()
	root, release, err := s.personalRoot()
	if err != nil {
		return err
	}
	defer release()
	defer root.Close()
	return fn(root)
}

func (s *Server) personalReadVolumeJSON(name string, v any) error {
	return s.personalVolume(func(root *os.Root) error {
		err := volumedata.ReadJSON(root, name, v, personalModelFileMax)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
}

// personalModelSelfTest is the stored self-test of a model, nil when none.
func (s *Server) personalModelSelfTest(model string) *personalModelFixtureResult {
	s.personal.modelHealthMu.Lock()
	loaded := s.personal.modelTests != nil
	result := s.personal.modelTests[model]
	s.personal.modelHealthMu.Unlock()
	if loaded {
		return result
	}
	var stored personalModelHealthStore
	if s.personalReadVolumeJSON(personalModelHealthFile, &stored) != nil {
		return nil // not readable now: read again next time
	}
	s.personal.modelHealthMu.Lock()
	defer s.personal.modelHealthMu.Unlock()
	if s.personal.modelTests == nil {
		s.personal.modelTests = map[string]*personalModelFixtureResult{}
		for k, v := range stored.Models {
			if v != nil && v.Total > 0 {
				s.personal.modelTests[k] = v
			}
		}
	}
	return s.personal.modelTests[model]
}

func (s *Server) personalSaveSelfTest(model string, result personalModelFixtureResult) error {
	s.personalModelSelfTest(model) // load the others first
	s.personal.modelHealthMu.Lock()
	if s.personal.modelTests == nil {
		s.personal.modelTests = map[string]*personalModelFixtureResult{}
	}
	s.personal.modelTests[model] = &result
	if len(s.personal.modelTests) > 64 {
		oldest := ""
		for k, v := range s.personal.modelTests {
			if oldest == "" || v.Finished.Before(s.personal.modelTests[oldest].Finished) {
				oldest = k
			}
		}
		delete(s.personal.modelTests, oldest)
	}
	stored := personalModelHealthStore{Models: map[string]*personalModelFixtureResult{}}
	for k, v := range s.personal.modelTests {
		copied := *v
		stored.Models[k] = &copied
	}
	s.personal.modelHealthMu.Unlock()
	return s.personalVolume(func(root *os.Root) error { return volumedata.WriteJSON(root, personalModelHealthFile, stored) })
}

// personalSelfTestWeak: fewer than two of three tasks passed (I.1).
func personalSelfTestWeak(r *personalModelFixtureResult) bool {
	return r != nil && r.Total > 0 && r.Passed*3 < r.Total*2
}

// errModelUnconfirmed: the model failed its self-test and the person did
// not confirm unattended runs with it; the run pauses instead.
const errModelUnconfirmed personalFailure = "model_unattended_unconfirmed"

// personalUnattendedAllowed lets a scheduled run use a model whose
// self-test was weak only after the person confirmed it for that model.
func (s *Server) personalUnattendedAllowed(u auth.User, model string) error {
	if !personalSelfTestWeak(s.personalModelSelfTest(model)) {
		return nil
	}
	confirmed := false
	if err := s.personalTxn(u, false, func(a *personalAccount) error {
		_, confirmed = a.WeakModelConfirmed[model]
		return nil
	}); err != nil {
		return err
	}
	if !confirmed {
		return errModelUnconfirmed
	}
	return nil
}

// personalModelRecord counts one answer of a local model (RAM only).
func (s *Server) personalModelRecord(model string, st *personalTurnState, now time.Time) {
	if model == "" {
		return
	}
	day := now.In(s.personalZone()).Format(time.DateOnly)
	s.personal.metricsMu.Lock()
	defer s.personal.metricsMu.Unlock()
	if s.personal.metrics == nil {
		s.personal.metrics = map[string]*personalModelLive{}
	}
	live := s.personal.metrics[model]
	if live != nil && live.day != day {
		s.personal.metricsDone = append(s.personal.metricsDone, personalModelFinished{model: model, live: *live})
		live = nil
	}
	if live == nil {
		if len(s.personal.metrics) >= 64 {
			return
		}
		live = &personalModelLive{day: day}
		s.personal.metrics[model] = live
	}
	c := &live.counts
	c.Answers++
	c.Native += st.native
	c.Text += st.textCalls
	c.Repaired += st.repaired
	c.Corrections += len(st.corrections)
	c.Failed += st.failed
	if st.noTool {
		c.NoTool++
	}
	c.Rounds += len(st.rounds)
	for _, ms := range st.rounds {
		if len(live.samples) < personalModelSamples {
			live.samples = append(live.samples, ms)
		}
	}
}

type personalModelFinished struct {
	model string
	live  personalModelLive
}

func personalMedian(samples []int) int {
	if len(samples) == 0 {
		return 0
	}
	sorted := slices.Clone(samples)
	slices.Sort(sorted)
	return sorted[len(sorted)/2]
}

func personalAddCounts(into *personalModelCounts, add personalModelCounts) {
	rounds := into.Rounds + add.Rounds
	if rounds > 0 {
		into.MedianMs = (into.MedianMs*into.Rounds + add.MedianMs*add.Rounds) / rounds
	}
	into.Answers += add.Answers
	into.Native += add.Native
	into.Text += add.Text
	into.Repaired += add.Repaired
	into.Corrections += add.Corrections
	into.Failed += add.Failed
	into.NoTool += add.NoTool
	into.Rounds = rounds
}

// personalModelMetricsFlush writes the counts of finished days, or with
// all also today's (titand stops). It writes nothing when nothing is due.
func (s *Server) personalModelMetricsFlush(now time.Time, all bool) error {
	today := now.In(s.personalZone()).Format(time.DateOnly)
	s.personal.metricsMu.Lock()
	due := s.personal.metricsDone
	s.personal.metricsDone = nil
	for model, live := range s.personal.metrics {
		if all || live.day != today {
			due = append(due, personalModelFinished{model: model, live: *live})
			delete(s.personal.metrics, model)
		}
	}
	s.personal.metricsMu.Unlock()
	if len(due) == 0 {
		return nil
	}
	err := s.personalVolume(func(root *os.Root) error {
		var stored personalModelMetricsStore
		if err := volumedata.ReadJSON(root, personalModelMetricsFile, &stored, personalModelFileMax); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if stored.Models == nil {
			stored.Models = map[string][]personalModelDay{}
		}
		for _, f := range due {
			counts := f.live.counts
			counts.MedianMs = personalMedian(f.live.samples)
			days := stored.Models[f.model]
			at := slices.IndexFunc(days, func(d personalModelDay) bool { return d.Day == f.live.day })
			if at < 0 {
				days = append(days, personalModelDay{Day: f.live.day})
				at = len(days) - 1
			}
			personalAddCounts(&days[at].personalModelCounts, counts)
			sort.Slice(days, func(i, j int) bool { return days[i].Day < days[j].Day })
			if len(days) > personalModelMetricsDays {
				days = days[len(days)-personalModelMetricsDays:]
			}
			stored.Models[f.model] = days
		}
		for len(stored.Models) > 64 {
			oldest, day := "", ""
			for k, v := range stored.Models {
				if last := v[len(v)-1].Day; oldest == "" || last < day {
					oldest, day = k, last
				}
			}
			delete(stored.Models, oldest)
		}
		return volumedata.WriteJSON(root, personalModelMetricsFile, stored)
	})
	if err != nil {
		// Keep the counts for the next try rather than losing them.
		s.personal.metricsMu.Lock()
		s.personal.metricsDone = append(due, s.personal.metricsDone...)
		if len(s.personal.metricsDone) > 256 {
			s.personal.metricsDone = s.personal.metricsDone[len(s.personal.metricsDone)-256:]
		}
		s.personal.metricsMu.Unlock()
	}
	return err
}

// personalModelReliability sums the last seven days of a model: the
// stored days and what RAM holds of the days not written yet.
func (s *Server) personalModelReliability(model string, now time.Time) *personalModelCounts {
	zone := s.personalZone()
	from := now.In(zone).AddDate(0, 0, -6).Format(time.DateOnly)
	var total personalModelCounts
	var stored personalModelMetricsStore
	_ = s.personalReadVolumeJSON(personalModelMetricsFile, &stored)
	for _, d := range stored.Models[model] {
		if d.Day >= from {
			personalAddCounts(&total, d.personalModelCounts)
		}
	}
	s.personal.metricsMu.Lock()
	live := []personalModelLive{}
	for _, f := range s.personal.metricsDone {
		if f.model == model {
			live = append(live, f.live)
		}
	}
	if l := s.personal.metrics[model]; l != nil {
		live = append(live, *l)
		live[len(live)-1].samples = slices.Clone(l.samples)
	}
	s.personal.metricsMu.Unlock()
	for _, l := range live {
		if l.day >= from {
			c := l.counts
			c.MedianMs = personalMedian(l.samples)
			personalAddCounts(&total, c)
		}
	}
	if total.Answers == 0 {
		return nil
	}
	return &total
}
