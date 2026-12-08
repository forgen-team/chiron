package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/forgen-team/chiron/internal/signals"
)

// 이번 주(홈, v5 ⑦): 챙길 사람 · 오늘 1:1 · 약속 따라가기 · 내가 할 것 · 확인할 것 · 팀 한눈에 · 지난 4주.
// 점수·순위·팀원 간 비교는 없다 — 챙길 사람은 이유별 무리 순서, 그 안은 이름순이다.

// Care kinds: why a member is on 이번 주 챙길 사람 (one card per member, every reason listed).
const (
	CareBlock   = "block"   // 막힌 듯해요 — 추정 대비 지연 연속(delay_streak)
	CareDrift   = "drift"   // 평소와 달라요 — 요즘 변화·상태 신호
	CareWeekend = "weekend" // 주말 활동
	CarePromise = "promise" // 약속 기한 지남(팀원 몫)
	CareMeeting = "meeting" // 1:1 이 오래됨(no_meeting)
	CareKudo    = "kudo"    // 인정할 일 — 최근 7일 안에 마친 팀원 약속
)

// careOrder is the display order of the kinds (무리 순서, not a priority score).
var careOrder = []string{CareBlock, CareDrift, CareWeekend, CarePromise, CareMeeting, CareKudo}

const (
	settingCareLater = "week.care_later" // JSON {memberId: "YYYY-MM-DD"} — '나중에'를 누른 팀원은 그날까지 숨긴다
	careLaterDays    = 7
	careKudoDays     = 7
	trackedDays      = 7 // 약속 따라가기: 붙인 이슈·PR 상태가 최근 7일 안에 바뀐 것
)

// CareReason is one reason a member is listed. A signal reason carries the
// signal's own text (server language); a promise reason carries the promise
// and the web words it.
type CareReason struct {
	Kind     string   `json:"kind"`
	Source   string   `json:"source"` // s 슬랙 · c 캘린더 · m 1:1·내 기록 · "" chiron 기록 · 약속은 링크 출처
	Rule     string   `json:"rule,omitempty"`
	SignalID string   `json:"signalId,omitempty"`
	Title    string   `json:"title,omitempty"`
	Basis    []string `json:"basis,omitempty"`
	NextStep string   `json:"nextStep,omitempty"`
	Promise  *Promise `json:"promise,omitempty"`
}

// CareItem is one card of 이번 주 챙길 사람.
type CareItem struct {
	MemberID   string       `json:"memberId"`
	MemberName string       `json:"memberName"`
	Role       *string      `json:"role"`
	Kind       string       `json:"kind"` // the first reason's kind (the card's tag)
	Reasons    []CareReason `json:"reasons"`
	// HowTo is the first 잘 맞는 것 line of the portrait (대하는 법) that rests on
	// enough evidence (a weak one is '더 지켜볼 것', 설계 결정 21), HowToBasis its
	// '왜' with the originals; FeedbackNote its 피드백 주는 법 note — the web picks
	// the '이렇게' line from these.
	HowTo           string  `json:"howTo"`
	HowToBasis      *Basis  `json:"howToBasis"`
	FeedbackNote    string  `json:"feedbackNote"`
	LastMeetingAt   *string `json:"lastMeetingAt"`
	NextMeetingAt   *string `json:"nextMeetingAt"`
	NextMeetingTime *string `json:"nextMeetingTime"` // "14:00" (서울) when a calendar 1:1 is linked
}

// weekInputs is what the week parts read once.
type weekInputs struct {
	now       time.Time
	today     string // YYYY-MM-DD, Asia/Seoul
	members   []Member
	open      []SignalView
	promises  []Promise
	portraits map[string]PortraitRecord
	posts     map[string]BasisPost // originals of the 잘 맞는 것 lines
	// weak holds, per member, the 요즘 변화 rules whose change rests on
	// WeakBasisMax posts or fewer ('더 지켜볼 것' there, so no reason here).
	weak  map[string]map[string]bool
	meets map[string]memberMeet
	later map[string]string
}

// WeekCare picks 이번 주 챙길 사람 — the one rule the home (GET /v1/week) and
// the 09:00 맥 알림 share; the count is len of the result. A member you still
// work with is listed when any of these holds (each is a reason, none is scored):
//   - an open signal (막힘·요즘 변화·1:1 경과·상태; '상태 체크가 오래됐어요' stays in 더 보기),
//   - a promise of theirs past its date (기한 지남),
//   - a promise of theirs finished in the last 7 days (인정할 일).
//
// '나중에' hides a member for 7 days. Order: the card's kind (careOrder), then name.
func (s *SQLiteStore) WeekCare(ctx context.Context) ([]CareItem, error) {
	if _, err := s.RefreshSignals(ctx); err != nil {
		return nil, err
	}
	in, err := s.weekInputs(ctx)
	if err != nil {
		return nil, err
	}
	return careItems(in), nil
}

// SetCareLater hides (on) or shows again (off) a member on 챙길 사람 for 7 days.
func (s *SQLiteStore) SetCareLater(ctx context.Context, memberID string, on bool) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := memberExists(ctx, tx, memberID); err != nil {
			return err
		}
		later, err := careLater(ctx, tx)
		if err != nil {
			return err
		}
		delete(later, memberID)
		if on {
			later[memberID] = seoulDay(s.now().AddDate(0, 0, careLaterDays))
		}
		raw, err := json.Marshal(later)
		if err != nil {
			return fmt.Errorf("care later: %w", err)
		}
		return putSetting(ctx, tx, settingCareLater, string(raw))
	})
}

func careLater(ctx context.Context, q queryer) (map[string]string, error) {
	out := map[string]string{}
	raw, ok, err := getSetting(ctx, q, settingCareLater)
	if err != nil || !ok {
		return out, err
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return map[string]string{}, nil // a broken value only shows everyone again
	}
	return out, nil
}

func (s *SQLiteStore) weekInputs(ctx context.Context) (weekInputs, error) {
	now := s.now()
	in := weekInputs{now: now, today: seoulDay(now), meets: map[string]memberMeet{}}
	var err error
	if in.members, err = activeMembers(ctx, s.db); err != nil {
		return in, err
	}
	if in.open, err = s.OpenSignals(ctx); err != nil {
		return in, err
	}
	if in.promises, err = s.ListPromises(ctx, ""); err != nil {
		return in, err
	}
	if in.portraits, err = s.ListPortraits(ctx); err != nil {
		return in, err
	}
	var ids []string
	for _, p := range in.portraits {
		for _, it := range p.Items {
			if it.Kind == PortraitWorks {
				ids = append(ids, it.EvidenceIDs...)
			}
		}
	}
	if in.posts, err = s.BasisPosts(ctx, ids); err != nil {
		return in, err
	}
	if in.weak, err = s.weakDriftRules(ctx, in.open); err != nil {
		return in, err
	}
	if in.later, err = careLater(ctx, s.db); err != nil {
		return in, err
	}
	for _, m := range in.members {
		if in.meets[m.ID], err = meetingContext(ctx, s.db, m.ID); err != nil {
			return in, err
		}
	}
	return in, nil
}

// weakDriftRules reads 요즘 변화 of each member with an open signal of a
// 요즘 변화 rule and keeps the rules whose change is weak (설계 결정 21: a judgment
// folded there is not a reason to 챙기기 either).
func (s *SQLiteStore) weakDriftRules(ctx context.Context, open []SignalView) (map[string]map[string]bool, error) {
	drift := map[string]bool{}
	for _, sp := range driftSpecs {
		drift[string(sp.rule)] = true
	}
	out := map[string]map[string]bool{}
	for _, sv := range open {
		if !drift[sv.Rule] {
			continue
		}
		if _, done := out[sv.MemberID]; done {
			continue
		}
		d, err := s.MemberDrift(ctx, sv.MemberID)
		if err != nil {
			return nil, err
		}
		weak := map[string]bool{}
		for _, c := range d.Changes {
			if c.Basis.Weak {
				weak[c.Rule] = true
			}
		}
		out[sv.MemberID] = weak
	}
	return out, nil
}

// careKindOf maps a signal rule to a care kind and the source chip of its lines.
func careKindOf(rule string) (kind, source string, ok bool) {
	switch signals.RuleKey(rule) {
	case signals.RuleStateStale:
		return "", "", false
	case signals.RuleDelayStreak:
		return CareBlock, "", true
	case signals.RuleNoMeeting:
		return CareMeeting, "c", true
	case signals.RuleWeekend:
		return CareWeekend, "s", true
	case signals.RulePostsDrop, signals.RuleToneShorter, signals.RuleTonePlainer, signals.RuleReplySlower, signals.RuleLateNight:
		return CareDrift, "s", true
	default: // 상태·스트레스·충돌 — 1:1 과 내가 적은 것에서
		return CareDrift, "m", true
	}
}

func careItems(in weekInputs) []CareItem {
	reasons := map[string][]CareReason{}
	for _, sv := range in.open {
		kind, src, ok := careKindOf(sv.Rule)
		if !ok || in.weak[sv.MemberID][sv.Rule] {
			continue
		}
		reasons[sv.MemberID] = append(reasons[sv.MemberID], CareReason{Kind: kind, Source: src, Rule: sv.Rule, SignalID: sv.ID,
			Title: sv.Title, Basis: sv.Basis, NextStep: sv.NextStep})
	}
	kudoFrom := formatTime(in.now.AddDate(0, 0, -careKudoDays))
	for i := range in.promises {
		p := in.promises[i]
		if p.Owner != PromiseMember {
			continue
		}
		switch {
		case p.State == PromiseStateLate:
			reasons[p.MemberID] = append(reasons[p.MemberID], CareReason{Kind: CarePromise, Source: linkSource(p), Promise: &p})
		case p.State == PromiseStateDone && p.DoneAt != nil && *p.DoneAt >= kudoFrom:
			reasons[p.MemberID] = append(reasons[p.MemberID], CareReason{Kind: CareKudo, Source: linkSource(p), Promise: &p})
		}
	}
	out := []CareItem{}
	for _, m := range in.members {
		rs := reasons[m.ID]
		if len(rs) == 0 || in.today < in.later[m.ID] {
			continue
		}
		out = append(out, careItem(m, rs, in))
	}
	sort.SliceStable(out, func(i, j int) bool { return careRank(out[i].Kind) < careRank(out[j].Kind) })
	return out
}

func careItem(m Member, rs []CareReason, in weekInputs) CareItem {
	sort.SliceStable(rs, func(i, j int) bool { return careRank(rs[i].Kind) < careRank(rs[j].Kind) })
	mm := in.meets[m.ID]
	item := CareItem{MemberID: m.ID, MemberName: m.DisplayName, Role: m.Role, Kind: rs[0].Kind, Reasons: rs,
		LastMeetingAt: mm.lastDay, NextMeetingAt: mm.plannedDay, NextMeetingTime: mm.plannedTime()}
	if p, ok := in.portraits[m.ID]; ok {
		item.FeedbackNote = p.Feedback.Note
		for _, it := range p.Items {
			if it.Kind != PortraitWorks {
				continue
			}
			if b := NewBasis(it.Why, it.EvidenceIDs, in.posts); !b.Weak {
				item.HowTo, item.HowToBasis = it.Text, &b
				break
			}
		}
	}
	return item
}

func careRank(kind string) int {
	for i, k := range careOrder {
		if k == kind {
			return i
		}
	}
	return len(careOrder)
}

func linkSource(p Promise) string {
	if p.Link != nil {
		return p.Link.Source
	}
	return "m"
}

// memberMeet is a member's last held 1:1 and the planned one.
type memberMeet struct {
	lastID, lastStatus string
	lastDay            *string // YYYY-MM-DD
	plannedID          string
	plannedDay         *string // YYYY-MM-DD
	plannedStart       *time.Time
}

// plannedTime is the linked calendar 1:1's start in Seoul ("14:00"), nil without one.
func (mm memberMeet) plannedTime() *string {
	if mm.plannedStart == nil {
		return nil
	}
	v := mm.plannedStart.In(cardZone).Format("15:04")
	return &v
}

func meetingContext(ctx context.Context, q queryer, memberID string) (memberMeet, error) {
	var mm memberMeet
	var held sql.NullString
	err := q.QueryRowContext(ctx, `SELECT id, status, held_at FROM meetings WHERE member_id = ? AND status IN ('held', 'recorded')
		AND held_at IS NOT NULL ORDER BY held_at DESC, created_at DESC LIMIT 1`, memberID).Scan(&mm.lastID, &mm.lastStatus, &held)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return mm, wrapErr("last 1:1", err)
	}
	if held.Valid {
		d := scheduledDay(held.String)
		mm.lastDay = &d
	}
	var day, start sql.NullString
	err = q.QueryRowContext(ctx, `SELECT mt.id, mt.scheduled_at,
		(SELECT e.start_at FROM calendar_events e WHERE e.meeting_id = mt.id ORDER BY e.start_at LIMIT 1)
		FROM meetings mt WHERE mt.member_id = ? AND mt.status = 'planned' ORDER BY mt.created_at DESC LIMIT 1`, memberID).Scan(&mm.plannedID, &day, &start)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return mm, wrapErr("planned 1:1", err)
	}
	if day.Valid {
		d := scheduledDay(day.String)
		mm.plannedDay = &d
	}
	if t, ok := parseCalendarTime(start.String); ok && start.Valid {
		mm.plannedStart = &t
		if mm.plannedDay == nil { // 캘린더 일정만 붙은 1:1 은 그 날이 예정일
			d := seoulDay(t)
			mm.plannedDay = &d
		}
	}
	return mm, nil
}
