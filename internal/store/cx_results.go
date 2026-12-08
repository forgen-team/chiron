package store

import (
	"context"
	"time"
)

// 결과판: 확정한 CX 피드백만 센다. 긍정 = 칭찬, 부정 = 불만 + 버그, 문의는 비율에 넣지 않는다.
// 표본 n(칭찬+불만+버그)이 기준(설정 MinSample)보다 적으면 비율 대신 판단 보류(nil).
// 한 사람의 결과는 그 사람 화면에서만 — 여러 사람의 결과를 한꺼번에 내는 함수·순위·점수 합산은 없다.

// CXMonths is how many months a trend shows [제안값 6: 반기 — 출시 뒤 반응이 가라앉는 기간].
const CXMonths = 6

// CXTally counts confirmed feedback by kind with the positive share.
type CXTally struct {
	Praise    int `json:"praise"`
	Question  int `json:"question"`
	Complaint int `json:"complaint"`
	Bug       int `json:"bug"`
	// N is the sample of the share: praise + complaint + bug.
	N int `json:"n"`
	// PositiveShare = praise / N; nil = 판단 보류(N < MinSample).
	PositiveShare *float64 `json:"positiveShare"`
}

func (t *CXTally) add(kind string) {
	switch kind {
	case CXPraise:
		t.Praise++
	case CXQuestion:
		t.Question++
	case CXComplaint:
		t.Complaint++
	case CXBug:
		t.Bug++
	}
}

func (t *CXTally) settle(minSample int) {
	t.N = t.Praise + t.Complaint + t.Bug
	t.PositiveShare = nil
	if t.N >= minSample && t.N > 0 {
		v := float64(t.Praise) / float64(t.N)
		t.PositiveShare = &v
	}
}

// CXMonth is one month of a trend (YYYY-MM, local).
type CXMonth struct {
	Month string `json:"month"`
	CXTally
}

// CXEvidence is one confirmed message behind a number: its Slack link and the feature's PR links.
type CXEvidence struct {
	ID           string   `json:"id"`
	Kind         string   `json:"kind"`
	Permalink    string   `json:"permalink"`
	Text         *string  `json:"text"`
	PostedAt     string   `json:"postedAt"`
	FeatureID    string   `json:"featureId"`
	FeatureTitle string   `json:"featureTitle"`
	PRLinks      []string `json:"prLinks"`
}

// CXFeatureResult is one feature with its tally, monthly trend and evidence.
type CXFeatureResult struct {
	CXFeature
	MinSample int          `json:"minSample"`
	Tally     CXTally      `json:"tally"`
	Months    []CXMonth    `json:"months"`
	Evidence  []CXEvidence `json:"evidence"`
}

// CXMemberFeature is a feature the member made, with its tally.
type CXMemberFeature struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	ReleasedAt string  `json:"releasedAt"`
	Tally      CXTally `json:"tally"`
}

// CXMemberResult is "이 사람이 만든 기능의 피드백": features by release time,
// the tally over them, the monthly trend and every message behind it.
type CXMemberResult struct {
	MemberID    string            `json:"memberId"`
	GitHubLogin *string           `json:"githubLogin"`
	MinSample   int               `json:"minSample"`
	Tally       CXTally           `json:"tally"`
	Months      []CXMonth         `json:"months"`
	Features    []CXMemberFeature `json:"features"`
	Evidence    []CXEvidence      `json:"evidence"`
}

// maxCXEvidence: messages read for one result [제안값 — 반년 치 한 사람·한 기능에 넉넉함].
const maxCXEvidence = 500

// CXFeatureResult is the board's detail of one feature (a part answers its root).
func (s *SQLiteStore) CXFeatureResult(ctx context.Context, featureID string) (CXFeatureResult, error) {
	f, err := s.GetCXFeature(ctx, featureID)
	if err != nil {
		return CXFeatureResult{}, err
	}
	set, err := s.CXSettings(ctx)
	if err != nil {
		return CXFeatureResult{}, err
	}
	list, err := s.ListCXFeedback(ctx, CXFeedbackFilter{FeatureID: f.ID, Limit: maxCXEvidence})
	if err != nil {
		return CXFeatureResult{}, err
	}
	out := CXFeatureResult{CXFeature: f, MinSample: set.MinSample, Evidence: evidenceOf(list)}
	out.Tally, out.Months = s.tally(out.Evidence, set.MinSample)
	return out, nil
}

// CXMemberResult is one member's result (no GitHub login → empty, Linked false on the screen).
func (s *SQLiteStore) CXMemberResult(ctx context.Context, memberID string) (CXMemberResult, error) {
	m, err := s.GetMember(ctx, memberID)
	if err != nil {
		return CXMemberResult{}, err
	}
	set, err := s.CXSettings(ctx)
	if err != nil {
		return CXMemberResult{}, err
	}
	out := CXMemberResult{MemberID: m.ID, GitHubLogin: m.GitHubLogin, MinSample: set.MinSample, Features: []CXMemberFeature{}, Evidence: []CXEvidence{}}
	if m.GitHubLogin != nil {
		list, err := s.ListCXFeedback(ctx, CXFeedbackFilter{MemberID: m.ID, Limit: maxCXEvidence})
		if err != nil {
			return CXMemberResult{}, err
		}
		out.Evidence = evidenceOf(list)
		features, err := s.ListCXFeatures(ctx)
		if err != nil {
			return CXMemberResult{}, err
		}
		perFeature := map[string]*CXTally{}
		for _, ev := range out.Evidence {
			if perFeature[ev.FeatureID] == nil {
				perFeature[ev.FeatureID] = &CXTally{}
			}
			perFeature[ev.FeatureID].add(ev.Kind)
		}
		for _, f := range features { // newest release first
			if !madeBy(f, m.ID) {
				continue
			}
			mf := CXMemberFeature{ID: f.ID, Title: f.Title, ReleasedAt: f.ReleasedAt}
			if t := perFeature[f.ID]; t != nil {
				mf.Tally = *t
			}
			mf.Tally.settle(set.MinSample)
			out.Features = append(out.Features, mf)
		}
	}
	out.Tally, out.Months = s.tally(out.Evidence, set.MinSample)
	return out, nil
}

func madeBy(f CXFeature, memberID string) bool {
	for _, m := range f.Members {
		if m.ID == memberID {
			return true
		}
	}
	return false
}

func evidenceOf(list []CXFeedback) []CXEvidence {
	out := []CXEvidence{}
	for _, fb := range list {
		if fb.Kind == nil || fb.FeatureID == nil {
			continue
		}
		ev := CXEvidence{ID: fb.ID, Kind: *fb.Kind, Permalink: fb.Permalink, Text: fb.Text, PostedAt: fb.PostedAt,
			FeatureID: *fb.FeatureID, PRLinks: fb.PRLinks}
		if fb.FeatureTitle != nil {
			ev.FeatureTitle = *fb.FeatureTitle
		}
		out = append(out, ev)
	}
	return out
}

// tally sums the evidence and buckets the last CXMonths months (oldest first).
func (s *SQLiteStore) tally(evidence []CXEvidence, minSample int) (CXTally, []CXMonth) {
	var total CXTally
	now := s.now().Local()
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local).AddDate(0, -(CXMonths - 1), 0)
	months := make([]CXMonth, CXMonths)
	index := map[string]int{}
	for i := range months {
		key := first.AddDate(0, i, 0).Format("2006-01")
		months[i] = CXMonth{Month: key}
		index[key] = i
	}
	for _, ev := range evidence {
		total.add(ev.Kind)
		if i, ok := index[parseStoredTime(ev.PostedAt).Local().Format("2006-01")]; ok {
			months[i].add(ev.Kind)
		}
	}
	total.settle(minSample)
	for i := range months {
		months[i].settle(minSample)
	}
	return total, months
}
