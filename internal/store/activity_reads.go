package store

import (
	"context"
	"strings"
)

// 연결 화면의 출처 배지(r7 N2): 읽는 범위를 저장한 것만으로는 "연결됨"이 아니다 — 수집기가
// 그 범위로 한 번이라도 읽어 와야(activity_sync 에 그 뒤의 성공 기록) 연결됨이다.
// 범위를 켠 때(또는 셀프호스트 주소·Jira 사이트를 바꾼 때)는 settings 의 activity_read_since_* 에 둔다.
// 이 값이 없는 예전 설치는 처음부터의 기록을 모두 센다.

const settingReadSincePrefix = "activity_read_since_" // + github | gitlab | bitbucket | jira

// 출처 하나의 읽기 상태.
const (
	ReadOff     = "off"     // 읽는 범위 없음
	ReadWaiting = "waiting" // 범위만 정함 — 아직 한 번도 읽지 않음
	ReadDone    = "read"    // 범위를 정한 뒤 수집기가 읽어 옴
	ReadFailed  = "failed"  // 범위를 정한 뒤 마지막 시도가 이 출처에서 실패함(그 전에 읽었으면 ReadAt 이 남는다, 033)
)

// SourceRead is one source's read state for the Connections badge. ReadAt is the last good read (UTC),
// kept when a later run failed (State failed with ReadAt: it read before, the last try did not).
type SourceRead struct {
	State  string  `json:"state"`
	ReadAt *string `json:"readAt"`
	// Error is the last failure code of this source when State is failed (github_auth …).
	Error string `json:"error,omitempty"`
}

// ActivityReads is GET /v1/activity/reads: GitHub·GitLab·Bitbucket·Jira.
type ActivityReads struct {
	GitHub    SourceRead `json:"github"`
	GitLab    SourceRead `json:"gitlab"`
	Bitbucket SourceRead `json:"bitbucket"`
	Jira      SourceRead `json:"jira"`
}

// ActivityReads tells, per source with a reading scope, whether the collector has read it since the scope was set.
func (s *SQLiteStore) ActivityReads(ctx context.Context) (ActivityReads, error) {
	set, err := s.ActivitySettings(ctx)
	if err != nil {
		return ActivityReads{}, err
	}
	rows, err := syncRows(ctx, s, "g")
	if err != nil {
		return ActivityReads{}, err
	}
	jira, err := syncRows(ctx, s, "j")
	if err != nil {
		return ActivityReads{}, err
	}
	one := func(kind string, on bool, rows []syncRow) (SourceRead, error) {
		if !on {
			return SourceRead{State: ReadOff}, nil
		}
		since, _, err := getSetting(ctx, s.db, settingReadSincePrefix+kind)
		if err != nil {
			return SourceRead{}, err
		}
		return readState(kind, since, rows), nil
	}
	var out ActivityReads
	for _, x := range []struct {
		kind string
		dst  *SourceRead
		on   bool
		rows []syncRow
	}{
		{HostGitHub, &out.GitHub, set.hostOn(HostGitHub), rows},
		{HostGitLab, &out.GitLab, set.hostOn(HostGitLab), rows},
		{HostBitbucket, &out.Bitbucket, set.hostOn(HostBitbucket), rows},
		{"jira", &out.Jira, set.JiraOn(), jira},
	} {
		if *x.dst, err = one(x.kind, x.on, x.rows); err != nil {
			return ActivityReads{}, err
		}
	}
	return out, nil
}

// syncRow is one member's row: the last run (at, its codes) and each source's last good read (033).
type syncRow struct {
	at    string
	codes []string
	read  map[string]string // kind → last read time ("" = never)
}

func syncRows(ctx context.Context, s *SQLiteStore, src string) ([]syncRow, error) {
	rs, err := s.db.QueryContext(ctx, `SELECT synced_at, COALESCE(error, ''), COALESCE(github_read_at, ''), COALESCE(gitlab_read_at, ''),
		COALESCE(bitbucket_read_at, ''), COALESCE(jira_read_at, '') FROM activity_sync WHERE source = ?`, src)
	if err != nil {
		return nil, wrapErr("activity reads", err)
	}
	defer rs.Close()
	var out []syncRow
	for rs.Next() {
		var code, gh, gl, bb, jira string
		r := syncRow{}
		if err := rs.Scan(&r.at, &code, &gh, &gl, &bb, &jira); err != nil {
			return nil, wrapErr("activity reads", err)
		}
		r.codes = splitCodes(code)
		r.read = map[string]string{HostGitHub: gh, HostGitLab: gl, HostBitbucket: bb, "jira": jira}
		out = append(out, r)
	}
	return out, wrapErr("activity reads", rs.Err())
}

// splitCodes: activity_sync.error is one code or several joined by commas (033).
func splitCodes(code string) []string {
	out := []string{}
	for _, c := range strings.Split(code, ",") {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// readState: runs at or after since count. A code host's upload covers every code host that is on,
// with each failed host's code — another host's error still means this host was read.
// Read when any member's last run read this source; failed when the last runs only failed here —
// ReadAt is then still the last good read since, if there was one.
func readState(kind, since string, rows []syncRow) SourceRead {
	out := SourceRead{State: ReadWaiting}
	for _, r := range rows {
		if at := r.read[kind]; at != "" && at >= since && (out.ReadAt == nil || at > *out.ReadAt) {
			out.ReadAt = &at
		}
		if r.at < since {
			continue
		}
		if failedFor(kind, r.codes) {
			if out.State != ReadDone {
				out.State, out.Error = ReadFailed, codeFor(kind, r.codes)
			}
			continue
		}
		out.State, out.Error = ReadDone, ""
	}
	return out
}

// failedFor: a code says this source could not be read (its own error, or the collector's).
func failedFor(kind string, codes []string) bool {
	return codeFor(kind, codes) != ""
}

// codeFor: the source's own code among the codes, else collector_error if there, else "".
func codeFor(kind string, codes []string) string {
	out := ""
	for _, c := range codes {
		if strings.HasPrefix(c, kind+"_") {
			return c
		}
		if c == "collector_error" {
			out = c
		}
	}
	return out
}

// markReadSince: a source that turns on (or a code host whose address, or Jira whose site, changes)
// starts again from "waiting" — reads before now do not count for its badge.
func markReadSince(ctx context.Context, q queryer, before, next ActivitySettings, now string) error {
	for _, kind := range CodeHostKinds {
		if next.hostOn(kind) && (!before.hostOn(kind) || next.WebHost(kind) != before.WebHost(kind)) {
			if err := putSetting(ctx, q, settingReadSincePrefix+kind, now); err != nil {
				return err
			}
		}
	}
	if next.JiraOn() && (!before.JiraOn() || next.JiraSite != before.JiraSite) {
		return putSetting(ctx, q, settingReadSincePrefix+"jira", now)
	}
	return nil
}
