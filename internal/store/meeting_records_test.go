package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/forgen-team/chiron/migrations"
)

// A record continues the member's open planned meeting (stage 2 prep) instead of adding a row.
func TestCreateMeetingRecordContinuesThePlannedMeeting(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	m, err := st.CreateMember(ctx, NewMember{DisplayName: "지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO meetings (id, member_id, status, extraction_state, created_at, updated_at)
		VALUES ('plan1', ?, 'planned', 'none', '2026-11-24T00:00:00.000Z', '2026-11-24T00:00:00.000Z')`, m.ID); err != nil {
		t.Fatal(err)
	}
	rec, err := st.CreateMeetingRecord(ctx, m.ID, "2026-11-25T00:00:00.000Z", "기록")
	if err != nil || rec.ID != "plan1" || rec.Status != MeetingHeld || *rec.RawNote != "기록" || *rec.HeldAt != "2026-11-25T00:00:00.000Z" {
		t.Fatalf("continue planned: %v %+v", err, rec)
	}
	next, err := st.CreateMeetingRecord(ctx, m.ID, "2026-11-26T00:00:00.000Z", "다음")
	if err != nil || next.ID == "plan1" {
		t.Fatalf("no planned meeting left, want a new row: %v %+v", err, next)
	}
}
