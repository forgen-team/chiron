package slackpull

import (
	"context"
	"time"

	"github.com/forgen-team/chiron/internal/store"
)

// 되긁기 글의 주 단위 뽑기(결정 18, 2026-12-03). 되긁기 묶음 pull 은 글만 저장하고(deferred),
// 되긁기 범위를 7일씩 나눈 주마다 그 주를 다 받으면(이어 받는 지점이 그 주 첫날 이전으로 갔거나
// 되긁기가 끝남) 그 주의 글을 주 pull 로 모아 한 번 뽑는다. 56일이면 8주 — 8번(한 주가
// store.SlackWeekMaxRunes 를 넘으면 그 주만 나뉜다). 한 번 뽑기의 근거 상한(extract.MaxCandidates)은 그대로.
//
// 하루 상한(DailyCap)은 그대로 두고, 평소 뽑기 몫으로 팀원 수만큼을 남긴다: 오늘 부른 수 +
// 그 몫이 상한에 닿으면 그 주는 미뤄 두었다가 그 팀원의 다음 올림 때 다시 본다.

// extractWeeks makes and extracts the member's backfill weeks that are read
// to the end. Failures are logged (the messages stay deferred and are tried
// again with the member's next upload).
func (s *Service) extractWeeks(ctx context.Context, memberID, runID string, set store.SlackSettings) {
	bf, done, err := s.Store.LastSlackBackfill(ctx, memberID)
	if err != nil || bf == nil {
		if err != nil {
			logf("slackpull: backfill weeks: %v", err)
		}
		return
	}
	opened, err := time.Parse(store.TimeLayout, bf.OpenedAt)
	if err != nil {
		return
	}
	now := s.now()
	finished := done != nil || now.Sub(opened) >= store.SlackResumeWindow
	reserve, err := s.targetCount(ctx)
	if err != nil {
		logf("slackpull: backfill weeks: %v", err)
		return
	}
	var ids []string
	for _, wk := range backfillWeeks(opened, bf.Days) {
		if !finished && (wk.last || bf.ReadBefore == nil || *bf.ReadBefore > wk.firstDay) {
			continue // 그 주를 아직 다 받지 않았다(가장 오래된 주는 되긁기가 끝나야)
		}
		calls, err := s.Store.SlackCallsSince(ctx, startOfDay(now))
		if err != nil {
			logf("slackpull: backfill weeks: %v", err)
			break
		}
		room := set.DailyCap - reserve - calls
		if room <= 0 {
			break
		}
		made, err := s.Store.MakeSlackWeek(ctx, memberID, runID, wk.from, wk.to, room)
		if err != nil {
			logf("slackpull: backfill week: %v", err)
			break
		}
		for _, id := range made {
			reserved, err := s.Store.ReserveSlackExtraction(ctx, id, startOfDay(now), set.DailyCap)
			if err != nil {
				logf("slackpull: backfill week: %v", err)
				continue
			}
			if reserved {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) > 0 {
		s.extractInTurn(ids)
	}
}

// week is one 7-day part of a backfill range: [from, to) local; zero = open end.
type week struct {
	from, to time.Time
	firstDay string // YYYY-MM-DD of the week's real first day
	last     bool   // the oldest week (it also takes the range's first day and anything older)
}

// backfillWeeks splits the range read back from the opening day into weeks,
// newest first: the newest has no end (messages read after the opening day),
// the oldest has no start (the range's first day and the period check's slack).
func backfillWeeks(opened time.Time, days int) []week {
	y, m, d := opened.Local().Date()
	end := time.Date(y, m, d+1, 0, 0, 0, 0, time.Local)
	n := max((days+6)/7, 1)
	out := make([]week, n)
	for k := range n {
		from, to := end.AddDate(0, 0, -7*(k+1)), end.AddDate(0, 0, -7*k)
		out[k] = week{from: from, to: to, firstDay: from.Format("2006-01-02"), last: k == n-1}
		if k == 0 {
			out[k].to = time.Time{}
		}
		if out[k].last {
			out[k].from = time.Time{}
		}
	}
	return out
}

// extractInTurn runs the week extractions one after another in the
// background (not eight model calls at once). Each one ends like any pull's
// extraction, with the automatic apply when it is on.
func (s *Service) extractInTurn(ids []string) {
	base := s.Base
	if base == nil {
		base = context.Background()
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for _, id := range ids {
			if _, err := s.Extract(base, id); err != nil && !isRecorded(err) {
				logf("slackpull: extract week %s: %v", id, err)
			}
		}
	}()
}
