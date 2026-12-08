package store

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/migrations"
)

const (
	a1Old = "일하면서 기분이 상하거나 짜증이 나는 건 어떤 때예요?"
	a1New = "일하면서 유난히 신경이 쓰이는 건 어떤 때예요?"
)

// 020: stress_signs-A1 한국어 원문은 시드 그대로인 행만 새 문장이 된다. 사용자가 고친 질문은 그대로,
// 영어로 바뀌어 있던 행은 한국어로 돌아올 때 새 문장이 된다.
func TestStressSignsA1Migration(t *testing.T) {
	ctx := context.Background()
	before := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() < "020" {
			b, _ := fs.ReadFile(migrations.Files, e.Name())
			before[e.Name()] = &fstest.MapFile{Data: b}
		}
	}
	text := func(st *SQLiteStore) string {
		t.Helper()
		var v string
		if err := st.DB().QueryRow(`SELECT text FROM scenarios WHERE id = 'bank-stress_signs-A1'`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := []struct {
		name, langBefore, edit, want string
	}{
		{name: "seed text", langBefore: "ko", want: a1New},
		{name: "edited by the user", langBefore: "ko", edit: "내가 고친 질문", want: "내가 고친 질문"},
		{name: "English before", langBefore: "en", want: a1New},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, _ := open(t)
			t.Setenv(i18n.EnvLang, c.langBefore)
			if err := st.Migrate(ctx, before); err != nil {
				t.Fatal(err)
			}
			if c.langBefore == "ko" && text(st) != a1Old {
				t.Fatalf("before 020: %q", text(st))
			}
			if c.edit != "" {
				exec(t, st, `UPDATE scenarios SET text = ? WHERE id = 'bank-stress_signs-A1'`, c.edit)
			}
			t.Setenv(i18n.EnvLang, "ko")
			if err := st.Migrate(ctx, migrations.Files); err != nil {
				t.Fatal(err)
			}
			if got := text(st); got != c.want {
				t.Fatalf("after 020: %q, want %q", got, c.want)
			}
		})
	}
}
