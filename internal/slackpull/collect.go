package slackpull

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/store"
)

// Error codes stored in slack_pulls.error_code (the screen words them).
const (
	CodeDailyCap      = "daily_cap"
	CodeUnusableReply = "unusable_reply"
)

// CollectorErrors are the codes a collector may report for a member instead
// of messages; anything else is stored as "collector_error".
var CollectorErrors = map[string]bool{
	"slack_auth":           true, // the Slack token is missing, expired or refused
	"slack_rate_limited":   true,
	"slack_user_not_found": true,
	"slack_error":          true,
	"collector_error":      true,
	"payload_too_large":    true, // an upload part was refused as too large (413)
}

// MaxUploadBytes is the largest upload body (one part). Witems nginx allows 1m
// on /v1/collect/; the collector splits a member's messages into parts of at
// most CollectorPartBytes (900KB) of serialized JSON.
const (
	MaxUploadBytes     = 1 << 20
	CollectorPartBytes = 900 << 10
)

// openPartWindow: a continuation part must come within this time of the pull's start.
const openPartWindow = time.Hour

// Target is one member the collector reads: who and since when — nothing else
// about the member leaves the server.
type Target struct {
	MemberID  string `json:"memberId"`
	SlackUser string `json:"slackUser"` // Slack user id (U…/W…) — ids only (보안 검토 M1)
	Since     string `json:"since"`     // YYYY-MM-DD (local), the first day to read
	// Before (YYYY-MM-DD, local): read only days before this — the server
	// continues an earlier read that stopped at the cap (slack_resume). "" = through today.
	Before string `json:"before,omitempty"`
	// BeforeTS (Slack ts): within the Before day, read only messages older
	// than this — the oldest one this range has read (029). "" = the whole day.
	BeforeTS string `json:"beforeTs,omitempty"`
	// Chunks: how many reads of MaxMessages the collector may make for this
	// member in one run, each its own upload (and pull). 0 = one. A member
	// with an open range (되긁기·이어 받기) gets ResumeChunks.
	Chunks int `json:"chunks,omitempty"`
}

// ResumeChunks [제안값]: reads of MaxMessages per run for a member with an
// open range — 8 × 200 = 1600 messages; the 56-day backfill of a member who
// writes ~60 messages a day ends in 2–3 runs instead of ~18 [추정].
const ResumeChunks = 8

// Targets lists the members due for collection: none when switched off;
// members collected within the interval are skipped (팀원당 1회/주기), and so
// are members whose 슬랙 칸 is not a Slack user id (an old display name — the
// screen asks for the id). For the run of the running '지금 가져오기' request
// (requestID), the members it asks for are listed even within the interval.
func (s *Service) Targets(ctx context.Context, requestID string) ([]Target, error) {
	out := []Target{}
	set, err := s.Store.SlackSettings(ctx)
	if err != nil || !set.Enabled {
		return out, err
	}
	targets, err := s.Store.SlackTargets(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	run := s.running(ctx, requestID)
	for _, t := range targets {
		w := s.windowFor(ctx, t.MemberID, set, now)
		forced := w.resume != nil || run != nil && run.covers(t.MemberID)
		if (!forced && pulledWithin(t, now, set.IntervalHours)) || !ValidUserID(t.SlackName) {
			continue
		}
		tg := Target{MemberID: t.MemberID, SlackUser: strings.TrimSpace(t.SlackName), Since: w.since, Before: w.before, BeforeTS: w.beforeTS}
		if w.resume != nil {
			tg.Chunks = ResumeChunks
		}
		out = append(out, tg)
	}
	return out, nil
}

// window is what to read for a member: the setting's last days, or the open
// resume's range (되긁기 56일, a read that stopped at the cap, a failed read).
type window struct {
	since  string // YYYY-MM-DD (local), the first day
	before string // YYYY-MM-DD, read only days before ("" = through today)
	// beforeTS: within the before day, only messages older than this (029)
	beforeTS string
	days     int // days from since to now (the period check of the messages)
	resume   *store.SlackResume
}

// windowFor: an open resume is read in every run until it is read to the end
// — also within the interval, also in a regular run (다음 실행에서 이어 받기).
func (s *Service) windowFor(ctx context.Context, memberID string, set store.SlackSettings, now time.Time) window {
	r, err := s.Store.SlackResumeOf(ctx, memberID)
	if err != nil {
		logf("slackpull: slack resume: %v", err)
	}
	if r == nil {
		return window{since: now.Local().AddDate(0, 0, -set.Days).Format("2006-01-02"), days: set.Days}
	}
	w := window{since: r.Since(), resume: r, days: r.Days}
	if first, err := time.ParseInLocation("2006-01-02", w.since, time.Local); err == nil {
		w.days = max(int(now.Sub(first).Hours()/24)+1, 1)
	}
	if r.ReadBefore != nil {
		w.before = *r.ReadBefore
		if r.ReadBeforeTS != nil {
			w.beforeTS = *r.ReadBeforeTS
		}
	}
	return w
}

func pulledWithin(t store.SlackTarget, now time.Time, hours int) bool {
	if t.LastPullAt == nil {
		return false
	}
	last, err := time.Parse(store.TimeLayout, *t.LastPullAt)
	return err == nil && now.Sub(last) < time.Duration(hours)*time.Hour
}

// Upload is one part of a member's result of a collector run. A member's
// messages may come in several parts (each body ≤ MaxUploadBytes): the first
// part has no PullID, later parts carry the PullID of the first part's
// receipt and the same RunID; every part but the last sets More. Extraction
// runs once, after the last part.
type Upload struct {
	RunID    string     `json:"runId"`
	MemberID string     `json:"memberId"`
	PullID   string     `json:"pullId,omitempty"`
	More     bool       `json:"more,omitempty"`
	Messages []Incoming `json:"messages"`
	// Error: the collector could not read this member (CollectorErrors); Messages is then empty. It closes the pull.
	Error string `json:"error"`
	// Next (last part only, YYYY-MM-DD): the read stopped at the cap with
	// older messages left; the next run reads the days before Next. "" = read to the end.
	Next string `json:"next,omitempty"`
	// NextTS (with Next): the oldest message time this read reached; the next
	// read skips results at or after it (029). "" = continue by the day only.
	NextTS string `json:"nextTs,omitempty"`
}

// Receipt is what the server kept of an upload.
type Receipt struct {
	PullID  string `json:"pullId"`
	Fetched int    `json:"fetched"`
	New     int    `json:"new"`
	Skipped int    `json:"skipped"`
	Dropped int    `json:"dropped"`
}

var runIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// Receive stores one member's upload as a pull and queues candidate
// extraction for the new messages in the background (one model call per
// pull, within the daily cap). Messages are checked again here: DMs, group
// DMs, other authors, outside the period or the shape are dropped. A member
// collected within the interval is refused (ErrNotDue); the interval check
// and the daily cap are counted in a transaction with their write.
func (s *Service) Receive(ctx context.Context, up Upload) (Receipt, error) {
	set, err := s.Store.SlackSettings(ctx)
	if err != nil {
		return Receipt{}, err
	}
	if !set.Enabled {
		return Receipt{}, ErrDisabled
	}
	userID, ok := s.targetUser(ctx, up.MemberID)
	if !ok {
		return Receipt{}, ErrNotTarget
	}
	now := s.now()
	runID := up.RunID
	if !runIDPattern.MatchString(runID) {
		runID = store.NewID(now)
	}
	w := s.windowFor(ctx, up.MemberID, set, now)
	set.Days = w.days
	id, kept, err := s.openPull(ctx, up, runID, set, w.resume != nil, now)
	if err != nil {
		return Receipt{}, err
	}
	res, fresh := s.keep(ctx, id, set, up, userID, kept, now)
	final := !up.More || up.Error != ""
	if err := s.Store.AddSlackPullCounts(ctx, id, res, final); err != nil {
		return Receipt{PullID: id}, err
	}
	receipt := Receipt{PullID: id, Fetched: res.Fetched, New: len(fresh), Skipped: res.Skipped, Dropped: res.Dropped}
	if !final {
		return receipt, nil
	}
	if err := s.resumeAfter(ctx, up, w); err != nil {
		return receipt, err
	}
	p, err := s.Store.GetSlackPull(ctx, id)
	if err != nil {
		return receipt, err
	}
	switch {
	case p.New == 0 || p.ErrorCode != nil:
	case w.resume != nil && w.resume.Reason == store.ResumeBackfill:
		// 되긁기 묶음은 글만 저장하고, 뽑기는 그 주를 다 받은 뒤 주 단위로 한 번(extractWeeks).
		if err := s.Store.DeferSlackPull(ctx, id); err != nil {
			return receipt, err
		}
	default:
		reserved, err := s.Store.ReserveSlackExtraction(ctx, id, startOfDay(now), set.DailyCap)
		if err != nil {
			return receipt, err
		}
		if reserved {
			s.extractLater(id) // at the cap the messages stay; '다시 뽑기' later
		}
	}
	s.extractWeeks(ctx, up.MemberID, runID, set)
	return receipt, nil
}

// openPull starts the member's pull (first part, interval checked) or finds
// the open pull a later part belongs to: same member, collector trigger, same
// run, not closed, no error, started within openPartWindow. kept is how many
// messages the pull already holds (the MaxMessages cap counts all parts).
func (s *Service) openPull(ctx context.Context, up Upload, runID string, set store.SlackSettings, resume bool, now time.Time) (string, int, error) {
	if up.PullID == "" {
		in := store.NewSlackPull{RunID: runID, MemberID: up.MemberID, Trigger: store.TriggerCollector, Days: set.Days}
		interval := time.Duration(set.IntervalHours) * time.Hour
		if run := s.running(ctx, up.RunID); resume || run != nil && run.covers(up.MemberID) {
			interval = 0 // 이어 받기와 '지금 가져오기' 의 실행(runId = 요청 id)은 주기를 기다리지 않는다
		}
		id, err := s.Store.StartCollectorPull(ctx, in, interval)
		if errors.Is(err, store.ErrSlackNotDue) {
			return "", 0, ErrNotDue
		}
		return id, 0, err
	}
	p, err := s.Store.GetSlackPull(ctx, up.PullID)
	if errors.Is(err, store.ErrNotFound) {
		return "", 0, ErrBadPart
	}
	if err != nil {
		return "", 0, err
	}
	started, perr := time.Parse(store.TimeLayout, p.StartedAt)
	if p.MemberID != up.MemberID || p.Trigger != store.TriggerCollector || p.RunID != up.RunID || p.FinishedAt != nil ||
		p.ErrorCode != nil || p.Called || perr != nil || now.Sub(started) > openPartWindow {
		return "", 0, ErrBadPart
	}
	return p.ID, p.Fetched, nil
}

// resumeAfter keeps what is left of the member's range after the last part:
//   - read to the end (no Next, no error): the open range closes;
//   - stopped at the cap (Next): the range continues before Next — the open
//     one moves back, or a new one opens for the regular read's days;
//   - failed (rate limit, Slack error …): the open range stays as it is, or a
//     new one opens so the next run reads again (not after the interval);
//     a member Slack does not know (slack_user_not_found) closes it.
func (s *Service) resumeAfter(ctx context.Context, up Upload, w window) error {
	switch {
	case up.Error == "slack_user_not_found":
		if w.resume != nil {
			return s.Store.CloseSlackResume(ctx, up.MemberID)
		}
	case up.Error != "":
		if w.resume == nil {
			return s.Store.OpenSlackResume(ctx, up.MemberID, store.ResumeRetry, w.days, nil, "")
		}
	case validNext(up.Next, up.NextTS, w):
		ts := up.NextTS
		if !tsPattern.MatchString(ts) {
			ts = ""
		}
		if w.resume == nil {
			return s.Store.OpenSlackResume(ctx, up.MemberID, store.ResumeCap, w.days, &up.Next, ts)
		}
		return s.Store.AdvanceSlackResume(ctx, up.MemberID, up.Next, ts)
	case w.resume != nil:
		return s.Store.CloseSlackResume(ctx, up.MemberID)
	}
	return nil
}

// validNext: the read moved back inside the range — Next is a day after the
// range's first day and before its current end, or the same end day with a
// NextTS older than the current one. Anything else (no day, out of the
// range, no progress) means the read reached the end.
func validNext(next, nextTS string, w window) bool {
	if _, err := time.Parse("2006-01-02", next); err != nil || next <= w.since {
		return false
	}
	switch {
	case w.before == "" || next < w.before:
		return true
	case next == w.before:
		return tsPattern.MatchString(nextTS) && (w.beforeTS == "" || TSBefore(nextTS, w.beforeTS))
	}
	return false
}

// TSBefore: Slack ts a is older than b (seconds, then the fraction as digits —
// float64 cannot hold the 16 digits of a ts exactly).
func TSBefore(a, b string) bool {
	as, af, _ := strings.Cut(a, ".")
	bs, bf, _ := strings.Cut(b, ".")
	if len(as) != len(bs) {
		return len(as) < len(bs)
	}
	if as != bs {
		return as < bs
	}
	width := max(len(af), len(bf))
	return af+strings.Repeat("0", width-len(af)) < bf+strings.Repeat("0", width-len(bf))
}

// targetUser is the member's Slack user id when the member is a collection target.
func (s *Service) targetUser(ctx context.Context, memberID string) (string, bool) {
	targets, err := s.Store.SlackTargets(ctx)
	if err != nil {
		return "", false
	}
	for _, t := range targets {
		if t.MemberID == memberID && ValidUserID(t.SlackName) {
			return strings.TrimSpace(t.SlackName), true
		}
	}
	return "", false
}

// keep checks and stores the messages (only those written by userID); kept
// messages already in the pull count toward MaxMessages.
func (s *Service) keep(ctx context.Context, pullID string, set store.SlackSettings, up Upload, userID string, kept int, now time.Time) (store.SlackPullResult, []store.SlackMessage) {
	if up.Error != "" {
		code := up.Error
		if !CollectorErrors[code] {
			code = "collector_error"
		}
		return store.SlackPullResult{ErrorCode: code}, nil
	}
	checked := CheckMessages(up.Messages, userID, now, set.Days)
	if room := max(MaxMessages-kept, 0); len(checked.Messages) > room {
		checked.Dropped["too_many"] += len(checked.Messages) - room
		checked.Messages = checked.Messages[:room]
	}
	fresh, err := s.Store.SaveSlackMessages(ctx, pullID, up.MemberID, checked.Messages)
	if err != nil {
		logf("slackpull: save messages: %v", err)
		return store.SlackPullResult{ErrorCode: "store"}, nil
	}
	return store.SlackPullResult{Fetched: len(checked.Messages), New: len(fresh), Skipped: len(checked.Messages) - len(fresh),
		Dropped: checked.DroppedCount()}, fresh
}

// extractLater runs the extraction of a pull in the background, so the
// collector's upload returns at once. Failures are recorded on the pull row.
func (s *Service) extractLater(pullID string) {
	base := s.Base
	if base == nil {
		base = context.Background()
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if _, err := s.Extract(base, pullID); err != nil && !isRecorded(err) {
			logf("slackpull: extract %s: %v", pullID, err)
		}
	}()
}

// startOfDay is local midnight (하루 상한은 서버의 날짜 기준).
func startOfDay(t time.Time) time.Time {
	y, m, d := t.Local().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

// isRecorded: the extraction failure is already on the pull row (hold,
// block, model failure, unusable reply).
func isRecorded(err error) bool {
	var hold *aisend.HoldError
	var blocked *aisend.BlockedError
	return errors.As(err, &hold) || errors.As(err, &blocked) || errors.Is(err, ErrUnusableExtraction) || aisend.IsModelError(err)
}
