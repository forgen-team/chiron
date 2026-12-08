package store

import (
	"context"
	"fmt"
)

// 맥 알림(v5 ⑦): 수집기가 09:00 에 하루 요약(챙길 사람 수 · 오늘 1:1 · 바뀐 약속)을 맥 알림으로 띄운다.
// 켜고 끄기는 연결 화면(settings 키 하나, 기본 꺼짐). 요약은 수만 — 팀원 이름은 넣지 않는다(잠금 화면에 보임).
const settingNotifyDaily = "notify_daily_summary"

// NotifySettings is GET/PUT /v1/notify/settings.
type NotifySettings struct {
	DailySummary bool `json:"dailySummary"`
}

// Daily summary reasons when there is nothing to send.
const (
	DailySummaryOff   = "off"   // 연결 화면에서 꺼 둠 — 수집기는 오늘 보냈다고 적지 않는다(켜면 그날 바로 옴)
	DailySummaryEmpty = "empty" // 켜져 있지만 세 수가 모두 0 — 수집기는 오늘 것으로 끝낸다
)

// DailySummary is GET /v1/collect/daily-summary: counts only, never names.
type DailySummary struct {
	Send      bool   `json:"send"`
	Reason    string `json:"reason,omitempty"`
	Date      string `json:"date,omitempty"` // YYYY-MM-DD (Asia/Seoul, 이번 주와 같은 날)
	Care      int    `json:"care"`           // 챙길 사람
	OneOnOnes int    `json:"oneOnOnes"`      // 오늘 1:1
	Promises  int    `json:"promises"`       // 바뀐 약속(약속 따라가기)
}

// NotifySettings reads the 맥 알림 switch (off unless turned on).
func (s *SQLiteStore) NotifySettings(ctx context.Context) (NotifySettings, error) {
	v, _, err := getSetting(ctx, s.db, settingNotifyDaily)
	if err != nil {
		return NotifySettings{}, err
	}
	return NotifySettings{DailySummary: v == "on"}, nil
}

// SetNotifySettings saves the 맥 알림 switch.
func (s *SQLiteStore) SetNotifySettings(ctx context.Context, next NotifySettings) (NotifySettings, error) {
	v := "off"
	if next.DailySummary {
		v = "on"
	}
	if err := putSetting(ctx, s.db, settingNotifyDaily, v); err != nil {
		return NotifySettings{}, err
	}
	return next, nil
}

// DailySummary counts today's 이번 주 for the Mac notification. Off → nothing to send
// (the week is not computed at all).
func (s *SQLiteStore) DailySummary(ctx context.Context) (DailySummary, error) {
	set, err := s.NotifySettings(ctx)
	if err != nil {
		return DailySummary{}, err
	}
	if !set.DailySummary {
		return DailySummary{Reason: DailySummaryOff}, nil
	}
	w, err := s.Week(ctx)
	if err != nil {
		return DailySummary{}, fmt.Errorf("daily summary: %w", err)
	}
	d := DailySummary{Date: w.Today, Care: len(w.Care), OneOnOnes: len(w.OneOnOnes), Promises: len(w.Tracked)}
	if d.Care+d.OneOnOnes+d.Promises == 0 {
		d.Reason = DailySummaryEmpty
		return d, nil
	}
	d.Send = true
	return d, nil
}
