package slackpull

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/store"
)

// Contract limits [제안값,].
const (
	// MaxMessages is the most messages kept from one member's upload (newest first from the collector).
	MaxMessages     = 200
	maxMessageRunes = 4000
	maxChannelRunes = 80
	// periodSlack lets a message posted just before the period start count (clock/time zone edges).
	periodSlack = 24 * time.Hour
)

// Incoming is one message as the collector uploads it.
type Incoming struct {
	TS          string `json:"ts"`
	User        string `json:"user"` // author's Slack user id — must be the member's
	ChannelID   string `json:"channelId"`
	ChannelName string `json:"channelName"`
	IsIM        bool   `json:"isIm"`   // Slack channel.is_im
	IsMPIM      bool   `json:"isMpim"` // Slack channel.is_mpim
	Text        string `json:"text"`
	Permalink   string `json:"permalink"`
}

var (
	tsPattern = regexp.MustCompile(`^[0-9]{9,11}\.[0-9]{1,9}$`)
	// channelIDPattern: a Slack conversation id (C… public, G… private/legacy, D… DM).
	channelIDPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{6,20}$`)
	// /archives/<conversation id>/p<ts> — a D… id there is a DM link.
	dmArchive = regexp.MustCompile(`/archives/D[A-Z0-9]{6,}(/|$)`)
	// userIDPattern: a Slack user id (U…, or W… on Enterprise Grid).
	userIDPattern = regexp.MustCompile(`^[UW][A-Z0-9]{6,20}$`)
)

// Checked is the result of one upload.
type Checked struct {
	Messages []store.SlackMessage
	Dropped  map[string]int // by reason
}

// CheckMessages keeps the messages inside the contract, in upload order (no
// duplicate channel+ts, at most MaxMessages). Only messages written by userID
// (the member's Slack user id) are kept. DMs and group DMs are dropped here
// again even though the collector drops them: is_im/is_mpim, a D… channel id
// or archive link, or an mpdm-… channel name.
func CheckMessages(in []Incoming, userID string, now time.Time, days int) Checked {
	out := Checked{Messages: []store.SlackMessage{}, Dropped: map[string]int{}}
	since := now.Add(-time.Duration(days)*24*time.Hour - periodSlack)
	seen := map[string]bool{}
	for _, w := range in {
		m, reason := checkItem(w, userID, since, now)
		key := m.ChannelID + "|" + m.TS
		if reason == "" && seen[key] {
			reason = "duplicate"
		}
		if reason == "" && len(out.Messages) >= MaxMessages {
			reason = "too_many"
		}
		if reason != "" {
			out.Dropped[reason]++
			continue
		}
		seen[key] = true
		out.Messages = append(out.Messages, m)
	}
	return out
}

// DroppedCount sums the dropped items.
func (c Checked) DroppedCount() int {
	n := 0
	for _, v := range c.Dropped {
		n += v
	}
	return n
}

// IsDM: a 1:1 DM or a group DM by its channel id (D…), name (mpdm-…) or link.
func IsDM(channelID, channelName, permalink string) bool {
	return strings.HasPrefix(channelID, "D") || strings.HasPrefix(channelName, "mpdm-") || dmArchive.MatchString(permalink)
}

func checkItem(w Incoming, userID string, since, now time.Time) (store.SlackMessage, string) {
	id := strings.TrimSpace(w.ChannelID)
	name := strings.TrimPrefix(strings.TrimSpace(w.ChannelName), "#")
	if name == "" {
		name = id
	}
	text := strings.TrimSpace(w.Text)
	switch {
	case w.IsIM || w.IsMPIM || IsDM(id, name, w.Permalink):
		return store.SlackMessage{}, "dm"
	case userID == "" || w.User != userID:
		return store.SlackMessage{}, "other_user"
	case !channelIDPattern.MatchString(id) || len([]rune(name)) > maxChannelRunes || strings.ContainsAny(name, "\n\r"):
		return store.SlackMessage{}, "bad_channel"
	case !tsPattern.MatchString(w.TS):
		return store.SlackMessage{}, "bad_ts"
	case !slackLink(w.Permalink):
		return store.SlackMessage{}, "bad_permalink"
	case text == "" || len([]rune(text)) > maxMessageRunes:
		return store.SlackMessage{}, "bad_text"
	}
	posted, err := tsTime(w.TS)
	if err != nil || posted.Before(since) || posted.After(now.Add(time.Hour)) {
		return store.SlackMessage{}, "outside_period"
	}
	return store.SlackMessage{Channel: name, ChannelID: id, TS: w.TS, Permalink: w.Permalink, Text: &text,
		PostedAt: posted.UTC().Format(store.TimeLayout)}, ""
}

// slackLink: an https link into a Slack workspace's message archive.
func slackLink(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && (u.Host == "slack.com" || strings.HasSuffix(u.Host, ".slack.com")) &&
		strings.HasPrefix(u.Path, "/archives/")
}

func tsTime(ts string) (time.Time, error) {
	sec, frac, _ := strings.Cut(ts, ".")
	s, err := strconv.ParseInt(sec, 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	for len(frac) < 9 {
		frac += "0"
	}
	ns, err := strconv.ParseInt(frac[:9], 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(s, ns), nil
}

// ValidUserID checks a member's Slack user id (the member form's 슬랙 사용자 ID 칸):
// collection is by user id only, so the search (from:<@ID>) and the author
// check cannot pick up someone else's messages (보안 검토 M1).
func ValidUserID(id string) bool {
	return userIDPattern.MatchString(strings.TrimSpace(id))
}
