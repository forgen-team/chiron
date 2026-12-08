package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
)

// purgeMember is 팀원 삭제: ON DELETE CASCADE removes every
// row about the member; on top of that it removes the send records and
// dictionary entries that carry the member's pseudonym token (also records
// without member_id, e.g. another spelling registered by token), tuning_log
// lines naming the member and the O6 notice setting. Then the file is
// compacted so deleted text does not linger in free pages or the WAL.
func (s *SQLiteStore) purgeMember(ctx context.Context, id string) error {
	// Overwrite deleted content with zeros on this connection (MaxOpenConns 1).
	if _, err := s.db.ExecContext(ctx, `PRAGMA secure_delete = ON`); err != nil {
		return fmt.Errorf("secure delete: %w", err)
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := memberExists(ctx, tx, id); err != nil {
			return err
		}
		marks, err := memberMarks(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := deleteMarked(ctx, tx, id, marks); err != nil {
			return err
		}
		if err := s.dropArchivedLater(ctx, tx, id); err != nil {
			return err
		}
		if err := purgeSlackPerson(ctx, tx, id); err != nil {
			return err
		}
		// CX(016): 그 팀원의 GitHub 로그인이 PR 작성자로 남지 않게 지운다(PR·기능·피드백은 팀 것이라 남는다).
		if _, err := tx.ExecContext(ctx, `DELETE FROM cx_pr_authors WHERE login = (SELECT github_login FROM members WHERE id = ?)`, id); err != nil {
			return fmt.Errorf("delete cx pr authors: %w", err)
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM members WHERE id = ?`, id)
		return wrapErr("delete member", err)
	})
	if err != nil {
		return err
	}
	return s.compact(ctx)
}

// marks are the strings that identify a member: id, tokens, the
// display name and every registered spelling.
type marks struct {
	tokens []string
	texts  []string
}

func memberMarks(ctx context.Context, tx *sql.Tx, id string) (marks, error) {
	var m marks
	var name string
	if err := tx.QueryRowContext(ctx, `SELECT display_name FROM members WHERE id = ?`, id).Scan(&name); err != nil {
		return m, fmt.Errorf("member name: %w", err)
	}
	m.texts = append(m.texts, id, name)
	rows, err := tx.QueryContext(ctx, `SELECT surface, token FROM pseudonym_entries
		WHERE token IN (SELECT token FROM pseudonym_entries WHERE member_id = ?)`, id)
	if err != nil {
		return m, fmt.Errorf("member pseudonyms: %w", err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var surface, token string
		if err := rows.Scan(&surface, &token); err != nil {
			return m, fmt.Errorf("scan pseudonym: %w", err)
		}
		m.texts = append(m.texts, surface)
		if !seen[token] {
			seen[token] = true
			m.tokens = append(m.tokens, token)
		}
	}
	return m, rows.Err()
}

func deleteMarked(ctx context.Context, tx *sql.Tx, id string, m marks) error {
	for _, t := range m.tokens {
		if _, err := tx.ExecContext(ctx, `DELETE FROM ai_calls WHERE member_id = ? OR instr(sent_text, ?) > 0
			OR instr(COALESCE(response_text, ''), ?) > 0 OR instr(leak_check, ?) > 0`, id, t, t, t); err != nil {
			return fmt.Errorf("delete ai calls: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM pseudonym_entries WHERE token = ?`, t); err != nil {
			return fmt.Errorf("delete pseudonyms: %w", err)
		}
	}
	for _, v := range m.texts {
		if strings.TrimSpace(v) == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM tuning_log WHERE instr(target, ?) > 0 OR instr(COALESCE(before, ''), ?) > 0
			OR instr(COALESCE(after, ''), ?) > 0 OR instr(COALESCE(reason, ''), ?) > 0`, v, v, v, v); err != nil {
			return fmt.Errorf("delete tuning log: %w", err)
		}
	}
	return nil
}

func (s *SQLiteStore) dropArchivedLater(ctx context.Context, tx *sql.Tx, id string) error {
	later, err := s.archivedLater(ctx, tx)
	if err != nil {
		return err
	}
	if _, ok := later[id]; !ok {
		return nil
	}
	delete(later, id)
	b, err := json.Marshal(later)
	if err != nil {
		return fmt.Errorf("setting %s: %w", settingArchivedLater, err)
	}
	return putSetting(ctx, tx, settingArchivedLater, string(b))
}

// compact folds the WAL into the file, rebuilds the file (VACUUM) and
// truncates the WAL, so removed rows are gone from disk, not just unlinked.
func (s *SQLiteStore) compact(ctx context.Context) error {
	for _, q := range []string{`PRAGMA wal_checkpoint(TRUNCATE)`, `VACUUM`, `PRAGMA wal_checkpoint(TRUNCATE)`} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("%s: %w", q, err)
		}
	}
	return nil
}

// ResetAll is 전체 삭제 ("DB 파일 교체"): every table is dropped and the
// migrations run again, then the file is compacted — the same content as a
// new file ([추정] swapping the open file under a running server would race
// in-flight requests; rebuilding in place keeps one handle).
func (s *SQLiteStore) ResetAll(ctx context.Context, migrations fs.FS) error {
	if err := s.dropAllTables(ctx); err != nil {
		return err
	}
	if err := s.Migrate(ctx, migrations); err != nil {
		return fmt.Errorf("reset: %w", err)
	}
	return s.compact(ctx)
}

func (s *SQLiteStore) dropAllTables(ctx context.Context) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("reset: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("reset: foreign keys off: %w", err)
	}
	defer func() { _, _ = conn.ExecContext(context.Background(), `PRAGMA foreign_keys = ON`) }()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("reset: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	names, err := tableNames(ctx, tx)
	if err != nil {
		return err
	}
	for _, n := range names {
		if _, err := tx.ExecContext(ctx, `DROP TABLE `+quoteIdent(n)); err != nil {
			return fmt.Errorf("reset: drop %s: %w", n, err)
		}
	}
	return wrapErr("reset: commit", tx.Commit())
}

// tableNames lists the user tables (schema_migrations included).
func tableNames(ctx context.Context, q interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("scan table: %w", err)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
