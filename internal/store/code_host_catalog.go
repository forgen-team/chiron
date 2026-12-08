package store

import (
	"context"
	"database/sql"
	"github.com/forgen-team/chiron/internal/i18n"
	"slices"
	"strings"
	"time"
)

// 코드 호스트 목록(031): 연결 화면의 '읽는 범위' 체크 목록과 팀원 계정 고르기.
// 사용자가 호스트 하나의 [목록 읽기]를 누르면 요청이 남고(RequestCodeHostCatalog), 맥 수집기가 다음 확인 때
// 그 호스트의 토큰으로 볼 수 있는 owner(조직·그룹·워크스페이스)·저장소·구성원 계정을 올린다(SaveCodeHostCatalog).
// 이름·경로·계정 ID 만 — PR·이슈·본문은 이 계약에 칸이 없다.

// Catalog limits per host (the collector stops there and says truncated).
const (
	CatalogMaxOwners   = 500
	CatalogMaxRepos    = 2000
	CatalogMaxAccounts = 2000
	catalogMaxName     = 200
	// catalogRefreshAfter: a host whose list is older than this is read again (when it is on).
	catalogRefreshAfter = 24 * time.Hour
)

// CatalogTarget is one host whose list the collector should read (ActivityTargets.Catalog).
// Owners: the scope's owners — the collector lists their members as accounts (empty = the owners it finds, up to a few).
type CatalogTarget struct {
	Kind   string   `json:"kind"`
	Host   string   `json:"host"`
	Owners []string `json:"owners"`
}

// CatalogOwner is an organization, group (full path) or workspace (Data Center: project key).
type CatalogOwner struct {
	Path string `json:"path"`
	Name string `json:"name,omitempty"`
}

// CatalogRepo is a repository path (owner/repo, GitLab group/…/project).
type CatalogRepo struct {
	Path string `json:"path"`
}

// CatalogAccount is a member account: ID is what the member's account field stores
// (GitHub login, GitLab username, Bitbucket Cloud account_id, Data Center user slug).
type CatalogAccount struct {
	ID    string `json:"id"`
	Login string `json:"login,omitempty"`
	Name  string `json:"name,omitempty"`
}

// CatalogUpload is POST /v1/collect/activity/catalog. Error ("gitlab_auth"…) keeps the last list.
type CatalogUpload struct {
	Kind      string           `json:"kind"`
	Host      string           `json:"host"`
	Owners    []CatalogOwner   `json:"owners"`
	Repos     []CatalogRepo    `json:"repos"`
	Accounts  []CatalogAccount `json:"accounts"`
	Truncated bool             `json:"truncated"`
	Error     string           `json:"error,omitempty"`
}

// CatalogReceipt says how many entries were kept and dropped (invalid paths).
type CatalogReceipt struct {
	Owners   int `json:"owners"`
	Repos    int `json:"repos"`
	Accounts int `json:"accounts"`
	Dropped  int `json:"dropped"`
}

// CatalogHost is one host's list for the screens (GET /v1/activity/code-hosts/catalog).
type CatalogHost struct {
	Kind        string           `json:"kind"`
	Host        string           `json:"host"`
	RequestedAt string           `json:"requestedAt"`
	SyncedAt    *string          `json:"syncedAt"`
	Error       *string          `json:"error"`
	Truncated   bool             `json:"truncated"`
	Owners      []CatalogOwner   `json:"owners"`
	Repos       []string         `json:"repos"`
	Accounts    []CatalogAccount `json:"accounts"`
}

// CatalogView is GET /v1/activity/code-hosts/catalog.
type CatalogView struct {
	Hosts []CatalogHost `json:"hosts"`
}

func validKind(kind string) bool { return slices.Contains(CodeHostKinds, kind) }

// normalizeCatalogHost: the request's host name ("" = the cloud).
func normalizeCatalogHost(kind, host string) (string, error) {
	cloud := map[string]string{HostGitHub: "github.com", HostGitLab: "gitlab.com", HostBitbucket: "bitbucket.org"}[kind]
	if !validKind(kind) {
		return "", invalid("activity.bad_host", i18n.P("host", kind))
	}
	h := normalizeHostName(host, cloud)
	if h != "" && !ValidHostName(h) {
		return "", invalid("activity.bad_host", i18n.P("host", h))
	}
	return h, nil
}

// RequestCodeHostCatalog asks the collector to read that host's list at its next check.
func (s *SQLiteStore) RequestCodeHostCatalog(ctx context.Context, kind, host string) (CatalogHost, error) {
	h, err := normalizeCatalogHost(kind, host)
	if err != nil {
		return CatalogHost{}, err
	}
	now := formatTime(s.now())
	if _, err := s.db.ExecContext(ctx, `INSERT INTO code_host_catalog_sync (kind, host, requested_at) VALUES (?, ?, ?)
		ON CONFLICT (kind, host) DO UPDATE SET requested_at = excluded.requested_at`, kind, h, now); err != nil {
		return CatalogHost{}, wrapErr("request code host catalog", err)
	}
	view, err := s.CodeHostCatalog(ctx)
	if err != nil {
		return CatalogHost{}, err
	}
	for _, c := range view.Hosts {
		if c.Kind == kind && c.Host == h {
			return c, nil
		}
	}
	return CatalogHost{Kind: kind, Host: h, RequestedAt: now}, nil
}

// catalogTargets: hosts asked for (never read since the last request), and hosts that are on whose list is a day old.
func (s *SQLiteStore) catalogTargets(ctx context.Context, set ActivitySettings) ([]CatalogTarget, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT kind, host, requested_at, COALESCE(synced_at, '') FROM code_host_catalog_sync ORDER BY kind, host`)
	if err != nil {
		return nil, wrapErr("catalog targets", err)
	}
	defer rows.Close()
	stale := formatTime(s.now().Add(-catalogRefreshAfter))
	out := []CatalogTarget{}
	for rows.Next() {
		var kind, host, requested, synced string
		if err := rows.Scan(&kind, &host, &requested, &synced); err != nil {
			return nil, wrapErr("scan catalog target", err)
		}
		current := host == set.hostName(kind)
		asked := synced == "" || requested > synced
		if !asked && !(current && set.hostOn(kind) && synced < stale) {
			continue
		}
		t := CatalogTarget{Kind: kind, Host: host, Owners: []string{}}
		if current {
			t.Owners = scopeOwners(set.scope(kind))
		}
		out = append(out, t)
	}
	return out, wrapErr("catalog targets", rows.Err())
}

// hostName / scope: the settings' host name and scope of that kind.
func (v ActivitySettings) hostName(kind string) string {
	switch kind {
	case HostGitLab:
		return v.GitLabHost
	case HostBitbucket:
		return v.BitbucketHost
	}
	return v.GitHubHost
}

func (v ActivitySettings) scope(kind string) []string {
	switch kind {
	case HostGitLab:
		return v.GitLabScope
	case HostBitbucket:
		return v.BitbucketScope
	}
	return v.GitHubScope
}

// scopeOwners: the owners of a scope's entries (GitLab: the top group), once each.
func scopeOwners(scope []string) []string {
	out := []string{}
	for _, e := range scope {
		owner, _, _ := strings.Cut(e, "/")
		if !slices.Contains(out, owner) {
			out = append(out, owner)
		}
	}
	return out
}

func validCatalogOwner(kind, p string) bool {
	switch kind {
	case HostGitHub:
		return ValidGitHubScope(p) && !strings.Contains(p, "/")
	case HostGitLab:
		return ValidGitLabScope(p)
	}
	return ValidBitbucketScope(p) && !strings.Contains(p, "/")
}

func validCatalogRepo(kind, p string) bool {
	switch kind {
	case HostGitHub:
		return ValidGitHubScope(p) && strings.Count(p, "/") == 1
	case HostGitLab:
		return ValidGitLabProject(p)
	}
	return ValidBitbucketRepo(p)
}

func validCatalogAccount(kind, id string) bool {
	switch kind {
	case HostGitHub:
		return githubLoginPattern.MatchString(id)
	case HostGitLab:
		return ValidGitLabAccount(id)
	}
	return ValidBitbucketAccount(id)
}

// catalogText: a display name, one line, cut to catalogMaxName runes.
func catalogText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > catalogMaxName {
		s = string(r[:catalogMaxName])
	}
	return s
}

// SaveCodeHostCatalog replaces that host's list. The host must have been asked for (a sync row).
// Paths are lower case (account IDs keep their case: Bitbucket {uuid}); invalid entries are dropped and counted.
func (s *SQLiteStore) SaveCodeHostCatalog(ctx context.Context, up CatalogUpload) (CatalogReceipt, error) {
	rec := CatalogReceipt{}
	h, err := normalizeCatalogHost(up.Kind, up.Host)
	if err != nil {
		return rec, err
	}
	if len(up.Owners) > CatalogMaxOwners || len(up.Repos) > CatalogMaxRepos || len(up.Accounts) > CatalogMaxAccounts {
		return rec, invalid("activity.catalog_too_large")
	}
	if up.Error != "" && !ActivityErrors[up.Error] {
		up.Error = "collector_error"
	}
	now := formatTime(s.now())
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		var one int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM code_host_catalog_sync WHERE kind = ? AND host = ?`, up.Kind, h).Scan(&one); err != nil {
			if err == sql.ErrNoRows {
				return invalid("activity.catalog_not_asked")
			}
			return wrapErr("catalog sync", err)
		}
		if up.Error != "" {
			_, err := tx.ExecContext(ctx, `UPDATE code_host_catalog_sync SET synced_at = ?, error = ? WHERE kind = ? AND host = ?`, now, up.Error, up.Kind, h)
			return wrapErr("catalog error", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM code_host_catalog WHERE kind = ? AND host = ?`, up.Kind, h); err != nil {
			return wrapErr("drop catalog", err)
		}
		put := func(item, path, login, name string) (bool, error) {
			res, err := tx.ExecContext(ctx, `INSERT INTO code_host_catalog (kind, host, item, path, login, name, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (kind, host, item, path) DO NOTHING`, up.Kind, h, item, path, nullIfEmpty(login), nullIfEmpty(name), now)
			if err != nil {
				return false, wrapErr("save catalog", err)
			}
			n, _ := res.RowsAffected()
			return n == 1, nil
		}
		for _, o := range up.Owners {
			p := strings.ToLower(strings.TrimSpace(o.Path))
			if !validCatalogOwner(up.Kind, p) {
				rec.Dropped++
				continue
			}
			if ok, err := put("owner", p, "", catalogText(o.Name)); err != nil {
				return err
			} else if ok {
				rec.Owners++
			}
		}
		for _, r := range up.Repos {
			p := strings.ToLower(strings.TrimSpace(r.Path))
			if !validCatalogRepo(up.Kind, p) {
				rec.Dropped++
				continue
			}
			if ok, err := put("repo", p, "", ""); err != nil {
				return err
			} else if ok {
				rec.Repos++
			}
		}
		for _, a := range up.Accounts {
			id := strings.TrimSpace(a.ID)
			if up.Kind != HostBitbucket {
				id = strings.ToLower(id)
			}
			if !validCatalogAccount(up.Kind, id) {
				rec.Dropped++
				continue
			}
			if ok, err := put("account", id, catalogText(a.Login), catalogText(a.Name)); err != nil {
				return err
			} else if ok {
				rec.Accounts++
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE code_host_catalog_sync SET synced_at = ?, error = NULL, truncated = ? WHERE kind = ? AND host = ?`,
			now, up.Truncated, up.Kind, h)
		return wrapErr("catalog synced", err)
	})
	return rec, err
}

// CodeHostCatalog lists every host that was asked for, with its owners, repositories and accounts.
func (s *SQLiteStore) CodeHostCatalog(ctx context.Context) (CatalogView, error) {
	view := CatalogView{Hosts: []CatalogHost{}}
	rows, err := s.db.QueryContext(ctx, `SELECT kind, host, requested_at, synced_at, error, truncated FROM code_host_catalog_sync ORDER BY kind, host`)
	if err != nil {
		return view, wrapErr("catalog", err)
	}
	index := map[string]int{}
	for rows.Next() {
		c := CatalogHost{Owners: []CatalogOwner{}, Repos: []string{}, Accounts: []CatalogAccount{}}
		if err := rows.Scan(&c.Kind, &c.Host, &c.RequestedAt, &c.SyncedAt, &c.Error, &c.Truncated); err != nil {
			rows.Close()
			return view, wrapErr("scan catalog", err)
		}
		index[c.Kind+"\x00"+c.Host] = len(view.Hosts)
		view.Hosts = append(view.Hosts, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return view, wrapErr("catalog", err)
	}
	items, err := s.db.QueryContext(ctx, `SELECT kind, host, item, path, COALESCE(login, ''), COALESCE(name, '') FROM code_host_catalog ORDER BY kind, host, item, path`)
	if err != nil {
		return view, wrapErr("catalog items", err)
	}
	defer items.Close()
	for items.Next() {
		var kind, host, item, path, login, name string
		if err := items.Scan(&kind, &host, &item, &path, &login, &name); err != nil {
			return view, wrapErr("scan catalog item", err)
		}
		i, ok := index[kind+"\x00"+host]
		if !ok {
			continue
		}
		c := &view.Hosts[i]
		switch item {
		case "owner":
			c.Owners = append(c.Owners, CatalogOwner{Path: path, Name: name})
		case "repo":
			c.Repos = append(c.Repos, path)
		case "account":
			c.Accounts = append(c.Accounts, CatalogAccount{ID: path, Login: login, Name: name})
		}
	}
	return view, wrapErr("catalog items", items.Err())
}
