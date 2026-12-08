package collector

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/slackpull"
)

// Collection limits [제안값]: 5 pages × 100 per member, at most slackpull.MaxMessages kept.
const maxPages = 5

// Summary is one run, for the one-line log (counts only — no names, no text).
type Summary struct {
	Targets, Uploaded, Failed int
	// People is the directory refresh when it was due (nil = not due);
	// PeopleError is its error code when it failed.
	People      *PeopleSummary
	PeopleError string
	// MemberError is the first member's error code of the run ("" = none).
	MemberError string
}

// collect reads every target and uploads its messages (or its error code),
// then refreshes the Slack directory and mention counts when the server says
// they are due.
//
// requestID is the '지금 가져오기' request this run carries out ("" = regular run).
func collect(ctx context.Context, chiron *Chiron, slack *Slack, runID string, now time.Time, requestID string) (Summary, error) {
	targets, due, err := chiron.Targets(ctx, requestID)
	if err != nil {
		return Summary{}, err
	}
	sum := Summary{Targets: len(targets)}
	// 한 바퀴에 팀원마다 MaxMessages 까지. 이어 받는 팀원(Chunks)은 남은 글이 있으면 같은 실행에서
	// 다음 바퀴를 돈다 — 바퀴마다 올림(pull)이 따로라 pull 당 상한·후보 뽑기는 그대로다.
	todo := targets
	for round := 0; len(todo) > 0; round++ {
		reads := readMembers(ctx, slack, todo, round > 0)
		var more []slackpull.Target
		for i, t := range todo {
			r := reads[i]
			sent, err := uploadMember(ctx, chiron, runID, t.MemberID, r.msgs, r.code, r.next, r.nextTS)
			if errors.Is(err, ErrChironToken) || errors.Is(err, ErrChironOff) {
				return sum, err
			}
			if err != nil || r.code != "" {
				if sum.MemberError == "" {
					sum.MemberError = r.code
					if r.code == "" {
						sum.MemberError = "collector_error"
					}
				}
				sum.Failed++
				continue
			}
			sum.Uploaded += sent
			if r.next != "" && round+1 < max(t.Chunks, 1) {
				t.Before, t.BeforeTS = r.next, r.nextTS
				more = append(more, t)
			}
		}
		todo = more
	}
	if !due.Due {
		return sum, nil
	}
	people, err := syncPeople(ctx, chiron, slack, runID, now, due.Days)
	if errors.Is(err, ErrChironToken) || errors.Is(err, ErrChironOff) {
		return sum, err
	}
	sum.People = &people
	var se *SlackError
	switch {
	case errors.As(err, &se):
		sum.PeopleError = se.Code
	case err != nil:
		sum.PeopleError = "upload_error"
	}
	return sum, nil
}

// uploadMember sends one member's messages in parts of at most
// slackpull.CollectorPartBytes serialized JSON (Witems nginx allows 1m): the
// first part opens the pull, later parts carry its pullId, every part but the
// last sets more. A 413 is recorded on the server as payload_too_large.
//
// next (the cap stopped the read) goes on the last part: the server keeps it
// so the next run reads the days before it.
func uploadMember(ctx context.Context, chiron *Chiron, runID, memberID string, msgs []slackpull.Incoming, code, next, nextTS string) (int, error) {
	base := slackpull.Upload{RunID: runID, MemberID: memberID, Messages: []slackpull.Incoming{}, Error: code}
	if code != "" {
		_, err := chiron.Upload(ctx, base)
		return 0, err
	}
	parts, err := splitParts(base, msgs, slackpull.CollectorPartBytes)
	if err != nil {
		return 0, err
	}
	parts[len(parts)-1].Next, parts[len(parts)-1].NextTS = next, nextTS
	sent := 0
	for i, part := range parts {
		part.More = i < len(parts)-1
		receipt, err := chiron.Upload(ctx, part)
		if errors.Is(err, ErrTooLarge) {
			fail := slackpull.Upload{RunID: runID, MemberID: memberID, PullID: base.PullID, Messages: []slackpull.Incoming{}, Error: "payload_too_large"}
			if _, ferr := chiron.Upload(ctx, fail); ferr != nil {
				return sent, ferr
			}
			return sent, err
		}
		if err != nil {
			return sent, err
		}
		if i == 0 {
			base.PullID = receipt.PullID
			for j := range parts[1:] {
				parts[j+1].PullID = receipt.PullID
			}
		}
		sent += len(part.Messages)
	}
	return sent, nil
}

// splitParts packs msgs, in order, into uploads whose JSON body (with "more"
// and a pull id set, the largest form) stays within limit. The body size is
// the empty upload plus each message's JSON and a comma. One message alone is
// far smaller than the limit (4000 runes); if one is not, it fails.
func splitParts(base slackpull.Upload, msgs []slackpull.Incoming, limit int) ([]slackpull.Upload, error) {
	empty := base
	empty.Messages, empty.More, empty.PullID = []slackpull.Incoming{}, true, strings.Repeat("0", 26)
	head, err := json.Marshal(empty)
	if err != nil {
		return nil, err
	}
	parts := []slackpull.Upload{}
	cur, size := []slackpull.Incoming{}, len(head)
	for _, m := range msgs {
		b, err := json.Marshal(m)
		if err != nil {
			return nil, err
		}
		add := len(b) + 1 // the comma (one too many for the first item: a safe overestimate)
		if len(head)+add > limit {
			return nil, ErrTooLarge
		}
		if size+add > limit {
			part := base
			part.Messages = cur
			parts = append(parts, part)
			cur, size = []slackpull.Incoming{}, len(head)
		}
		cur = append(cur, m)
		size += add
	}
	part := base
	part.Messages = cur
	return append(parts, part), nil
}

// memberRead is one member's read in a run.
type memberRead struct {
	t     slackpull.Target
	user  string
	query string
	msgs  []slackpull.Incoming
	code  string // the member's error code ("" = read)
	// end: Slack has no more results for the query; oldest is the oldest
	// match read (kept or not, not skipped), for the continuation point.
	end    bool
	oldest string
	// skipped: results at or after t.BeforeTS — read before in this range.
	skipped int
	next    string
	nextTS  string
}

// readMembers searches every target's messages since t.Since (and before
// t.Before, when the server continues an earlier read) by the member's Slack
// user id and keeps channel messages the member wrote: DMs, group DMs, bot
// messages and other authors are dropped here (and again on the server).
//
// Members are read page by page in turn (page 1 of everyone, then page 2 …),
// so a slow or failing member does not use up the run before the others are
// read. A member stops at slackpull.MaxMessages kept or maxPages; when results
// remain, next (and nextTS) is where the next read continues. checked: the
// members were looked up (users.info) in an earlier round of this run.
func readMembers(ctx context.Context, slack *Slack, targets []slackpull.Target, checked bool) []memberRead {
	reads := make([]memberRead, len(targets))
	for i, t := range targets {
		reads[i] = startRead(ctx, slack, t, checked)
	}
	for page := 1; page <= maxPages; page++ {
		for i := range reads {
			r := &reads[i]
			if r.code != "" || r.end || len(r.msgs) >= slackpull.MaxMessages {
				continue
			}
			readPage(ctx, slack, r, page)
		}
	}
	for i := range reads {
		r := &reads[i]
		if r.code == "" && !r.end {
			r.next, r.nextTS = continueAt(r)
		}
	}
	return reads
}

// continueAt is where the next read of the member continues: before the day
// after the oldest message read, skipping results at or after that message
// (so the rest of its day is read without counting what was read). When every
// result was skipped (a day with more than a read's pages of read messages),
// it moves to the start of that day so the read always goes on. "" = nothing
// is left inside the range.
func continueAt(r *memberRead) (string, string) {
	next, ts := "", r.oldest
	switch {
	case r.oldest != "":
		next = tsDay(r.oldest).AddDate(0, 0, 1).Format("2006-01-02")
		if r.t.Before != "" && next > r.t.Before {
			next = r.t.Before
		}
	case r.skipped > 0 && r.t.BeforeTS != "":
		next, ts = tsDay(r.t.BeforeTS).Format("2006-01-02"), ""
	default:
		return "", ""
	}
	if next <= r.t.Since {
		return "", ""
	}
	return next, ts
}

// tsDay is the local day of a Slack ts.
func tsDay(ts string) time.Time {
	sec, _, _ := strings.Cut(ts, ".")
	n, _ := strconv.ParseInt(sec, 10, 64)
	return time.Unix(n, 0).In(time.Local)
}

// startRead checks the member (users.info) and builds the search query.
func startRead(ctx context.Context, slack *Slack, t slackpull.Target, checked bool) memberRead {
	r := memberRead{t: t, user: strings.TrimSpace(t.SlackUser), msgs: []slackpull.Incoming{}}
	since, err := time.ParseInLocation("2006-01-02", t.Since, time.Local)
	if err != nil || !slackpull.ValidUserID(r.user) || t.Before != "" && !validDay(t.Before) || t.BeforeTS != "" && !validTS(t.BeforeTS) {
		r.code = "collector_error"
		return r
	}
	if !checked {
		info, err := slack.UserInfo(ctx, r.user)
		if err != nil {
			r.code = codeOf(err)
			return r
		}
		if info.IsBot || info.Deleted || info.ID != r.user {
			r.code = "slack_user_not_found"
			return r
		}
	}
	// Slack search's after: and before: are exclusive, so after: is one more day back.
	r.query = "from:<@" + r.user + "> after:" + since.AddDate(0, 0, -1).Format("2006-01-02")
	if t.Before != "" {
		r.query += " before:" + t.Before
	}
	return r
}

// readPage reads one result page of the member (newest first).
func readPage(ctx context.Context, slack *Slack, r *memberRead, page int) {
	res, err := slack.SearchMessages(ctx, r.query, page)
	if err != nil {
		r.code, r.msgs = codeOf(err), nil
		return
	}
	used := 0
	for _, m := range res.Matches {
		if len(r.msgs) >= slackpull.MaxMessages {
			break
		}
		used++
		if !validTS(m.TS) {
			continue
		}
		if r.t.BeforeTS != "" && !slackpull.TSBefore(m.TS, r.t.BeforeTS) {
			r.skipped++ // read before in this range: not counted toward the cap
			continue
		}
		if r.oldest == "" || slackpull.TSBefore(m.TS, r.oldest) {
			r.oldest = m.TS
		}
		if keep(m, r.user) {
			r.msgs = append(r.msgs, slackpull.Incoming{TS: m.TS, User: m.User, ChannelID: m.Channel.ID, ChannelName: m.Channel.Name,
				IsIM: m.Channel.IsIM, IsMPIM: m.Channel.IsMPIM, Text: m.Text, Permalink: m.Permalink})
		}
	}
	r.end = page >= res.Pages && used == len(res.Matches)
}

func validDay(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// validTS: a Slack message ts (seconds.fraction).
func validTS(s string) bool { return tsShape.MatchString(s) }

var tsShape = regexp.MustCompile(`^[0-9]{9,11}\.[0-9]{1,9}$`)

// keep: a channel message written by userID — not a DM, group DM, bot
// message or someone else's message. userID is always required.
func keep(m Match, userID string) bool {
	switch {
	case userID == "" || m.User != userID:
		return false
	case m.Channel.IsIM || m.Channel.IsMPIM || slackpull.IsDM(m.Channel.ID, m.Channel.Name, m.Permalink):
		return false
	case m.BotID != "" || m.Subtype == "bot_message":
		return false
	}
	return true
}

func codeOf(err error) string {
	var se *SlackError
	if errors.As(err, &se) {
		return se.Code
	}
	return "slack_error"
}
