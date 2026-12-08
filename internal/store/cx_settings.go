package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
)

// CX 피드백 설정(016). 기본 꺼짐. 처음 켤 때 안내 확인(AckAt)이 필요하다.
// 채널·저장소 목록이 곧 수집기 허용 범위다: 수집기는 여기 적힌 채널의 글만,
// 여기 적힌 저장소만 PR 메타데이터로 읽고, 서버도 그 밖의 업로드는 받지 않는다.
const (
	settingCXEnabled  = "cx_enabled"
	settingCXChannels = "cx_channels" // JSON ["C…"]
	settingCXRepos    = "cx_repos"    // JSON ["owner/name"]
	settingCXDays     = "cx_days"
	settingCXAckAt    = "cx_ack_at"
	// settingCXMinSample: 결과 지표의 판단 보류 기준 n(칭찬+불만+버그 확정 수).
	settingCXMinSample = "cx_min_sample"
	// TuningCX is the tuning_log target of every CX settings change.
	TuningCX = "cx_feedback"
)

// [제안값] 처음 수집 범위 30일(월 단위 출시 주기 한 번), 최대 90일(면담 원문 보관 90일과 같은 결).
// 채널 5개·저장소 10개까지 — '지정한 것만' 이 목록으로 보이게 작게 둔다.
const (
	CXDefaultDays = 30
	CXMaxDays     = 90
	CXMaxChannels = 5
	CXMaxRepos    = 10
	// 판단 보류 기준 n [제안값 10]: 10건이면 한 건이 비율을 10%p 움직인다. 그보다 적으면 한두 건으로
	// 결론이 뒤집혀(예: n=4 에서 한 건 = 25%p) 숫자 대신 '판단 보류'를 보인다. 설정에서 3~100.
	CXDefaultMinSample = 10
	CXMinMinSample     = 3
	CXMaxMinSample     = 100
)

var (
	cxChannelPattern = regexp.MustCompile(`^C[A-Z0-9]{6,20}$`)
	cxRepoPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,38}/[a-z0-9._-]{1,100}$`)
)

// ValidCXChannel: a public or private channel id (C…). DMs (D…) and group
// DMs/legacy groups (G…) are never CX channels.
func ValidCXChannel(id string) bool { return cxChannelPattern.MatchString(id) }

// ValidCXRepo: owner/name, lower case.
func ValidCXRepo(repo string) bool {
	return cxRepoPattern.MatchString(repo) && !strings.Contains(repo, "..")
}

// CXSettings is 설정 › CX 피드백.
type CXSettings struct {
	Enabled  bool     `json:"enabled"`
	Channels []string `json:"channels"`
	Repos    []string `json:"repos"`
	Days     int      `json:"days"`
	// MinSample: 이보다 확정 피드백(칭찬·불만·버그)이 적으면 비율 대신 '판단 보류'.
	MinSample int     `json:"minSample"`
	AckAt     *string `json:"ackAt"`
}

// CXSettings reads the settings (defaults when unset).
func (s *SQLiteStore) CXSettings(ctx context.Context) (CXSettings, error) {
	return readCXSettings(ctx, s.db)
}

func readCXSettings(ctx context.Context, q queryer) (CXSettings, error) {
	out := CXSettings{Channels: []string{}, Repos: []string{}, Days: CXDefaultDays, MinSample: CXDefaultMinSample}
	v, _, err := getSetting(ctx, q, settingCXEnabled)
	if err != nil {
		return out, err
	}
	out.Enabled = v == "1"
	for key, dst := range map[string]*int{settingCXDays: &out.Days, settingCXMinSample: &out.MinSample} {
		v, ok, err := getSetting(ctx, q, key)
		if err != nil {
			return out, err
		}
		if n, perr := strconv.Atoi(v); ok && perr == nil {
			*dst = n
		}
	}
	for key, dst := range map[string]*[]string{settingCXChannels: &out.Channels, settingCXRepos: &out.Repos} {
		v, ok, err := getSetting(ctx, q, key)
		if err != nil {
			return out, err
		}
		if ok {
			var list []string
			if json.Unmarshal([]byte(v), &list) == nil && list != nil {
				*dst = list
			}
		}
	}
	ack, ok, err := getSetting(ctx, q, settingCXAckAt)
	if ok {
		out.AckAt = &ack
	}
	return out, err
}

// NormalizeCXSettings trims, lower-cases repos and drops repeats.
func NormalizeCXSettings(v CXSettings) CXSettings {
	v.Channels = uniqueTrimmed(v.Channels, strings.ToUpper)
	v.Repos = uniqueTrimmed(v.Repos, func(s string) string {
		s = strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(s), "https://github.com/"), "/")
		return strings.TrimSuffix(s, ".git")
	})
	return v
}

func uniqueTrimmed(in []string, norm func(string) string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range in {
		v = norm(strings.TrimSpace(v))
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func validCXSettings(v CXSettings) error {
	switch {
	case v.Days < 1 || v.Days > CXMaxDays:
		return invalid("settings.bad_days", i18n.P("max", CXMaxDays))
	case v.MinSample < CXMinMinSample || v.MinSample > CXMaxMinSample:
		return invalid("cx.bad_min_sample", i18n.P("min", CXMinMinSample), i18n.P("max", CXMaxMinSample))
	case len(v.Channels) > CXMaxChannels:
		return invalid("cx.too_many_channels", i18n.P("max", CXMaxChannels))
	case len(v.Repos) > CXMaxRepos:
		return invalid("cx.too_many_repos", i18n.P("max", CXMaxRepos))
	case v.Enabled && len(v.Channels) == 0:
		return invalid("cx.channel_required")
	}
	for _, c := range v.Channels {
		if !ValidCXChannel(c) {
			return invalid("cx.bad_channel", i18n.P("channel", c))
		}
	}
	for _, r := range v.Repos {
		if !ValidCXRepo(r) {
			return invalid("cx.bad_repo", i18n.P("repo", r))
		}
	}
	return nil
}

// SetCXSettings validates and stores next (normalized; MinSample 0 keeps the
// current one), logs the change, and needs the notice confirmed (ack) the
// first time it is switched on.
func (s *SQLiteStore) SetCXSettings(ctx context.Context, next CXSettings, ack bool) (CXSettings, error) {
	next = NormalizeCXSettings(next)
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		before, err := readCXSettings(ctx, tx)
		if err != nil {
			return err
		}
		if next.MinSample == 0 {
			next.MinSample = before.MinSample
		}
		if err := validCXSettings(next); err != nil {
			return err
		}
		if next.Enabled && before.AckAt == nil && !ack {
			return invalid("cx.ack_required")
		}
		if next.Enabled && before.AckAt == nil {
			if err := putSetting(ctx, tx, settingCXAckAt, formatTime(s.now())); err != nil {
				return err
			}
		}
		channels, _ := json.Marshal(next.Channels)
		repos, _ := json.Marshal(next.Repos)
		for key, v := range map[string]string{settingCXEnabled: boolText(next.Enabled), settingCXDays: strconv.Itoa(next.Days),
			settingCXMinSample: strconv.Itoa(next.MinSample), settingCXChannels: string(channels), settingCXRepos: string(repos)} {
			if err := putSetting(ctx, tx, key, v); err != nil {
				return err
			}
		}
		next.AckAt, before.AckAt = nil, nil
		return s.logTuning(ctx, tx, TuningCX, before, next, "")
	})
	if err != nil {
		return CXSettings{}, err
	}
	return s.CXSettings(ctx)
}

// CXChannelLatest is the newest stored ts of a channel ("" when none) — the
// collector reads from there on.
func (s *SQLiteStore) CXChannelLatest(ctx context.Context, channelID string) (string, error) {
	var ts sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT ts FROM cx_feedback WHERE channel_id = ? ORDER BY CAST(ts AS REAL) DESC LIMIT 1`, channelID).Scan(&ts)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return ts.String, wrapErr("cx channel latest", err)
}
