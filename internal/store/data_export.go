package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
)

// ExportWarning goes at the top of every export file (the
// database is plain SQLite, so the file is too), in i18n.Lang().
func ExportWarning() string { return i18n.T("screen.export.warning") }

// ExportFormat names the JSON layout.
const ExportFormat = "chiron.export.v1"

// Export is the JSON export: every table, or every row about one
// member, as stored — state-check override history and the pseudonym
// dictionary included.
type Export struct {
	Format     string                      `json:"format"`
	Warning    string                      `json:"warning"`
	ExportedAt string                      `json:"exportedAt"`
	Scope      string                      `json:"scope"` // all | member
	MemberID   *string                     `json:"memberId,omitempty"`
	Tables     map[string][]map[string]any `json:"tables"`
}

// ExportAll dumps every table except the migration bookkeeping and the
// Slack directory and mention counts (exportSkipped).
func (s *SQLiteStore) ExportAll(ctx context.Context) (Export, error) {
	ex := Export{Format: ExportFormat, Warning: ExportWarning(), ExportedAt: formatTime(s.now()), Scope: "all",
		Tables: map[string][]map[string]any{}}
	names, err := tableNames(ctx, s.db)
	if err != nil {
		return ex, err
	}
	for _, t := range names {
		if exportSkipped[t] {
			continue
		}
		rows, err := dumpTable(ctx, s.db, t, exportWhere[t], "rowid")
		if err != nil {
			return ex, err
		}
		ex.Tables[t] = rows
	}
	return ex, nil
}

// ExportMember dumps the rows about one member: tables with member_id, and
// tables that point at such a table (hypothesis_evidence, meeting_items,
// rehearsal_branches …) — found from the schema, so tables added later are
// included without changes here.
func (s *SQLiteStore) ExportMember(ctx context.Context, memberID string) (Export, error) {
	ex := Export{Format: ExportFormat, Warning: ExportWarning(), ExportedAt: formatTime(s.now()), Scope: "member",
		MemberID: &memberID, Tables: map[string][]map[string]any{}}
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return ex, err
	}
	names, err := tableNames(ctx, s.db)
	if err != nil {
		return ex, err
	}
	for _, t := range names {
		where, ok, err := memberFilter(ctx, s.db, t)
		if err != nil {
			return ex, err
		}
		if !ok {
			continue
		}
		args := make([]any, strings.Count(where, "?"))
		for i := range args {
			args[i] = memberID
		}
		rows, err := dumpTable(ctx, s.db, t, where, "rowid", args...)
		if err != nil {
			return ex, err
		}
		ex.Tables[t] = rows
	}
	return ex, nil
}

// memberFilter is the WHERE clause selecting one member's rows of table.
// Every placeholder takes the member id (ExportMember passes it per "?").
// A row that points at several member tables belongs to the member if any
// parent does (meeting_items: the member's meeting OR their own question).
func memberFilter(ctx context.Context, q queryer, table string) (string, bool, error) {
	switch table {
	case "members":
		return "id = ?", true, nil
	case "schema_migrations":
		return "", false, nil
	case "pseudonym_entries":
		// 같은 토큰으로 등록한 다른 표기(member_id 없이)도 그 팀원의 사전이다(삭제 때와 같은 기준).
		return "token IN (SELECT token FROM pseudonym_entries WHERE member_id = ?)", true, nil
	case "tuning_log":
		// [추정] 팀원별 덮어쓰기 기록은 target 에 팀원 id 를 담는다("signal_rules:<id>").
		return "instr(target, ?) > 0", true, nil
	}
	has, err := hasColumn(ctx, q, table, "member_id")
	if err != nil || has {
		return "member_id = ?", has, err
	}
	fks, err := foreignKeys(ctx, q, table)
	if err != nil {
		return "", false, err
	}
	var parts []string
	for _, fk := range fks {
		parentHas, err := hasColumn(ctx, q, fk.parent, "member_id")
		if err != nil {
			return "", false, err
		}
		if parentHas && fk.to != "" {
			parts = append(parts, fmt.Sprintf(`%s IN (SELECT %s FROM %s WHERE member_id = ?)`, quoteIdent(fk.from), quoteIdent(fk.to), quoteIdent(fk.parent)))
		}
	}
	return strings.Join(parts, " OR "), len(parts) > 0, nil
}

type foreignKey struct{ parent, from, to string }

// foreignKeys reads the whole list first: the store has one connection, so
// no other query may run while these rows are open.
func foreignKeys(ctx context.Context, q queryer, table string) ([]foreignKey, error) {
	rows, err := q.QueryContext(ctx, `SELECT "table", "from", "to" FROM pragma_foreign_key_list(?)`, table)
	if err != nil {
		return nil, fmt.Errorf("foreign keys of %s: %w", table, err)
	}
	defer rows.Close()
	var out []foreignKey
	for rows.Next() {
		var fk foreignKey
		var to sql.NullString
		if err := rows.Scan(&fk.parent, &fk.from, &to); err != nil {
			return nil, fmt.Errorf("scan foreign key: %w", err)
		}
		fk.to = to.String
		out = append(out, fk)
	}
	return out, rows.Err()
}

func hasColumn(ctx context.Context, q queryer, table, column string) (bool, error) {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(&n); err != nil {
		return false, fmt.Errorf("columns of %s: %w", table, err)
	}
	return n > 0, nil
}

// dumpTable reads rows as column → value maps (text stays text).
func dumpTable(ctx context.Context, q queryer, table, where, order string, args ...any) ([]map[string]any, error) {
	query := `SELECT * FROM ` + quoteIdent(table)
	if where != "" {
		query += ` WHERE ` + where
	}
	if order != "" {
		query += ` ORDER BY ` + order
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("dump %s: %w", table, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("dump %s: %w", table, err)
	}
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("dump %s: %w", table, err)
		}
		row := make(map[string]any, len(cols))
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				vals[i] = string(b)
			}
			row[c] = vals[i]
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// str renders a dumped value for Markdown ("" for NULL).
func str(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// dayPart shows the date of a stored timestamp.
func dayPart(v any) string {
	s := str(v)
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}
