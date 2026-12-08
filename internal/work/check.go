package work

import (
	"context"
	"math"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// [제안값] pass lines: 20+ finished items, 90% range holds 80–97%,
// 50% range holds 35–65%.
const (
	CheckMinSample = 20
	Target90Low    = 0.80
	Target90High   = 0.97
	Target50Low    = 0.35
	Target50High   = 0.65
)

// CoverageGroup counts finished items whose actual hours fell inside the
// fixed ranges (90% = P05–P95, 50% = P25–P75).
type CoverageGroup struct {
	TypeKey string  `json:"typeKey,omitempty"`
	Label   string  `json:"label"`
	N       int     `json:"n"`
	In90    int     `json:"in90"`
	In50    int     `json:"in50"`
	Rate90  float64 `json:"rate90"`
	Rate50  float64 `json:"rate50"`
}

func (g *CoverageGroup) add(c store.CheckedForecast) {
	g.N++
	if c.ActualHours >= c.P05Hours && c.ActualHours <= c.P95Hours {
		g.In90++
	}
	if c.ActualHours >= c.P25Hours && c.ActualHours <= c.P75Hours {
		g.In50++
	}
	g.Rate90 = float64(g.In90) / float64(g.N)
	g.Rate50 = float64(g.In50) / float64(g.N)
}

// CheckedItem is one finished item against its first fixed range. It names
// the work, not the person: this screen checks the model, not people.
type CheckedItem struct {
	WorkItemID  string  `json:"workItemId"`
	Title       string  `json:"title"`
	TypeLabel   string  `json:"typeLabel"`
	P05Hours    float64 `json:"p05Hours"`
	P25Hours    float64 `json:"p25Hours"`
	P75Hours    float64 `json:"p75Hours"`
	P95Hours    float64 `json:"p95Hours"`
	ActualHours float64 `json:"actualHours"`
	MadeAt      string  `json:"madeAt"`
}

// Coverage is the 추정 점검 (D2) screen.
type Coverage struct {
	Overall     CoverageGroup   `json:"overall"`
	ByType      []CoverageGroup `json:"byType"`
	Items       []CheckedItem   `json:"items"`
	MinSample   int             `json:"minSample"`
	SmallSample bool            `json:"smallSample"`
	Target90    [2]float64      `json:"target90"`
	Target50    [2]float64      `json:"target50"`
	// Retired counts finished items left out because they ended more than
	// RetiredDays ago (계산 제외; the records stay).
	Retired     int `json:"retired"`
	RetiredDays int `json:"retiredDays"`
}

// Check computes D2 coverage over every finished item with a fixed forecast.
func (p *Planner) Check(ctx context.Context) (Coverage, error) {
	checked, err := p.Store.ListCheckedForecasts(ctx)
	if err != nil {
		return Coverage{}, err
	}
	d, err := p.load(ctx)
	if err != nil {
		return Coverage{}, err
	}
	out := Coverage{Overall: CoverageGroup{Label: i18n.T("screen.work.overall")}, ByType: []CoverageGroup{}, Items: []CheckedItem{},
		MinSample: CheckMinSample, Target90: [2]float64{Target90Low, Target90High}, Target50: [2]float64{Target50Low, Target50High},
		RetiredDays: store.WorkCalcDays}
	byType := map[string]int{}
	now := p.now()
	for _, c := range checked {
		if store.WorkCalcExcluded(store.WorkDone, c.FinishedAt, now) {
			out.Retired++
			continue
		}
		out.Overall.add(c)
		i, ok := byType[c.TypeKey]
		if !ok {
			i = len(out.ByType)
			byType[c.TypeKey] = i
			out.ByType = append(out.ByType, CoverageGroup{TypeKey: c.TypeKey, Label: d.types[c.TypeKey].Label})
		}
		out.ByType[i].add(c)
		out.Items = append(out.Items, checkedItem(d, c))
	}
	out.SmallSample = out.Overall.N < CheckMinSample
	return out, nil
}

func checkedItem(d *memberData, c store.CheckedForecast) CheckedItem {
	it := CheckedItem{TypeLabel: d.types[c.TypeKey].Label, P05Hours: c.P05Hours, P25Hours: c.P25Hours,
		P75Hours: c.P75Hours, P95Hours: c.P95Hours, ActualHours: c.ActualHours, MadeAt: c.MadeAt}
	if c.WorkItemID != nil {
		it.WorkItemID = *c.WorkItemID
		if w, ok := d.item(it.WorkItemID); ok {
			it.Title = w.Title
		}
	}
	return it
}

// TypeRatio is one member's current multiplier for one work type. It is
// only ever returned for a single member (추정 확인): the number is
// something to check with them in a 1:1, never to compare across people.
type TypeRatio struct {
	TypeKey     string                 `json:"typeKey"`
	Label       string                 `json:"label"`
	Ratio       float64                `json:"ratio"`
	Count       int                    `json:"count"`
	LowHistory  bool                   `json:"lowHistory"`
	TeamAverage bool                   `json:"teamAverage"`
	Reviews     []store.EstimateReview `json:"reviews"`
}

// Ratios lists the member's multiplier per active work type (label order):
// e^μ, the median actual/estimate ratio, rounded to 0.1.
func (p *Planner) Ratios(ctx context.Context, memberID string) ([]TypeRatio, error) {
	d, err := p.load(ctx)
	if err != nil {
		return nil, err
	}
	if o, ok := d.others[memberID]; ok {
		return nil, devOnly(o.DisplayName)
	}
	if _, ok := d.members[memberID]; !ok {
		return nil, store.ErrNotFound
	}
	model, err := p.fit(d)
	if err != nil {
		return nil, err
	}
	types, err := p.Store.ListWorkTypes(ctx, false)
	if err != nil {
		return nil, err
	}
	out := []TypeRatio{}
	for _, t := range types {
		e := model.Estimate(memberID, t.Key)
		r := TypeRatio{TypeKey: t.Key, Label: t.Label, Ratio: math.Round(math.Exp(e.Mu)*10) / 10, Count: e.CountPK,
			LowHistory: e.LowHistory, TeamAverage: e.StartsFromTeamAverage(), Reviews: []store.EstimateReview{}}
		for _, rv := range d.reviews {
			if rv.MemberID == memberID && rv.TypeKey == t.Key {
				r.Reviews = append(r.Reviews, rv)
			}
		}
		out = append(out, r)
	}
	return out, nil
}
