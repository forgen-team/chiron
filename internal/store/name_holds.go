package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/forgen-team/chiron/internal/pseudo"
)

// 이름 후보 보류 줄이기(설계 결정 19, 030).
// ① 슬랙 사람 목록의 실명·이름·표시명을 팀원 아닌 사람으로 사전에 자동으로 넣는다('슬랙에서 자동').
//    '이름이 아니에요' 예외와 사용자가 지운 표기는 넣지 않고, 팀원·사용자가 등록한 표기가 이긴다.
// ② 그래도 남은 모르는 이름 후보는 aisend 가 ⟦X1⟧ 로 가려 보내고, 그 낱말을 여기(masked_words)에 모은다.

// SyncSlackPseudonyms matches the dictionary to the Slack directory now
// (서버 시작 때 한 번; 수집은 SaveSlackPeople 의 마지막 조각에서 함께 맞춘다).
func (s *SQLiteStore) SyncSlackPseudonyms(ctx context.Context) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return syncSlackPseudonyms(ctx, tx, s) })
}

type slackPersonName struct{ id, name, display string }

func syncSlackPseudonyms(ctx context.Context, tx *sql.Tx, s *SQLiteStore) error {
	// 목록에서 빠졌거나 팀원이 된 사람의 자동 표기는 걷어 낸다(팀원은 팀원 토큰으로 바뀐다).
	if _, err := tx.ExecContext(ctx, `DELETE FROM pseudonym_entries WHERE slack_user_id IS NOT NULL AND (
		slack_user_id NOT IN (SELECT id FROM slack_people)
		OR slack_user_id IN (SELECT TRIM(slack_name) FROM members WHERE slack_name IS NOT NULL))`); err != nil {
		return fmt.Errorf("drop slack pseudonyms: %w", err)
	}
	people, err := slackPeopleNames(ctx, tx)
	if err != nil || len(people) == 0 {
		return err
	}
	taken, err := normSet(ctx, tx, `SELECT surface FROM pseudonym_entries`)
	if err != nil {
		return err
	}
	skips, err := normSet(ctx, tx, `SELECT surface FROM pseudonym_slack_skips`)
	if err != nil {
		return err
	}
	exceptions, err := loadExceptions(ctx, tx)
	if err != nil {
		return err
	}
	for _, x := range exceptions {
		skips[pseudo.NormKey(x.Word)] = true
	}
	tokens, err := slackTokens(ctx, tx)
	if err != nil {
		return err
	}
	for _, p := range people {
		for _, surface := range slackSurfaces(p) {
			key := pseudo.NormKey(surface)
			if taken[key] || skips[key] || pseudo.ValidateEntry(pseudo.Entry{Surface: surface, Token: "⟦P1⟧"}) != nil {
				continue
			}
			token := tokens[p.id]
			if token == "" {
				if token, err = nextToken(ctx, tx, "P"); err != nil {
					return err
				}
				tokens[p.id] = token
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO pseudonym_entries (id, kind, member_id, surface, token, auto, slack_user_id)
				VALUES (?, 'person', NULL, ?, ?, 1, ?)`, NewID(s.now()), surface, token, p.id); err != nil {
				return fmt.Errorf("insert slack pseudonym: %w", err)
			}
			taken[key] = true
		}
	}
	return nil
}

// slackSurfaces: the real name with its given name (AutoSurfaces), then the
// display name up to its first separator ("김가람 - FE" → "김가람").
// [추정] 영문은 대문자로 시작하고 소문자가 섞인 3자 이상 낱말만 넣는다 — 표시명의 팀·직무 약어(FE, DEV)는
// 보통 글의 낱말("made", "code") 속에서 붙은 표기로 잡혀 가림만 늘린다.
func slackSurfaces(p slackPersonName) []string {
	out := []string{}
	for _, name := range []string{p.name, displayHead(p.display)} {
		for _, x := range AutoSurfaces(name) {
			if nameLike(x) && !containsString(out, x) {
				out = append(out, x)
			}
		}
	}
	return out
}

func displayHead(d string) string {
	if i := strings.IndexAny(d, "-|/()[]·,@_"); i >= 0 {
		d = d[:i]
	}
	return strings.TrimSpace(d)
}

func nameLike(s string) bool {
	rs := []rune(s)
	if allHangul(rs) {
		return len(rs) >= 2
	}
	lower := false
	for _, r := range s {
		switch {
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r), r == ' ':
		default:
			return false
		}
	}
	return lower && len(rs) >= 3 && unicode.IsUpper(rs[0]) // 핸들(sky_park)·낱말이 아니라 대문자로 시작하는 이름
}

func slackPeopleNames(ctx context.Context, q queryer) ([]slackPersonName, error) {
	rows, err := q.QueryContext(ctx, `SELECT p.id, p.name, COALESCE(p.display_name, '') FROM slack_people p
		WHERE NOT EXISTS (SELECT 1 FROM members m WHERE TRIM(m.slack_name) = p.id) ORDER BY p.name, p.id`)
	if err != nil {
		return nil, fmt.Errorf("list slack people: %w", err)
	}
	defer rows.Close()
	var out []slackPersonName
	for rows.Next() {
		var p slackPersonName
		if err := rows.Scan(&p.id, &p.name, &p.display); err != nil {
			return nil, fmt.Errorf("scan slack person: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func slackTokens(ctx context.Context, q queryer) (map[string]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT slack_user_id, MIN(token) FROM pseudonym_entries WHERE slack_user_id IS NOT NULL GROUP BY slack_user_id`)
	if err != nil {
		return nil, fmt.Errorf("list slack tokens: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, token string
		if err := rows.Scan(&id, &token); err != nil {
			return nil, fmt.Errorf("scan slack token: %w", err)
		}
		out[id] = token
	}
	return out, rows.Err()
}

// normSet reads one text column into a set of comparison keys.
func normSet(ctx context.Context, q queryer, query string) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("read words: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			return nil, fmt.Errorf("scan word: %w", err)
		}
		out[pseudo.NormKey(w)] = true
	}
	return out, rows.Err()
}

// yieldSlackSurface removes a '슬랙에서 자동' entry with this spelling so a
// member's or the owner's own registration takes it (no skip is kept: the
// spelling stays covered by the new entry).
func yieldSlackSurface(ctx context.Context, tx *sql.Tx, surface string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM pseudonym_entries WHERE surface = ? AND slack_user_id IS NOT NULL`, surface); err != nil {
		return fmt.Errorf("yield slack pseudonym: %w", err)
	}
	return nil
}

// MaskedWord is one word a call masked (⟦X1⟧) because it was not in the dictionary.
type MaskedWord struct {
	Word    string `json:"word"`
	Times   int    `json:"seen"`
	FirstAt string `json:"firstAt"`
	LastAt  string `json:"lastAt"`
}

// RecordMaskedWords counts the masked words of one call (aisend.MaskedWordLog).
// Words already registered or excepted since are not kept.
func (s *SQLiteStore) RecordMaskedWords(ctx context.Context, words []string) error {
	now := formatTime(s.now())
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for _, w := range words {
			if w = strings.TrimSpace(w); w == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO masked_words (word, times, first_at, last_at) VALUES (?, 1, ?, ?)
				ON CONFLICT (word) DO UPDATE SET times = times + 1, last_at = excluded.last_at`, w, now, now); err != nil {
				return fmt.Errorf("record masked word: %w", err)
			}
		}
		return nil
	})
}

// ListMaskedWords is the 가린 낱말 list, most recent first.
func (s *SQLiteStore) ListMaskedWords(ctx context.Context) ([]MaskedWord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT word, times, first_at, last_at FROM masked_words ORDER BY last_at DESC, word`)
	if err != nil {
		return nil, fmt.Errorf("list masked words: %w", err)
	}
	defer rows.Close()
	out := []MaskedWord{}
	for rows.Next() {
		var m MaskedWord
		if err := rows.Scan(&m.Word, &m.Times, &m.FirstAt, &m.LastAt); err != nil {
			return nil, fmt.Errorf("scan masked word: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// DeleteMaskedWord takes a word off the list (등록했거나 예외로 돌렸거나, 그냥 치움).
func (s *SQLiteStore) DeleteMaskedWord(ctx context.Context, word string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM masked_words WHERE word = ?`, word)
	if err != nil {
		return fmt.Errorf("delete masked word: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

// dropMaskedWord removes a word that was just registered or excepted (same comparison key).
func dropMaskedWord(ctx context.Context, tx *sql.Tx, word string) error {
	rows, err := tx.QueryContext(ctx, `SELECT word FROM masked_words`)
	if err != nil {
		return fmt.Errorf("list masked words: %w", err)
	}
	key, gone := pseudo.NormKey(word), []string{}
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			rows.Close()
			return fmt.Errorf("scan masked word: %w", err)
		}
		if pseudo.NormKey(w) == key {
			gone = append(gone, w)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("list masked words: %w", err)
	}
	for _, w := range gone {
		if _, err := tx.ExecContext(ctx, `DELETE FROM masked_words WHERE word = ?`, w); err != nil {
			return fmt.Errorf("drop masked word: %w", err)
		}
	}
	return nil
}
