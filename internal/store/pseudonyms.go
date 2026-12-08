package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/pseudo"
)

// PseudonymEntry is one pseudonym_entries row.
type PseudonymEntry struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	MemberID   *string `json:"memberId"`
	MemberName *string `json:"memberName"`
	Surface    string  `json:"surface"`
	Token      string  `json:"token"`
	Auto       bool    `json:"auto"`
	// Slack: '슬랙에서 자동' — made from the Slack directory (030). Deleting it keeps it out of later syncs.
	Slack bool `json:"slack"`
}

// NewPseudonym is a dictionary entry the owner registers (사용자 등록).
// Token reuses an existing token (another spelling of the same person or
// org); MemberID uses that member's token; Self is the owner's own name (⟦ME⟧).
type NewPseudonym struct {
	Kind     string
	Surface  string
	MemberID *string
	Token    *string
	Self     bool
}

// PseudonymException is one "이름이 아니에요" word.
type PseudonymException struct {
	ID        string `json:"id"`
	Word      string `json:"word"`
	CreatedAt string `json:"createdAt"`
}

// tokenPrefix is the token letters per entry kind (⟦ORG1⟧, ⟦TEAM1⟧, ⟦PRJ1⟧, ⟦CUS1⟧ …).
// [추정] 지명·기타는 문서에 예가 없어 PLC·ETC 로 정했다.
var tokenPrefix = map[string]string{
	"person": "P", "org": "ORG", "team": "TEAM", "project": "PRJ", "customer": "CUS", "place": "PLC", "other": "ETC",
}

// SelfToken is the owner's own name.
const SelfToken = "⟦ME⟧"

var tokenNumberRe = regexp.MustCompile(`^⟦([A-Z]+)([0-9]+)⟧$`)

// SyncMemberPseudonyms gives every member a fixed ⟦Pn⟧ token (numbered in
// registration order) and the automatic surfaces of their current display
// name (팀원 등록 시 자동 생성). Renaming keeps the old surfaces, so text
// written under the old name stays covered.
func (s *SQLiteStore) SyncMemberPseudonyms(ctx context.Context) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return syncMemberPseudonyms(ctx, tx, s) })
}

func syncMemberPseudonyms(ctx context.Context, tx *sql.Tx, s *SQLiteStore) error {
	rows, err := tx.QueryContext(ctx, `SELECT m.id, m.display_name,
		(SELECT token FROM pseudonym_entries p WHERE p.member_id = m.id ORDER BY p.id LIMIT 1)
		FROM members m ORDER BY m.created_at, m.id`)
	if err != nil {
		return fmt.Errorf("list members for pseudonyms: %w", err)
	}
	type row struct {
		id, name string
		token    sql.NullString
	}
	var members []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.name, &r.token); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan member: %w", err)
		}
		members = append(members, r)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("list members for pseudonyms: %w", err)
	}
	for _, m := range members {
		token := m.token.String
		if !m.token.Valid {
			if token, err = nextToken(ctx, tx, "P"); err != nil {
				return err
			}
		}
		for _, surface := range AutoSurfaces(m.name) {
			if err := insertAutoSurface(ctx, tx, s, m.id, surface, token); err != nil {
				return err
			}
		}
	}
	return nil
}

func insertAutoSurface(ctx context.Context, tx *sql.Tx, s *SQLiteStore, memberID, surface, token string) error {
	if pseudo.ValidateEntry(pseudo.Entry{Surface: surface, Token: token}) != nil {
		return nil // too short to be a safe surface (한 글자); the leak check still sees the full name
	}
	if err := yieldSlackSurface(ctx, tx, surface); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO pseudonym_entries (id, kind, member_id, surface, token, auto)
		VALUES (?, 'person', ?, ?, ?, 1)`, NewID(s.now()), memberID, surface, token)
	if err != nil {
		return fmt.Errorf("insert pseudonym: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		var owner sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT member_id FROM pseudonym_entries WHERE surface = ?`, surface).Scan(&owner); err != nil {
			return fmt.Errorf("check pseudonym owner: %w", err)
		}
		if owner.String != memberID {
			// [추정] 같은 표기를 쓰는 다른 사람(동명이인)이 이미 있으면 그쪽 토큰으로 바뀐다 — 새지는 않고
			// 사람이 섞일 수 있어 기록만 남긴다. 사용자는 가명 사전에서 다른 표기(성+이름 등)를 더한다.
			log.Printf("pseudonym: surface already registered to another entry (member %s)", memberID)
		}
	}
	return nil
}

// AutoSurfaces are the spellings registered for a display name: the name as
// written, and for a Korean full name the given name without the surname
// ("display_name, 성 빼고 이름"); for a Latin name each word.
// [추정] 한글 3~4자 이름은 앞 1자를 성으로 본다(복성 남궁·제갈 등은 사용자가 따로 더한다).
// 영문 표기·별칭·이니셜은 사람이 사전 화면에서 더한다(자동으로 지어내지 않음).
func AutoSurfaces(displayName string) []string {
	name := strings.TrimSpace(displayName)
	if name == "" {
		return nil
	}
	out := []string{name}
	runes := []rune(name)
	if allHangul(runes) && (len(runes) == 3 || len(runes) == 4) {
		out = append(out, string(runes[1:]))
	}
	if words := strings.Fields(name); len(words) > 1 {
		for _, w := range words {
			if len([]rune(w)) >= 2 {
				out = append(out, w)
			}
		}
	}
	return out
}

func allHangul(rs []rune) bool {
	for _, r := range rs {
		if !unicode.Is(unicode.Hangul, r) {
			return false
		}
	}
	return len(rs) > 0
}

// nextToken allocates ⟦<prefix>n⟧ with n one above the highest in use.
func nextToken(ctx context.Context, q queryer, prefix string) (string, error) {
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT token FROM pseudonym_entries`)
	if err != nil {
		return "", fmt.Errorf("list tokens: %w", err)
	}
	defer rows.Close()
	highest := 0
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return "", fmt.Errorf("scan token: %w", err)
		}
		if m := tokenNumberRe.FindStringSubmatch(t); m != nil && m[1] == prefix {
			if n, err := strconv.Atoi(m[2]); err == nil && n > highest {
				highest = n
			}
		}
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("list tokens: %w", err)
	}
	return fmt.Sprintf("⟦%s%d⟧", prefix, highest+1), nil
}

// ListPseudonyms returns the dictionary (members' entries first, by token).
func (s *SQLiteStore) ListPseudonyms(ctx context.Context) ([]PseudonymEntry, error) {
	if err := s.SyncMemberPseudonyms(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT p.id, p.kind, p.member_id, m.display_name, p.surface, p.token, p.auto, p.slack_user_id IS NOT NULL
		FROM pseudonym_entries p LEFT JOIN members m ON m.id = p.member_id
		ORDER BY p.member_id IS NULL, p.token, p.id`)
	if err != nil {
		return nil, fmt.Errorf("list pseudonyms: %w", err)
	}
	defer rows.Close()
	out := []PseudonymEntry{}
	for rows.Next() {
		var e PseudonymEntry
		if err := rows.Scan(&e.ID, &e.Kind, &e.MemberID, &e.MemberName, &e.Surface, &e.Token, &e.Auto, &e.Slack); err != nil {
			return nil, fmt.Errorf("scan pseudonym: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AddPseudonym registers a surface. The token comes from the member, an
// existing token, ⟦ME⟧, or a new number for the kind. A surface the same
// member already has (e.g. the given name made from their display name) is
// not an error: the existing entry is returned. A surface another member
// uses is refused by name .
func (s *SQLiteStore) AddPseudonym(ctx context.Context, in NewPseudonym) (PseudonymEntry, error) {
	prefix, ok := tokenPrefix[in.Kind]
	if !ok {
		return PseudonymEntry{}, invalid("pseudonym.unknown_kind", i18n.P("kind", in.Kind))
	}
	var id string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := syncMemberPseudonyms(ctx, tx, s); err != nil {
			return err
		}
		token, err := s.tokenFor(ctx, tx, in, prefix)
		if err != nil {
			return err
		}
		if err := pseudo.ValidateEntry(pseudo.Entry{Surface: in.Surface, Token: token}); err != nil {
			return invalid("pseudonym.bad_surface")
		}
		if id, err = insertSurface(ctx, tx, s, in.Kind, in.MemberID, in.Surface, token); err != nil {
			return err
		}
		return dropMaskedWord(ctx, tx, in.Surface) // 가린 낱말에서 등록했으면 목록에서 뺀다
	})
	if err != nil {
		return PseudonymEntry{}, err
	}
	return s.getPseudonym(ctx, id)
}

// insertSurface adds a user-registered surface (auto = 0) and returns its id.
// A surface already registered to the same member is returned as is (no
// error, nothing added); one registered to another member or to the
// dictionary is an InvalidError.
func insertSurface(ctx context.Context, tx *sql.Tx, s *SQLiteStore, kind string, memberID *string, surface, token string) (string, error) {
	if err := yieldSlackSurface(ctx, tx, surface); err != nil { // 사용자가 직접 등록한 표기가 '슬랙에서 자동'보다 먼저
		return "", err
	}
	var existingID string
	var owner, ownerName sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT p.id, p.member_id, m.display_name FROM pseudonym_entries p
		LEFT JOIN members m ON m.id = p.member_id WHERE p.surface = ?`, surface).Scan(&existingID, &owner, &ownerName)
	switch {
	case err == nil:
		if memberID != nil && owner.Valid && owner.String == *memberID {
			return existingID, nil
		}
		if ownerName.Valid {
			return "", invalid("pseudonym.used_by_member", i18n.P("member", ownerName.String), i18n.P("surface", surface))
		}
		return "", invalid("pseudonym.duplicate", i18n.P("surface", surface))
	case !errors.Is(err, sql.ErrNoRows):
		return "", fmt.Errorf("check pseudonym surface: %w", err)
	}
	id := NewID(s.now())
	_, err = tx.ExecContext(ctx, `INSERT INTO pseudonym_entries (id, kind, member_id, surface, token, auto) VALUES (?, ?, ?, ?, ?, 0)`,
		id, kind, memberID, surface, token)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return "", invalid("pseudonym.duplicate", i18n.P("surface", surface))
	}
	if err != nil {
		return "", fmt.Errorf("insert pseudonym: %w", err)
	}
	return id, nil
}

// addMemberAliases registers the given spellings for a member inside the
// caller's transaction (팀원 만들 때 부르는 이름·슬랙 표시명). The automatic
// surfaces of the display name are made first, so an alias equal to one of
// them (성 뗀 이름) is skipped without an error; a spelling another member
// uses fails the whole transaction.
func addMemberAliases(ctx context.Context, tx *sql.Tx, s *SQLiteStore, memberID string, aliases []string) error {
	wanted := []string{}
	for _, a := range aliases {
		if a = strings.TrimSpace(a); a != "" && !containsString(wanted, a) {
			wanted = append(wanted, a)
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	if err := syncMemberPseudonyms(ctx, tx, s); err != nil {
		return err
	}
	token, err := memberToken(ctx, tx, memberID)
	if err != nil {
		return err
	}
	for _, surface := range wanted {
		if err := pseudo.ValidateEntry(pseudo.Entry{Surface: surface, Token: token}); err != nil {
			return invalid("pseudonym.bad_alias", i18n.P("surface", surface))
		}
		if _, err := insertSurface(ctx, tx, s, "person", &memberID, surface, token); err != nil {
			return err
		}
	}
	return nil
}

// memberToken is the member's ⟦Pn⟧: the one their entries carry, or a new
// number when none was kept (every automatic surface belongs to someone else).
func memberToken(ctx context.Context, tx *sql.Tx, memberID string) (string, error) {
	var token string
	err := tx.QueryRowContext(ctx, `SELECT token FROM pseudonym_entries WHERE member_id = ? ORDER BY id LIMIT 1`, memberID).Scan(&token)
	if errors.Is(err, sql.ErrNoRows) {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM members WHERE id = ?`, memberID).Scan(&exists); err != nil {
			return "", fmt.Errorf("check member: %w", err)
		}
		if exists == 0 {
			return "", ErrNotFound
		}
		return nextToken(ctx, tx, "P")
	}
	return token, err
}

func (s *SQLiteStore) tokenFor(ctx context.Context, tx *sql.Tx, in NewPseudonym, prefix string) (string, error) {
	switch {
	case in.Self:
		return SelfToken, nil
	case in.MemberID != nil:
		return memberToken(ctx, tx, *in.MemberID)
	case in.Token != nil:
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pseudonym_entries WHERE token = ?`, *in.Token).Scan(&n); err != nil {
			return "", fmt.Errorf("check token: %w", err)
		}
		if n == 0 {
			return "", invalid("pseudonym.unknown_token", i18n.P("token", *in.Token))
		}
		return *in.Token, nil
	}
	return nextToken(ctx, tx, prefix)
}

func (s *SQLiteStore) getPseudonym(ctx context.Context, id string) (PseudonymEntry, error) {
	var e PseudonymEntry
	err := s.db.QueryRowContext(ctx, `SELECT p.id, p.kind, p.member_id, m.display_name, p.surface, p.token, p.auto, p.slack_user_id IS NOT NULL
		FROM pseudonym_entries p LEFT JOIN members m ON m.id = p.member_id WHERE p.id = ?`, id).
		Scan(&e.ID, &e.Kind, &e.MemberID, &e.MemberName, &e.Surface, &e.Token, &e.Auto, &e.Slack)
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	return e, err
}

// DeletePseudonym removes an entry. The automatic surfaces of a member's
// current name come back on the next sync, so they cannot be deleted.
func (s *SQLiteStore) DeletePseudonym(ctx context.Context, id string) error {
	e, err := s.getPseudonym(ctx, id)
	if err != nil {
		return err
	}
	if e.MemberID != nil && e.MemberName != nil && containsString(AutoSurfaces(*e.MemberName), e.Surface) {
		return invalid("pseudonym.auto_entry")
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM pseudonym_entries WHERE id = ?`, id); err != nil {
			return fmt.Errorf("delete pseudonym: %w", err)
		}
		if !e.Slack {
			return nil
		}
		// 지운 '슬랙에서 자동' 표기는 다음 수집 때 다시 넣지 않는다.
		_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO pseudonym_slack_skips (surface, created_at) VALUES (?, ?)`, e.Surface, formatTime(s.now()))
		if err != nil {
			return fmt.Errorf("keep slack pseudonym out: %w", err)
		}
		return nil
	})
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// exceptionsKey is the settings row holding the "이름이 아니에요" words (JSON array).
const exceptionsKey = "pseudonym_exceptions"

func loadExceptions(ctx context.Context, q queryer) ([]PseudonymException, error) {
	var raw string
	err := q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, exceptionsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return []PseudonymException{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load exceptions: %w", err)
	}
	out := []PseudonymException{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("decode exceptions: %w", err)
	}
	return out, nil
}

func saveExceptions(ctx context.Context, q queryer, list []PseudonymException) error {
	sort.Slice(list, func(i, j int) bool { return list[i].Word < list[j].Word })
	b, err := json.Marshal(list)
	if err != nil {
		return fmt.Errorf("encode exceptions: %w", err)
	}
	if _, err := q.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, exceptionsKey, string(b)); err != nil {
		return fmt.Errorf("save exceptions: %w", err)
	}
	return nil
}

// ListPseudonymExceptions returns the "이름이 아니에요" words.
func (s *SQLiteStore) ListPseudonymExceptions(ctx context.Context) ([]PseudonymException, error) {
	return loadExceptions(ctx, s.db)
}

// AddPseudonymException stores a word that is not a name (idempotent).
func (s *SQLiteStore) AddPseudonymException(ctx context.Context, word string) (PseudonymException, error) {
	var e PseudonymException
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		list, err := loadExceptions(ctx, tx)
		if err != nil {
			return err
		}
		for _, x := range list {
			if x.Word == word {
				e = x
				return nil
			}
		}
		now := s.now()
		e = PseudonymException{ID: NewID(now), Word: word, CreatedAt: formatTime(now)}
		if err := saveExceptions(ctx, tx, append(list, e)); err != nil {
			return err
		}
		// 이름이 아닌 낱말: '슬랙에서 자동'으로 들어온 같은 표기와 가린 낱말 목록에서도 뺀다.
		if _, err := tx.ExecContext(ctx, `DELETE FROM pseudonym_entries WHERE surface = ? AND slack_user_id IS NOT NULL`, word); err != nil {
			return fmt.Errorf("drop slack pseudonym: %w", err)
		}
		return dropMaskedWord(ctx, tx, word)
	})
	return e, err
}

func (s *SQLiteStore) DeletePseudonymException(ctx context.Context, id string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		list, err := loadExceptions(ctx, tx)
		if err != nil {
			return err
		}
		kept := list[:0]
		for _, x := range list {
			if x.ID != id {
				kept = append(kept, x)
			}
		}
		if len(kept) == len(list) {
			return ErrNotFound
		}
		return saveExceptions(ctx, tx, kept)
	})
}

// PseudonymDict is the dictionary every outbound call uses. Member tokens are
// restored to the member's display name, other tokens to their first surface.
func (s *SQLiteStore) PseudonymDict(ctx context.Context) (pseudo.Dict, error) {
	entries, err := s.ListPseudonyms(ctx)
	if err != nil {
		return pseudo.Dict{}, err
	}
	d := pseudo.Dict{Entries: make([]pseudo.Entry, 0, len(entries))}
	for _, e := range entries {
		pe := pseudo.Entry{Kind: pseudo.Kind(e.Kind), Surface: e.Surface, Token: e.Token, Directory: e.Slack}
		if e.MemberID != nil {
			pe.MemberID = *e.MemberID
			pe.Display = deref(e.MemberName)
		}
		d.Entries = append(d.Entries, pe)
	}
	exceptions, err := s.ListPseudonymExceptions(ctx)
	if err != nil {
		return pseudo.Dict{}, err
	}
	for _, x := range exceptions {
		d.Exceptions = append(d.Exceptions, x.Word)
	}
	return d, nil
}

// MemberToken is the member's fixed ⟦Pn⟧ token.
func (s *SQLiteStore) MemberToken(ctx context.Context, memberID string) (string, error) {
	if err := s.SyncMemberPseudonyms(ctx); err != nil {
		return "", err
	}
	var token string
	err := s.db.QueryRowContext(ctx, `SELECT token FROM pseudonym_entries WHERE member_id = ? ORDER BY id LIMIT 1`, memberID).Scan(&token)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return token, err
}
