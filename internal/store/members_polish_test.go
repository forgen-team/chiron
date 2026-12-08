package store

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/migrations"
)

// retireSeed: one member with one G1 hypothesis on blocked (확신 낮음).
func retireSeed(t *testing.T) (*SQLiteStore, Member, string) {
	t.Helper()
	st := migrated(t)
	m := newMember(t, st, "지은", 60)
	ev, err := st.AddEvidence(context.Background(), NewEvidence{MemberID: m.ID, AxisKey: "blocked", SourceKind: "manual", ObservedAt: day(5),
		Mode: "did", Grade: "G1", Quote: "막히면 반나절 혼자 붙잡았다", NewHypothesis: &NewHypothesis{Statement: "막히면 반나절은 혼자 붙잡는다"}, NewHypothesisStance: "support"})
	if err != nil {
		t.Fatal(err)
	}
	return st, m, ev.Links[0].HypothesisID
}

func blockedAxis(t *testing.T, st *SQLiteStore, memberID string) AxisView {
	t.Helper()
	axes, err := st.MemberProfile(context.Background(), memberID)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range axes {
		if a.Key == "blocked" {
			return a
		}
	}
	t.Fatal("no blocked axis")
	return AxisView{}
}

func TestRetiredHypothesisLeavesConfidenceAndScenarios(t *testing.T) {
	st, m, hypID := retireSeed(t)
	ctx := context.Background()
	if a := blockedAxis(t, st, m.ID); a.Confidence != persona.Low || len(a.Hypotheses) != 1 || len(a.Retired) != 0 {
		t.Fatalf("before: %s hyps %d retired %d", a.Confidence, len(a.Hypotheses), len(a.Retired))
	}
	var inv *InvalidError
	if _, err := st.SetHypothesisRetired(ctx, m.ID, hypID, true, nil); !errors.As(err, &inv) {
		t.Fatalf("retire without reason: %v, want InvalidError", err)
	}
	reason := "역할이 바뀌어 더는 맞지 않음"
	h, err := st.SetHypothesisRetired(ctx, m.ID, hypID, true, &reason)
	if err != nil || h.Status != "retired" {
		t.Fatalf("retire %v %+v", err, h)
	}
	a := blockedAxis(t, st, m.ID)
	if a.Confidence != persona.Unknown || len(a.Hypotheses) != 0 || len(a.Retired) != 1 || a.Retired[0].RetireReason != reason {
		t.Fatalf("after retire: %s hyps %d retired %+v", a.Confidence, len(a.Hypotheses), a.Retired)
	}
	// 시나리오 선택 입력도 은퇴 가설을 보지 않는다: 축이 다시 '모름'.
	in, err := st.selectionInput(ctx, m.ID, persona.Purpose{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range in.Axes {
		if s.Key == "blocked" && s.Level != persona.Unknown {
			t.Fatalf("scenario input still sees the retired hypothesis: %s", s.Level)
		}
	}
	// 은퇴 가설에는 새 근거를 이을 수 없다.
	if _, err := st.AddEvidence(ctx, NewEvidence{MemberID: m.ID, AxisKey: "blocked", SourceKind: "manual", ObservedAt: day(1), Mode: "did", Grade: "G1",
		Quote: "또 혼자 붙잡았다", Links: []EvidenceLink{{HypothesisID: hypID, Stance: "support"}}}); !errors.As(err, &inv) {
		t.Fatalf("link to retired: %v", err)
	}
	if _, err := st.SetHypothesisRetired(ctx, m.ID, hypID, false, nil); err != nil {
		t.Fatal(err)
	}
	if a := blockedAxis(t, st, m.ID); a.Confidence != persona.Low || len(a.Retired) != 0 {
		t.Fatalf("after revive: %s retired %d", a.Confidence, len(a.Retired))
	}
	if _, err := st.SetHypothesisRetired(ctx, newMember(t, st, "민수", 10).ID, hypID, true, &reason); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other member's hypothesis: %v", err)
	}
}

func TestPrepScheduleAndNextMeeting(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 30)
	if res, err := st.SetPrepSchedule(ctx, m.ID, nil); err != nil || res.Prep != nil {
		t.Fatalf("clear without prep: %v %+v", err, res.Prep)
	}
	d := "2026-12-01T00:00:00.000Z"
	res, err := st.SetPrepSchedule(ctx, m.ID, &d)
	if err != nil || res.Prep == nil || res.Prep.ScheduledAt == nil || *res.Prep.ScheduledAt != d {
		t.Fatalf("set: %v %+v", err, res.Prep)
	}
	got, err := st.GetMember(ctx, m.ID)
	if err != nil || got.NextMeetingAt == nil || *got.NextMeetingAt != d {
		t.Fatalf("member next meeting: %v %v", err, got.NextMeetingAt)
	}
	// 다시 고르기는 같은 예정 면담을 쓰므로 예정일이 남는다.
	if res, err := st.ReselectPrep(ctx, m.ID, persona.Purpose{}); err != nil || res.Prep.ScheduledAt == nil {
		t.Fatalf("reselect keeps the day: %v %+v", err, res.Prep)
	}
	if res, err := st.SetPrepSchedule(ctx, m.ID, nil); err != nil || res.Prep.ScheduledAt != nil {
		t.Fatalf("clear: %v %+v", err, res.Prep)
	}
	list, err := st.ListMembers(ctx)
	if err != nil || list[0].NextMeetingAt != nil {
		t.Fatalf("list after clear: %v %+v", err, list)
	}
	if _, err := st.SetPrepSchedule(ctx, "nope", &d); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown member: %v", err)
	}
}

func TestPrinciplesAckKeepsFirstTime(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	if at, err := st.PrinciplesAck(ctx); err != nil || at != nil {
		t.Fatalf("fresh: %v %v", err, at)
	}
	first, err := st.AckPrinciples(ctx)
	if err != nil || first != formatTime(testNow) {
		t.Fatalf("ack: %v %q", err, first)
	}
	st.SetClock(func() time.Time { return testNow.AddDate(0, 0, 3) })
	if again, err := st.AckPrinciples(ctx); err != nil || again != first {
		t.Fatalf("second ack moved the time: %v %q", err, again)
	}
}

// 008 옮김: 008 전에 팀원을 등록하며 확인한 사람은 첫 실행 확인을 다시 하지 않는다.
func TestMigration008CarriesEarlierAck(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	before := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") && e.Name() < "008" {
			b, err := fs.ReadFile(migrations.Files, e.Name())
			if err != nil {
				t.Fatal(err)
			}
			before[e.Name()] = &fstest.MapFile{Data: b}
		}
	}
	if err := st.Migrate(ctx, before); err != nil {
		t.Fatal(err)
	}
	exec(t, st, `INSERT INTO members (id, display_name, principles_ack_at, created_at, updated_at) VALUES ('m1', '지은', ?, ?, ?)`, day(9), day(9), day(9))
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	if at, err := st.PrinciplesAck(ctx); err != nil || at == nil || *at != day(9) {
		t.Fatalf("carried ack: %v %v", err, at)
	}
}
