package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// 기능 목록(016): 지정한 저장소의 머지된 PR 하나 = 기능 하나로 시작하고, 사람이 여러 PR 을
// 한 기능으로 묶는다(묶인 기능에 merged_into). 메타데이터만 — 코드·리뷰·본문은 없다.

// NewCXPR is one merged PR from the collector (validated by the caller).
type NewCXPR struct {
	Repo      string
	Number    int
	Title     string
	URL       string
	MergedAt  string // TimeLayout
	Author    string // lower-case login
	Coauthors []string
}

// UpsertCXPRs stores merged PRs: a new PR becomes a new feature (title = PR
// title, released = merge time); a known PR gets its title, link, merge time
// and authors refreshed (the feature's title is the owner's and stays).
func (s *SQLiteStore) UpsertCXPRs(ctx context.Context, prs []NewCXPR) (created, updated int, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		now := s.now()
		ts := formatTime(now)
		for _, p := range prs {
			var prID, featureID string
			err := tx.QueryRowContext(ctx, `SELECT id, feature_id FROM cx_prs WHERE repo = ? AND number = ?`, p.Repo, p.Number).Scan(&prID, &featureID)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				featureID, prID = NewID(now), NewID(now)
				if _, err := tx.ExecContext(ctx, `INSERT INTO cx_features (id, title, released_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
					featureID, p.Title, p.MergedAt, ts, ts); err != nil {
					return fmt.Errorf("insert cx feature: %w", err)
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO cx_prs (id, feature_id, repo, number, title, url, merged_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
					prID, featureID, p.Repo, p.Number, p.Title, p.URL, p.MergedAt, ts); err != nil {
					return fmt.Errorf("insert cx pr: %w", err)
				}
				created++
			case err != nil:
				return fmt.Errorf("find cx pr: %w", err)
			default:
				if _, err := tx.ExecContext(ctx, `UPDATE cx_prs SET title = ?, url = ?, merged_at = ? WHERE id = ?`, p.Title, p.URL, p.MergedAt, prID); err != nil {
					return fmt.Errorf("update cx pr: %w", err)
				}
				if _, err := tx.ExecContext(ctx, `UPDATE cx_features SET released_at = (SELECT MIN(merged_at) FROM cx_prs WHERE feature_id = ?), updated_at = ? WHERE id = ?`,
					featureID, ts, featureID); err != nil {
					return fmt.Errorf("update cx feature release: %w", err)
				}
				updated++
			}
			if err := replaceAuthors(ctx, tx, prID, p); err != nil {
				return err
			}
		}
		return nil
	})
	return created, updated, err
}

func replaceAuthors(ctx context.Context, tx *sql.Tx, prID string, p NewCXPR) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM cx_pr_authors WHERE pr_id = ?`, prID); err != nil {
		return fmt.Errorf("clear cx pr authors: %w", err)
	}
	add := func(login, role string) error {
		_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO cx_pr_authors (pr_id, login, role) VALUES (?, ?, ?)`, prID, login, role)
		return wrapErr("insert cx pr author", err)
	}
	if p.Author != "" {
		if err := add(p.Author, "author"); err != nil {
			return err
		}
	}
	for _, c := range p.Coauthors {
		if c != "" && c != p.Author {
			if err := add(c, "coauthor"); err != nil {
				return err
			}
		}
	}
	return nil
}

// CXAuthor is one PR author; MemberID/MemberName when a member has that GitHub login.
type CXAuthor struct {
	Login      string  `json:"login"`
	Role       string  `json:"role"` // author | coauthor
	MemberID   *string `json:"memberId"`
	MemberName *string `json:"memberName"`
}

// CXPR is one stored PR.
type CXPR struct {
	ID        string     `json:"id"`
	FeatureID string     `json:"featureId"`
	Repo      string     `json:"repo"`
	Number    int        `json:"number"`
	Title     string     `json:"title"`
	URL       string     `json:"url"`
	MergedAt  string     `json:"mergedAt"`
	Authors   []CXAuthor `json:"authors"`
}

// CXMemberRef is a member who made a feature (by name, never ordered by a measure).
type CXMemberRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// CXKindCounts are confirmed feedback counts by kind, and the AI candidates
// still waiting (never counted in the kinds).
type CXKindCounts struct {
	Praise    int `json:"praise"`
	Question  int `json:"question"`
	Complaint int `json:"complaint"`
	Bug       int `json:"bug"`
	Pending   int `json:"pending"`
}

// CXFeature is a feature as shown: a root feature with the PRs of the
// features merged into it.
type CXFeature struct {
	ID         string        `json:"id"`
	Title      string        `json:"title"`
	ReleasedAt string        `json:"releasedAt"`
	Parts      []string      `json:"parts"` // ids of features merged into this one
	PRs        []CXPR        `json:"prs"`
	Members    []CXMemberRef `json:"members"`
	Counts     CXKindCounts  `json:"counts"`
}

// ListCXFeatures returns the root features, newest release first (a time
// order — no feature or person is ordered by a measure).
func (s *SQLiteStore) ListCXFeatures(ctx context.Context) ([]CXFeature, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT f.id, f.title, COALESCE(f.merged_into, f.id), f.released_at FROM cx_features f`)
	if err != nil {
		return nil, fmt.Errorf("list cx features: %w", err)
	}
	byID := map[string]*CXFeature{}
	rootOf := map[string]string{}
	type part struct{ id, root, released string }
	var parts []part
	for rows.Next() {
		var id, title, root, released string
		if err := rows.Scan(&id, &title, &root, &released); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan cx feature: %w", err)
		}
		rootOf[id] = root
		if id == root {
			byID[id] = &CXFeature{ID: id, Title: title, ReleasedAt: released, Parts: []string{}, PRs: []CXPR{}, Members: []CXMemberRef{}}
		} else {
			parts = append(parts, part{id, root, released})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, p := range parts {
		if f := byID[p.root]; f != nil {
			f.Parts = append(f.Parts, p.id)
			if p.released < f.ReleasedAt {
				f.ReleasedAt = p.released
			}
		}
	}
	prs, err := s.cxPRs(ctx)
	if err != nil {
		return nil, err
	}
	for _, pr := range prs {
		f := byID[rootOf[pr.FeatureID]]
		if f == nil {
			continue
		}
		f.PRs = append(f.PRs, pr)
	}
	if err := s.cxCounts(ctx, byID, rootOf); err != nil {
		return nil, err
	}
	out := make([]CXFeature, 0, len(byID))
	for _, f := range byID {
		f.Members = featureMembers(f.PRs)
		out = append(out, *f)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ReleasedAt != out[j].ReleasedAt {
			return out[i].ReleasedAt > out[j].ReleasedAt
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

// GetCXFeature is one root feature (a merged part answers its root).
func (s *SQLiteStore) GetCXFeature(ctx context.Context, id string) (CXFeature, error) {
	root, err := s.cxRoot(ctx, s.db, id)
	if err != nil {
		return CXFeature{}, err
	}
	all, err := s.ListCXFeatures(ctx)
	if err != nil {
		return CXFeature{}, err
	}
	for _, f := range all {
		if f.ID == root {
			return f, nil
		}
	}
	return CXFeature{}, ErrNotFound
}

func featureMembers(prs []CXPR) []CXMemberRef {
	seen := map[string]bool{}
	out := []CXMemberRef{}
	for _, pr := range prs {
		for _, a := range pr.Authors {
			if a.MemberID != nil && !seen[*a.MemberID] {
				seen[*a.MemberID] = true
				out = append(out, CXMemberRef{ID: *a.MemberID, Name: *a.MemberName})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// cxPRs lists every PR with its authors.
func (s *SQLiteStore) cxPRs(ctx context.Context) ([]CXPR, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.id, p.feature_id, p.repo, p.number, p.title, p.url, p.merged_at FROM cx_prs p
		ORDER BY p.merged_at, p.repo, p.number`)
	if err != nil {
		return nil, fmt.Errorf("list cx prs: %w", err)
	}
	out := []CXPR{}
	index := map[string]int{}
	for rows.Next() {
		var p CXPR
		if err := rows.Scan(&p.ID, &p.FeatureID, &p.Repo, &p.Number, &p.Title, &p.URL, &p.MergedAt); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan cx pr: %w", err)
		}
		p.Authors = []CXAuthor{}
		index[p.ID] = len(out)
		out = append(out, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	arows, err := s.db.QueryContext(ctx, `SELECT a.pr_id, a.login, a.role, m.id, m.display_name FROM cx_pr_authors a
		LEFT JOIN members m ON m.github_login = a.login ORDER BY a.role, a.login`)
	if err != nil {
		return nil, fmt.Errorf("list cx pr authors: %w", err)
	}
	defer arows.Close()
	for arows.Next() {
		var prID string
		var a CXAuthor
		if err := arows.Scan(&prID, &a.Login, &a.Role, &a.MemberID, &a.MemberName); err != nil {
			return nil, fmt.Errorf("scan cx pr author: %w", err)
		}
		if i, ok := index[prID]; ok {
			out[i].Authors = append(out[i].Authors, a)
		}
	}
	return out, arows.Err()
}

// cxCounts adds confirmed counts by kind and pending candidates per root.
func (s *SQLiteStore) cxCounts(ctx context.Context, byID map[string]*CXFeature, rootOf map[string]string) error {
	rows, err := s.db.QueryContext(ctx, `SELECT state, COALESCE(feature_id, ''), COALESCE(kind, ''), COALESCE(suggested_feature_id, '') FROM cx_feedback
		WHERE (state IN ('approved', 'edited') AND feature_id IS NOT NULL) OR (state = 'pending' AND suggested_feature_id IS NOT NULL)`)
	if err != nil {
		return fmt.Errorf("count cx feedback: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var state, feature, kind, suggested string
		if err := rows.Scan(&state, &feature, &kind, &suggested); err != nil {
			return fmt.Errorf("scan cx count: %w", err)
		}
		if state == CXPending {
			if f := byID[rootOf[suggested]]; f != nil {
				f.Counts.Pending++
			}
			continue
		}
		f := byID[rootOf[feature]]
		if f == nil {
			continue
		}
		switch kind {
		case CXPraise:
			f.Counts.Praise++
		case CXQuestion:
			f.Counts.Question++
		case CXComplaint:
			f.Counts.Complaint++
		case CXBug:
			f.Counts.Bug++
		}
	}
	return rows.Err()
}

// cxRoot is the root feature id of id (itself when not merged).
func (s *SQLiteStore) cxRoot(ctx context.Context, q queryer, id string) (string, error) {
	var root string
	err := q.QueryRowContext(ctx, `SELECT COALESCE(merged_into, id) FROM cx_features WHERE id = ?`, id).Scan(&root)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return root, wrapErr("cx feature root", err)
}

// MergeCXFeature puts feature id into feature into (both roots; id must
// have no parts of its own). PRs and feedback stay where they are; counts
// follow merged_into. UnmergeCXFeature undoes it.
func (s *SQLiteStore) MergeCXFeature(ctx context.Context, id, into string) (CXFeature, error) {
	if id == into {
		return CXFeature{}, invalid("cx.merge_same")
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		for _, f := range []string{id, into} {
			root, err := s.cxRoot(ctx, tx, f)
			if err != nil {
				return err
			}
			if root != f {
				return invalid("cx.merge_already_merged")
			}
		}
		var parts int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cx_features WHERE merged_into = ?`, id).Scan(&parts); err != nil {
			return fmt.Errorf("count parts: %w", err)
		}
		if parts > 0 {
			return invalid("cx.merge_has_children")
		}
		_, err := tx.ExecContext(ctx, `UPDATE cx_features SET merged_into = ?, updated_at = ? WHERE id = ?`, into, formatTime(s.now()), id)
		return wrapErr("merge cx feature", err)
	})
	if err != nil {
		return CXFeature{}, err
	}
	return s.GetCXFeature(ctx, into)
}

// UnmergeCXFeature takes a merged feature out of its group again.
func (s *SQLiteStore) UnmergeCXFeature(ctx context.Context, id string) (CXFeature, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE cx_features SET merged_into = NULL, updated_at = ? WHERE id = ? AND merged_into IS NOT NULL`, formatTime(s.now()), id)
	if err != nil {
		return CXFeature{}, fmt.Errorf("unmerge cx feature: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.cxRoot(ctx, s.db, id); err != nil {
			return CXFeature{}, err
		}
		return CXFeature{}, invalid("cx.not_merged")
	}
	return s.GetCXFeature(ctx, id)
}

// RenameCXFeature changes a feature's title (1~120자).
func (s *SQLiteStore) RenameCXFeature(ctx context.Context, id, title string) (CXFeature, error) {
	title = strings.TrimSpace(title)
	if title == "" || len([]rune(title)) > 120 {
		return CXFeature{}, invalid("cx.bad_feature_name")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE cx_features SET title = ?, updated_at = ? WHERE id = ?`, title, formatTime(s.now()), id)
	if err != nil {
		return CXFeature{}, fmt.Errorf("rename cx feature: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return CXFeature{}, ErrNotFound
	}
	return s.GetCXFeature(ctx, id)
}
