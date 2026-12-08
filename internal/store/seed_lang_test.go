package store

import (
	"context"
	"regexp"
	"testing"

	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/migrations"
)

// The built-in axes and question bank follow CHIRON_LANG at each start; a
// label the user edited stays as written in both directions.
func TestSeedTextFollowsLanguage(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	read := func(q, id string) string {
		t.Helper()
		var v string
		if err := st.DB().QueryRow(q, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	axis := func(k string) string { return read(`SELECT label FROM axes WHERE key = ?`, k) }
	low := func(k string) string { return read(`SELECT scale_low FROM axes WHERE key = ?`, k) }
	bank := func(id string) string { return read(`SELECT text FROM scenarios WHERE id = ?`, id) }
	if axis("intake") != "일 받는 방식" || bank("bank-blocked-A3") != "막혔다는 걸 제가 어떻게 알 수 있을까요?" {
		t.Fatalf("Korean seed: %q %q", axis("intake"), bank("bank-blocked-A3"))
	}
	exec(t, st, `UPDATE axes SET label = '내가 바꾼 이름' WHERE key = 'channel'`)

	t.Setenv(i18n.EnvLang, "en")
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	if axis("intake") != "How they take on work" || low("st_energy") != "Running low" ||
		bank("bank-blocked-A3") != "How will I know when you're stuck?" || axis("channel") != "내가 바꾼 이름" {
		t.Fatalf("English: %q %q %q %q", axis("intake"), low("st_energy"), bank("bank-blocked-A3"), axis("channel"))
	}

	t.Setenv(i18n.EnvLang, "ko")
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	if axis("intake") != "일 받는 방식" || low("st_energy") != "지쳐 있음" || bank("bank-blocked-A3") != "막혔다는 걸 제가 어떻게 알 수 있을까요?" {
		t.Fatalf("back to Korean: %q %q %q", axis("intake"), low("st_energy"), bank("bank-blocked-A3"))
	}
}

// Every bank row of the migration has both languages.
func TestSeedBankCoversMigration(t *testing.T) {
	st := migrated(t)
	rows, err := st.DB().Query(`SELECT id, text FROM scenarios WHERE id LIKE 'bank-%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var id, text string
		if err := rows.Scan(&id, &text); err != nil {
			t.Fatal(err)
		}
		n++
		if seedBankText[id][0].text != text || seedBankText[id][1].text == "" {
			t.Errorf("%s: seed text %q, table %q", id, seedBankText[id][0].text, text)
		}
	}
	if n != len(seedBankText) || n != 72 {
		t.Fatalf("bank rows %d, seed text %d", n, len(seedBankText))
	}
}

// 질문 은행 72개는 한국어·영어 모두 감정·성격 꼬리표 없이(추출 검사기와 같은 기준). 한국어 원문은
// 020 마이그레이션이 시드 그대로인 행만 고친다(stress_signs-A1).
func TestBankTextHasNoEmotionLabel(t *testing.T) {
	for id, pair := range seedBankText {
		for lang, q := range map[string]seedQuestion{"ko": pair[0], "en": pair[1]} {
			if why := extract.AgentTextViolation(q.text); why != "" {
				t.Errorf("%s (%s) %s: %q", id, lang, why, q.text)
			}
		}
	}
}

// The English seed text (axes, question bank) uses "they" — no gendered
// pronouns, the same rule as English AI output and the example team.
func TestSeedEnglishTextHasNoGenderedPronouns(t *testing.T) {
	gendered := regexp.MustCompile(`(?i)\b(he|she|him|her|his|hers|himself|herself)\b`)
	check := func(where, s string) {
		if m := gendered.FindString(s); m != "" {
			t.Errorf("%s: %q in %q", where, m, s)
		}
	}
	for key, pair := range seedAxisText {
		a := pair[1]
		for _, s := range []string{a.label, a.description, a.scaleLow, a.scaleHigh} {
			check("axis "+key, s)
		}
	}
	for id, pair := range seedBankText {
		check("bank "+id, pair[1].text)
	}
}
