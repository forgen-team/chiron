package store

import (
	"context"
	"errors"
	"testing"

	"github.com/forgen-team/chiron/internal/persona"
)

func TestQuestionBankSeed(t *testing.T) {
	st := migrated(t)
	bank, err := st.ListBank(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, sc := range bank {
		if !sc.Enabled || sc.MemberID != nil || sc.Source == "" || sc.Text == "" {
			t.Errorf("seed row %+v", sc)
		}
		counts[sc.AxisKey+"/"+sc.Kind]++
	}
	// 성향 6축 × 4종 × 3개 = 72
	if len(bank) != 72 || len(counts) != 24 {
		t.Fatalf("bank %d rows, %d (axis, kind) groups", len(bank), len(counts))
	}
	for k, n := range counts {
		if n != 3 {
			t.Errorf("%s has %d", k, n)
		}
	}
}

func memberForPrep(t *testing.T, st *SQLiteStore) string {
	t.Helper()
	m, err := st.CreateMember(context.Background(), NewMember{DisplayName: "하늘", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil {
		t.Fatal(err)
	}
	return m.ID
}

// holdPlanned turns the planned prep into a held meeting with every item asked
// (stage 3 does this from the meeting record screen).
func holdPlanned(t *testing.T, st *SQLiteStore, memberID string, daysAgo int, outcome string) {
	t.Helper()
	ctx := context.Background()
	id, err := plannedMeeting(ctx, st.DB(), memberID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE meetings SET status = 'held', held_at = ? WHERE id = ?`, day(daysAgo), id); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE meeting_items SET outcome = ? WHERE meeting_id = ?`, outcome, id); err != nil {
		t.Fatal(err)
	}
}

func scenarioIDs(items []PrepItem) map[string]bool {
	out := map[string]bool{}
	for _, it := range items {
		out[it.ScenarioID] = true
	}
	return out
}

func TestPrepHistoryCooldownAndContext(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	id := memberForPrep(t, st)
	first, err := st.ReselectPrep(ctx, id, persona.Purpose{})
	if err != nil || first.Prep == nil || len(first.Prep.Questions) != 3 {
		t.Fatalf("first %v %+v", err, first)
	}
	if first.Context.LastMeetingAt != nil || first.Context.Settled {
		t.Fatalf("context %+v", first.Context)
	}
	holdPlanned(t, st, id, 3, string(persona.OutcomeAsked))

	// 면담이 끝나면 새 준비: 90일 안에 물은 항목은 다시 나오지 않고, 직전 면담 날짜가 보인다.
	if got, err := st.GetPrep(ctx, id); err != nil || got.Prep != nil || got.Context.LastMeetingAt == nil || *got.Context.LastMeetingAt != day(3) {
		t.Fatalf("after held %v %+v", err, got)
	}
	second, err := st.ReselectPrep(ctx, id, persona.Purpose{})
	if err != nil {
		t.Fatal(err)
	}
	asked := scenarioIDs(first.Prep.Questions)
	for _, q := range second.Prep.Questions {
		if asked[q.ScenarioID] {
			t.Errorf("asked 3 days ago, picked again: %s", q.ScenarioID)
		}
	}
	if second.Prep.MeetingID == first.Prep.MeetingID {
		t.Fatal("a held meeting must not be reused as the prep")
	}
}

func TestPrepTurnedOffItemsAreNotPicked(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	id := memberForPrep(t, st)
	for _, sid := range []string{"bank-intake-A1", "bank-intake-A2", "bank-intake-A3"} {
		if _, err := st.SetScenarioEnabled(ctx, sid, false); err != nil {
			t.Fatal(err)
		}
	}
	res, err := st.ReselectPrep(ctx, id, persona.Purpose{})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range res.Prep.Questions {
		if q.AxisKey == "intake" && q.Kind == string(persona.KindPref) {
			t.Fatalf("turned-off A item picked: %+v", q)
		}
	}
	if _, err := st.AddPrepItem(ctx, id, PrepAdd{ScenarioID: "bank-intake-A1"}); err == nil {
		t.Fatal("a turned-off item cannot be added by hand either")
	}
	var inv *InvalidError
	if _, err := st.AddPrepItem(ctx, id, PrepAdd{New: &NewScenario{AxisKey: "st_energy", Kind: "A_pref", Text: "요즘 힘은?"}}); !errors.As(err, &inv) {
		t.Fatalf("state axis question: %v", err)
	}
}

// 빼기의 되돌리기: 같은 자리·이유·고른 사람으로 돌아오고, 이미 적은 결과·답 요지도 남는다.
func TestPrepRestoreRemovedItemInSameSlot(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	id := memberForPrep(t, st)
	first, err := st.ReselectPrep(ctx, id, persona.Purpose{})
	if err != nil {
		t.Fatal(err)
	}
	target := first.Prep.Questions[0]
	asked, note0 := "asked", "선호는 문서"
	meetingID, err := plannedMeeting(ctx, st.DB(), id)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateMeetingItem(ctx, meetingID, target.ScenarioID, ItemPatch{Outcome: &asked, AnswerNote: &note0}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RemovePrepItem(ctx, id, target.ScenarioID); err != nil {
		t.Fatal(err)
	}
	res, err := st.AddPrepItem(ctx, id, PrepAdd{ScenarioID: target.ScenarioID, Restore: &PrepItemState{
		Position: target.Position, Reason: target.Reason, PickedBy: target.PickedBy, Outcome: "asked", AnswerNote: "선호는 문서",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Prep.Questions[0]; got.ScenarioID != target.ScenarioID || got.Position != target.Position || got.Reason != target.Reason || got.PickedBy != target.PickedBy {
		t.Fatalf("restored %+v, was %+v", got, target)
	}
	var outcome, note string
	if err := st.DB().QueryRow(`SELECT outcome, answer_note FROM meeting_items WHERE meeting_id = ? AND scenario_id = ?`, meetingID, target.ScenarioID).Scan(&outcome, &note); err != nil || outcome != "asked" || note != "선호는 문서" {
		t.Fatalf("outcome %q note %q err %v", outcome, note, err)
	}
	// 잘못된 값은 거절한다.
	var inv *InvalidError
	for _, r := range []PrepItemState{{Position: 0, Reason: "x", PickedBy: "user"}, {Position: 1, Reason: "x", PickedBy: "bot"}, {Position: 1, Reason: " ", PickedBy: "user"}, {Position: 1, Reason: "x", PickedBy: "user", Outcome: "zzz"}} {
		if _, err := st.AddPrepItem(ctx, id, PrepAdd{ScenarioID: "bank-channel-A2", Restore: &r}); !errors.As(err, &inv) {
			t.Fatalf("%+v: %v", r, err)
		}
	}
}
