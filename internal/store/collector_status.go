package store

import (
	"context"
	"database/sql"
	"time"
)

// 맥 수집기 작업 상태: 수집기는 부를 때마다 머리글로 어느 실행인지(hourly = 1시간 작업, check = 5분 확인)를,
// 1시간 실행은 5분 확인 작업(launchd io.github.forgen-team.chiron.collect.check)이 설치돼 올라가 있는지(ok | missing)를 알린다.
// 화면은 이것으로 '맥 수집기 작업을 다시 설치해야 해요' 안내와 요청이 안 받힌 이유를 사실대로 보인다.

const (
	settingCollectorCheckAt    = "collector_check_seen_at"    // 5분 확인이 마지막으로 부른 때
	settingCollectorHourlyAt   = "collector_hourly_seen_at"   // 1시간 작업이 마지막으로 부른 때
	settingCollectorCheckAgent = "collector_check_agent"      // 1시간 작업이 본 5분 확인 작업: ok | missing
	settingCollectorAgentAt    = "collector_check_agent_seen" // 그 값을 받은 때
	// collectorNoteEvery: the same run's time is written at most this often (a run makes many calls).
	collectorNoteEvery = time.Minute
)

// Collector run kinds and check agent states (the collector's request headers).
const (
	CollectorRunHourly = "hourly"
	CollectorRunCheck  = "check"
	CheckAgentOK       = "ok"
	CheckAgentMissing  = "missing"
)

// CollectorStatus is GET /v1/slack/collector: what the screens know about the Mac collector's jobs.
type CollectorStatus struct {
	// Collector: a collector token exists.
	Collector bool `json:"collector"`
	// LastSeenAt: the collector's last call of any kind (the token's last use).
	LastSeenAt *string `json:"lastSeenAt"`
	// LastCheckAt / LastHourlyAt: the last call of the 5-minute check / the hourly job (collectors that say so).
	LastCheckAt  *string `json:"lastCheckAt"`
	LastHourlyAt *string `json:"lastHourlyAt"`
	// CheckAgent: what the last hourly run saw of the 5-minute check job — ok, missing, or nil (not said yet).
	CheckAgent *string `json:"checkAgent"`
}

// NoteCollectorRun records which job called (hourly | check) and, from an hourly run, the check job's state.
// Unknown values are ignored (an older collector sends no headers).
func (s *SQLiteStore) NoteCollectorRun(ctx context.Context, run, checkAgent string) error {
	key := map[string]string{CollectorRunHourly: settingCollectorHourlyAt, CollectorRunCheck: settingCollectorCheckAt}[run]
	if key == "" {
		return nil
	}
	now := s.now()
	stamp := formatTime(now)
	return s.inTx(ctx, func(tx *sql.Tx) error {
		last, _, err := getSetting(ctx, tx, key)
		if err != nil {
			return err
		}
		if at, err := time.Parse(TimeLayout, last); err != nil || now.Sub(at) >= collectorNoteEvery {
			if err := putSetting(ctx, tx, key, stamp); err != nil {
				return err
			}
		}
		if run != CollectorRunHourly || (checkAgent != CheckAgentOK && checkAgent != CheckAgentMissing) {
			return nil
		}
		if err := putSetting(ctx, tx, settingCollectorCheckAgent, checkAgent); err != nil {
			return err
		}
		return putSetting(ctx, tx, settingCollectorAgentAt, stamp)
	})
}

// CollectorStatus reads the collector token's last use and the jobs' notes.
func (s *SQLiteStore) CollectorStatus(ctx context.Context) (CollectorStatus, error) {
	var out CollectorStatus
	tok, err := s.ActiveCollectorToken(ctx)
	if err != nil {
		return out, err
	}
	if tok != nil {
		out.Collector, out.LastSeenAt = true, tok.LastUsedAt
	}
	read := func(key string) (*string, error) {
		v, ok, err := getSetting(ctx, s.db, key)
		if err != nil || !ok || v == "" {
			return nil, err
		}
		return &v, nil
	}
	if out.LastCheckAt, err = read(settingCollectorCheckAt); err != nil {
		return out, err
	}
	if out.LastHourlyAt, err = read(settingCollectorHourlyAt); err != nil {
		return out, err
	}
	out.CheckAgent, err = read(settingCollectorCheckAgent)
	// A 5-minute check heard after the hourly run said 'missing' means it was installed since.
	if err == nil && out.CheckAgent != nil && *out.CheckAgent == CheckAgentMissing && out.LastCheckAt != nil {
		if since, _ := read(settingCollectorAgentAt); since != nil && *out.LastCheckAt > *since {
			ok := CheckAgentOK
			out.CheckAgent = &ok
		}
	}
	return out, err
}
