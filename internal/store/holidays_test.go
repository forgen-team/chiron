package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/forgen-team/chiron/migrations"
)

func TestHolidaysAddRenameDelete(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	if hs, err := st.Holidays(ctx); err != nil || len(hs) != 0 {
		t.Fatalf("empty list: %v %v", hs, err)
	}
	for _, h := range []Holiday{{Date: "2026-12-25", Name: "성탄절"}, {Date: "2026-12-01"}, {Date: "2026-12-25", Name: " 크리스마스 "}} {
		if _, err := st.AddHoliday(ctx, h); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.Holidays(ctx)
	want := []Holiday{{Date: "2026-12-01"}, {Date: "2026-12-25", Name: "크리스마스"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("date order, same date renames: %+v %v", got, err)
	}
	var inv *InvalidError
	if _, err := st.AddHoliday(ctx, Holiday{Date: "12/25"}); !errors.As(err, &inv) {
		t.Fatalf("bad date: %v", err)
	}
	if got, err = st.DeleteHoliday(ctx, "2026-12-01"); err != nil || len(got) != 1 {
		t.Fatalf("delete: %+v %v", got, err)
	}
	if _, err := st.DeleteHoliday(ctx, "2026-12-01"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}
