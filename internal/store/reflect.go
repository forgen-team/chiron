package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/signals"
)

// 내 관리 돌아보기(/reflect): 팀장이 자기 관리를 돌아보는 목록. 팀원끼리 견주거나
// 순위·점수를 매기지 않는다 — 각 목록은 이름순 또는 오래된 순(사실 순서)이고, 줄마다
// 한 사람의 사실만 담는다. 셸 오늘 카드(/v1/today-cards)에는 넣지 않는다.

// SettingReflectHypothesisDays is 설정 › 판단 기준 '가설 다시 보기' (settings 표, 마이그레이션 없음).
const SettingReflectHypothesisDays = "reflect_hypothesis_days"

// [제안값] 가설 다시 보기: 마지막 뒷받침 근거가 90일 넘게 지났으면 다시 본다. 최근성
// 반감기가 180일이라 90일이면 그 근거의 무게가 이미 0.71 로 줄었고, 면담 주기 14일이면
// 면담 6번 동안 이 가설을 뒷받침하는 근거가 없었다는 뜻이다. 범위는 30일 ~ 365일(1
// 계산에서 빠지는 나이).
const (
	DefaultReflectHypothesisDays = 90
	MinReflectHypothesisDays     = 30
	MaxReflectHypothesisDays     = int(persona.DefaultMaxAgeDays)
)

// [제안값] 근거가 한쪽으로 치우쳤다고 볼 최소 근거 수(팀원·성향 하나당). 강점·주의할 점이
// 반반 나오는 성향이라도 근거 3개가 모두 한쪽일 확률은 25%(2 × 0.5³)라 우연과 가르기 어렵고,
// 4개면 12.5%로 줄어든다. 확신도 '낮음'을 벗어나는 데도 말 근거 3~4개가 든다.
// 이보다 적으면 '판단 보류'로 따로 둔다.
const ReflectPolarityMinEvidence = 4

// ReflectView is GET /v1/reflect.
type ReflectView struct {
	// Meetings: 면담을 오래 못 한 사람(no_meeting 과 같은 기준), 마지막 면담이 오래된 순.
	Meetings []ReflectMeeting `json:"meetings"`
	// Polarity: 근거가 강점만·주의할 점만 있는 성향(근거 ≥ 최소 수), 이름순 · 성향 순.
	Polarity []ReflectPolarity `json:"polarity"`
	// PolarityHeld: 한쪽뿐이지만 근거가 최소 수보다 적어 판단을 보류한 성향.
	PolarityHeld []ReflectPolarity `json:"polarityHeld"`
	// Hypotheses: 마지막 뒷받침 근거가 오래된 가설, 오래된 순.
	Hypotheses []ReflectHypothesis `json:"hypotheses"`
	// Unrecorded: 기록 안 한 면담 — 오늘 ③ 과 같은 계산(SplitPlanned).
	Unrecorded []PlannedMeeting `json:"unrecorded"`
	Criteria   ReflectCriteria  `json:"criteria"`
}

// ReflectCriteria are the thresholds the view used (화면에 기준으로 보인다).
type ReflectCriteria struct {
	PolarityMinEvidence int `json:"polarityMinEvidence"`
	HypothesisDays      int `json:"hypothesisDays"`
}

// ReflectMeeting is one member past cadence × 배수 without a meeting.
type ReflectMeeting struct {
	MemberID   string `json:"memberId"`
	MemberName string `json:"memberName"`
	// LastMeetingAt is nil before any meeting; then Since is started_with_at.
	LastMeetingAt *string `json:"lastMeetingAt"`
	Since         string  `json:"since"`
	Days          int     `json:"days"`
	CadenceDays   int     `json:"cadenceDays"`
	Factor        float64 `json:"factor"`
}

// ReflectPolarity is one member's one trait axis: approved evidence by side.
type ReflectPolarity struct {
	MemberID   string `json:"memberId"`
	MemberName string `json:"memberName"`
	AxisKey    string `json:"axisKey"`
	AxisLabel  string `json:"axisLabel"`
	Strength   int    `json:"strength"`
	Caution    int    `json:"caution"`
}

// ReflectHypothesis is an active hypothesis whose newest support is old.
type ReflectHypothesis struct {
	HypothesisID string `json:"hypothesisId"`
	MemberID     string `json:"memberId"`
	MemberName   string `json:"memberName"`
	AxisKey      string `json:"axisKey"`
	AxisLabel    string `json:"axisLabel"`
	Statement    string `json:"statement"`
	// LastSupportAt is nil when no evidence supports it; Days then counts from creation.
	LastSupportAt *string `json:"lastSupportAt"`
	Days          int     `json:"days"`
}

// ReflectSettings is 설정 › 판단 기준 '가설 다시 보기'.
type ReflectSettings struct {
	HypothesisDays int `json:"hypothesisDays"`
}

// Reflect assembles 내 관리 돌아보기 for the active members.
func (s *SQLiteStore) Reflect(ctx context.Context) (ReflectView, error) {
	now := s.now()
	v := ReflectView{Meetings: []ReflectMeeting{}, Polarity: []ReflectPolarity{}, PolarityHeld: []ReflectPolarity{},
		Hypotheses: []ReflectHypothesis{}, Unrecorded: []PlannedMeeting{}}
	days, err := s.ReflectHypothesisDays(ctx)
	if err != nil {
		return v, err
	}
	v.Criteria = ReflectCriteria{PolarityMinEvidence: ReflectPolarityMinEvidence, HypothesisDays: days}
	members, err := activeMembers(ctx, s.db)
	if err != nil {
		return v, err
	}
	if v.Meetings, err = s.reflectMeetings(ctx, members, now); err != nil {
		return v, err
	}
	if v.Polarity, v.PolarityHeld, err = s.reflectPolarity(ctx, now); err != nil {
		return v, err
	}
	if v.Hypotheses, err = s.reflectHypotheses(ctx, days, now); err != nil {
		return v, err
	}
	planned, err := s.plannedMeetings(ctx)
	if err != nil {
		return v, err
	}
	v.Unrecorded, _ = SplitPlanned(planned, now)
	return v, nil
}

// reflectMeetings uses the no_meeting rule as the signal does: the member's
// own override or the base factor (also when the signal is switched off —
// 돌아보기는 알림이 아니라 기준만 빌린다).
func (s *SQLiteStore) reflectMeetings(ctx context.Context, members []Member, now time.Time) ([]ReflectMeeting, error) {
	cfg, err := s.LoadSignalConfig(ctx)
	if err != nil {
		return nil, err
	}
	out := []ReflectMeeting{}
	for _, m := range members {
		rule, err := cfg.RuleFor(m.ID, signals.RuleNoMeeting)
		if err != nil {
			return nil, err
		}
		if rule.Params.Factor <= 0 {
			rule.Params.Factor = signals.DefaultNoMeetingFactor
		}
		in := signals.MemberInput{MemberID: m.ID, MeetingCadenceDays: m.MeetingCadenceDays}
		if m.StartedWithAt != nil {
			in.StartedWithAt = parseStoredTime(*m.StartedWithAt)
		}
		if in.Meetings, err = signalMeetings(ctx, s.db, m.ID); err != nil {
			return nil, err
		}
		g, due := signals.MeetingOverdue(in, rule.Params, now)
		if !due {
			continue
		}
		r := ReflectMeeting{MemberID: m.ID, MemberName: m.DisplayName, Since: g.Ref.UTC().Format("2006-01-02"),
			Days: g.Elapsed, CadenceDays: g.Cadence, Factor: g.Factor}
		if g.HasMeeting() {
			r.LastMeetingAt = &r.Since
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Since < out[j].Since })
	return out, nil
}

// reflectPolarity counts approved, not excluded evidence of the last 365 days
// (older evidence leaves the calculation) per active member and trait axis.
func (s *SQLiteStore) reflectPolarity(ctx context.Context, now time.Time) (skewed, held []ReflectPolarity, err error) {
	since := now.UTC().AddDate(0, 0, -int(persona.DefaultMaxAgeDays)).Format("2006-01-02")
	rows, err := s.db.QueryContext(ctx, `SELECT m.id, m.display_name, a.key, a.label,
			SUM(CASE WHEN e.polarity = 'strength' THEN 1 ELSE 0 END), SUM(CASE WHEN `+cautionCountSQL+` THEN 1 ELSE 0 END)
		FROM evidence e JOIN members m ON m.id = e.member_id JOIN axes a ON a.key = e.axis_key
		WHERE m.archived_at IS NULL AND a.kind = 'trait' AND e.excluded_at IS NULL AND e.observed_at >= ?
		GROUP BY m.id, a.key ORDER BY m.display_name, m.id, a.sort`, since)
	if err != nil {
		return nil, nil, fmt.Errorf("reflect polarity: %w", err)
	}
	defer rows.Close()
	skewed, held = []ReflectPolarity{}, []ReflectPolarity{}
	for rows.Next() {
		var p ReflectPolarity
		if err := rows.Scan(&p.MemberID, &p.MemberName, &p.AxisKey, &p.AxisLabel, &p.Strength, &p.Caution); err != nil {
			return nil, nil, fmt.Errorf("scan reflect polarity: %w", err)
		}
		if p.Strength > 0 && p.Caution > 0 {
			continue
		}
		if p.Strength+p.Caution >= ReflectPolarityMinEvidence {
			skewed = append(skewed, p)
		} else {
			held = append(held, p)
		}
	}
	return skewed, held, rows.Err()
}

// reflectHypotheses lists active hypotheses whose newest supporting evidence
// (excluded rows do not count) — or, with none, the hypothesis itself — is
// more than days old.
func (s *SQLiteStore) reflectHypotheses(ctx context.Context, days int, now time.Time) ([]ReflectHypothesis, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT h.id, m.id, m.display_name, a.key, a.label, h.statement, h.created_at,
			(SELECT MAX(e.observed_at) FROM hypothesis_evidence he JOIN evidence e ON e.id = he.evidence_id
			 WHERE he.hypothesis_id = h.id AND he.stance = 'support' AND e.excluded_at IS NULL)
		FROM hypotheses h JOIN members m ON m.id = h.member_id JOIN axes a ON a.key = h.axis_key
		WHERE h.status = 'active' AND m.archived_at IS NULL ORDER BY m.display_name, m.id, a.sort, h.created_at`)
	if err != nil {
		return nil, fmt.Errorf("reflect hypotheses: %w", err)
	}
	defer rows.Close()
	out := []ReflectHypothesis{}
	refs := map[string]time.Time{}
	for rows.Next() {
		var h ReflectHypothesis
		var created string
		var support sql.NullString
		if err := rows.Scan(&h.HypothesisID, &h.MemberID, &h.MemberName, &h.AxisKey, &h.AxisLabel, &h.Statement, &created, &support); err != nil {
			return nil, fmt.Errorf("scan reflect hypothesis: %w", err)
		}
		ref := parseStoredTime(created)
		if support.Valid {
			ref = parseStoredTime(support.String)
			h.LastSupportAt = &support.String
		}
		h.Days = calendarDays(ref, now)
		if h.Days <= days {
			continue
		}
		refs[h.HypothesisID] = ref
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool { return refs[out[i].HypothesisID].Before(refs[out[j].HypothesisID]) })
	return out, nil
}

func calendarDays(from, to time.Time) int {
	day := func(t time.Time) time.Time {
		y, m, d := t.UTC().Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	return int(day(to).Sub(day(from)).Hours() / 24)
}

// ReflectHypothesisDays reads '가설 다시 보기' (default 90).
func (s *SQLiteStore) ReflectHypothesisDays(ctx context.Context) (int, error) {
	v, ok, err := getSetting(ctx, s.db, SettingReflectHypothesisDays)
	if err != nil || !ok {
		return DefaultReflectHypothesisDays, err
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < MinReflectHypothesisDays || n > MaxReflectHypothesisDays {
		return 0, fmt.Errorf("setting %s: bad value %q", SettingReflectHypothesisDays, v)
	}
	return n, nil
}

// ReflectSettings reads the 판단 기준 section.
func (s *SQLiteStore) ReflectSettings(ctx context.Context) (ReflectSettings, error) {
	days, err := s.ReflectHypothesisDays(ctx)
	return ReflectSettings{HypothesisDays: days}, err
}

// SetReflectHypothesisDays changes '가설 다시 보기' and logs it (tuning_log).
func (s *SQLiteStore) SetReflectHypothesisDays(ctx context.Context, days int, reason string) (ReflectSettings, error) {
	if err := needReason(reason); err != nil {
		return ReflectSettings{}, err
	}
	if days < MinReflectHypothesisDays || days > MaxReflectHypothesisDays {
		return ReflectSettings{}, invalid("reflect.bad_hypothesis_days", i18n.P("min", MinReflectHypothesisDays), i18n.P("max", MaxReflectHypothesisDays))
	}
	before, err := s.ReflectHypothesisDays(ctx)
	if err != nil {
		return ReflectSettings{}, err
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if err := putSetting(ctx, tx, SettingReflectHypothesisDays, strconv.Itoa(days)); err != nil {
			return err
		}
		return s.logTuning(ctx, tx, SettingReflectHypothesisDays, before, days, reason)
	})
	if err != nil {
		return ReflectSettings{}, err
	}
	return s.ReflectSettings(ctx)
}
