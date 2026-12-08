package cxfeedback

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/forgen-team/chiron/internal/store"
)

// Store is the persistence the flow needs (store.SQLiteStore).
type Store interface {
	CXSettings(ctx context.Context) (store.CXSettings, error)
	CXChannelLatest(ctx context.Context, channelID string) (string, error)
	SaveCXFeedback(ctx context.Context, msgs []store.NewCXFeedback) (int, error)
	UpsertCXPRs(ctx context.Context, prs []store.NewCXPR) (int, int, error)
	CXSuggestMaterial(ctx context.Context, batch, maxFeatures, featureDays int) (store.CXSuggestMaterial, error)
	SaveCXSuggestions(ctx context.Context, callID string, batch []string, sugg []store.CXSuggestion) error
}

// Sender is the single send entry point (aisend.Sender).
type Sender interface {
	Send(ctx context.Context, req aisend.Request) (aisend.Reply, error)
}

// Service receives the collector's uploads and makes the AI candidates.
type Service struct {
	Store  Store
	Sender Sender
	Now    func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

var (
	// ErrDisabled: CX feedback is switched off.
	ErrDisabled = errors.New("cxfeedback: switched off")
	// ErrNotDesignated: a channel or repository that is not in the settings.
	ErrNotDesignated = errors.New("cxfeedback: channel or repository not designated")
	// ErrTooMany: one upload holds more than MaxUploadItems.
	ErrTooMany = errors.New("cxfeedback: too many items in one upload")
	// ErrUnusableReply: the model answered but the reply breaks the contract.
	ErrUnusableReply = errors.New("cxfeedback: unusable model reply")
)

// Limits [제안값].
const (
	// MaxUploadItems: messages or PRs per upload part (the collector splits).
	MaxUploadItems = 200
	// MaxTextRunes: a CX message longer than this is cut (the Slack link keeps the whole).
	MaxTextRunes = 2000
	// SuggestBatch: messages per AI call; SuggestFeatures: features offered per call;
	// SuggestFeatureDays: features released within this many days before the newest message.
	SuggestBatch       = 20
	SuggestFeatures    = 60
	SuggestFeatureDays = 180
	// SourceKind is ai_calls.source_kind of a candidate call.
	SourceKind = "cx_feedback"
)

// ChannelTarget is one CX channel to read from Oldest (Slack ts, exclusive).
type ChannelTarget struct {
	ID     string `json:"id"`
	Oldest string `json:"oldest"`
}

// RepoTarget is one repository whose PRs merged on or after Since are read.
type RepoTarget struct {
	Repo  string `json:"repo"`
	Since string `json:"since"` // RFC 3339
}

// Targets is what the collector reads — exactly the designated channels and repositories.
type Targets struct {
	Channels []ChannelTarget `json:"channels"`
	Repos    []RepoTarget    `json:"repos"`
}

// Targets lists the designated channels (from the newest stored message, or
// the period's start) and repositories. ErrDisabled when switched off.
func (s *Service) Targets(ctx context.Context) (Targets, error) {
	set, err := s.Store.CXSettings(ctx)
	if err != nil {
		return Targets{}, err
	}
	if !set.Enabled {
		return Targets{}, ErrDisabled
	}
	start := s.now().Add(-time.Duration(set.Days) * 24 * time.Hour)
	out := Targets{Channels: []ChannelTarget{}, Repos: []RepoTarget{}}
	for _, c := range set.Channels {
		latest, err := s.Store.CXChannelLatest(ctx, c)
		if err != nil {
			return Targets{}, err
		}
		oldest := fmt.Sprintf("%d.000000", start.Unix())
		if latest != "" && tsTime(latest).After(start) {
			oldest = latest
		}
		out.Channels = append(out.Channels, ChannelTarget{ID: c, Oldest: oldest})
	}
	for _, r := range set.Repos {
		out.Repos = append(out.Repos, RepoTarget{Repo: r, Since: start.UTC().Format(time.RFC3339)})
	}
	return out, nil
}

// IncomingMessage is one CX channel message as the collector sends it.
// The author is not sent (not needed to judge a feature).
type IncomingMessage struct {
	TS        string `json:"ts"`
	Text      string `json:"text"`
	Permalink string `json:"permalink"`
}

// FeedbackUpload is one part of a channel's messages.
type FeedbackUpload struct {
	ChannelID string            `json:"channelId"`
	Messages  []IncomingMessage `json:"messages"`
}

// Receipt is what the server kept of an upload.
type Receipt struct {
	New     int `json:"new"`
	Skipped int `json:"skipped"`
	Dropped int `json:"dropped"`
}

var tsPattern = regexp.MustCompile(`^[0-9]{9,11}\.[0-9]{6}$`)

func tsTime(ts string) time.Time {
	sec, _, _ := strings.Cut(ts, ".")
	n, err := strconv.ParseInt(sec, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// ReceiveFeedback checks and stores a part of a designated channel's
// messages. Messages outside the period, with a broken shape or a link to
// another channel are dropped; one seen before is skipped.
func (s *Service) ReceiveFeedback(ctx context.Context, up FeedbackUpload) (Receipt, error) {
	set, err := s.designated(ctx)
	if err != nil {
		return Receipt{}, err
	}
	if !contains(set.Channels, up.ChannelID) {
		return Receipt{}, ErrNotDesignated
	}
	if len(up.Messages) > MaxUploadItems {
		return Receipt{}, ErrTooMany
	}
	now := s.now()
	from := now.Add(-time.Duration(set.Days+1) * 24 * time.Hour)
	var keep []store.NewCXFeedback
	rec := Receipt{}
	for _, m := range up.Messages {
		text := strings.TrimSpace(m.Text)
		at := tsTime(m.TS)
		if !tsPattern.MatchString(m.TS) || text == "" || !utf8.ValidString(text) || at.Before(from) || at.After(now.Add(time.Hour)) ||
			!validPermalink(m.Permalink, up.ChannelID, m.TS) {
			rec.Dropped++
			continue
		}
		if utf8.RuneCountInString(text) > MaxTextRunes {
			text = string([]rune(text)[:MaxTextRunes])
		}
		keep = append(keep, store.NewCXFeedback{ChannelID: up.ChannelID, TS: m.TS, Permalink: m.Permalink, Text: text,
			PostedAt: at.UTC().Format(store.TimeLayout)})
	}
	fresh, err := s.Store.SaveCXFeedback(ctx, keep)
	if err != nil {
		return Receipt{}, err
	}
	rec.New, rec.Skipped = fresh, len(keep)-fresh
	return rec, nil
}

// validPermalink: https, the message's own channel and ts (…/archives/C…/p<ts without dot>).
func validPermalink(link, channel, ts string) bool {
	return strings.HasPrefix(link, "https://") && len(link) <= 300 &&
		strings.HasSuffix(link, "/archives/"+channel+"/p"+strings.ReplaceAll(ts, ".", ""))
}

// IncomingPR is one merged PR's metadata (no code, no review, no body).
type IncomingPR struct {
	Number    int      `json:"number"`
	Title     string   `json:"title"`
	URL       string   `json:"url"`
	MergedAt  string   `json:"mergedAt"` // RFC 3339
	Author    string   `json:"author"`
	Coauthors []string `json:"coauthors"`
}

// PRUpload is a part of a designated repository's merged PRs.
type PRUpload struct {
	Repo string       `json:"repo"`
	PRs  []IncomingPR `json:"prs"`
}

// PRReceipt is what the server kept of a PR upload.
type PRReceipt struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
	Dropped int `json:"dropped"`
}

var loginPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9]|-[a-z0-9]){0,38}$`)

// maxCoauthors per PR [제안값].
const maxCoauthors = 20

// ReceivePRs checks and stores a part of a designated repository's merged
// PRs: the link must be that repository's PR, the merge time in the period;
// bot (`[bot]` fails the login pattern), AI-tool or malformed logins are left out (IsAIAuthor).
func (s *Service) ReceivePRs(ctx context.Context, up PRUpload) (PRReceipt, error) {
	set, err := s.designated(ctx)
	if err != nil {
		return PRReceipt{}, err
	}
	repo := strings.ToLower(up.Repo)
	if !contains(set.Repos, repo) {
		return PRReceipt{}, ErrNotDesignated
	}
	if len(up.PRs) > MaxUploadItems {
		return PRReceipt{}, ErrTooMany
	}
	now := s.now()
	from := now.Add(-time.Duration(set.Days+1) * 24 * time.Hour)
	var keep []store.NewCXPR
	rec := PRReceipt{}
	for _, p := range up.PRs {
		merged, err := time.Parse(time.RFC3339, p.MergedAt)
		title := strings.TrimSpace(p.Title)
		if err != nil || p.Number <= 0 || merged.Before(from) || merged.After(now.Add(time.Hour)) || title == "" || !utf8.ValidString(title) ||
			!strings.EqualFold(p.URL, "https://github.com/"+repo+"/pull/"+strconv.Itoa(p.Number)) {
			rec.Dropped++
			continue
		}
		if utf8.RuneCountInString(title) > 300 {
			title = string([]rune(title)[:300])
		}
		pr := store.NewCXPR{Repo: repo, Number: p.Number, Title: title, URL: "https://github.com/" + repo + "/pull/" + strconv.Itoa(p.Number),
			MergedAt: merged.UTC().Format(store.TimeLayout)}
		if a := strings.ToLower(p.Author); loginPattern.MatchString(a) && !IsAIAuthor(a, "") {
			pr.Author = a
		}
		for _, c := range p.Coauthors {
			if c = strings.ToLower(c); loginPattern.MatchString(c) && !IsAIAuthor(c, "") && len(pr.Coauthors) < maxCoauthors {
				pr.Coauthors = append(pr.Coauthors, c)
			}
		}
		keep = append(keep, pr)
	}
	created, updated, err := s.Store.UpsertCXPRs(ctx, keep)
	if err != nil {
		return PRReceipt{}, err
	}
	rec.Created, rec.Updated = created, updated
	return rec, nil
}

func (s *Service) designated(ctx context.Context) (store.CXSettings, error) {
	set, err := s.Store.CXSettings(ctx)
	if err != nil {
		return set, err
	}
	if !set.Enabled {
		return set, ErrDisabled
	}
	return set, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// SuggestResult is one candidate run.
type SuggestResult struct {
	Sent      int `json:"sent"`      // messages sent in this call
	Linked    int `json:"linked"`    // candidates kept
	Rejected  int `json:"rejected"`  // reply items dropped by the checks
	Remaining int `json:"remaining"` // messages still without a candidate
}

// Suggest sends the oldest messages without a candidate (with the features
// released before them) through aisend and stores the checked candidates.
// A hold or block sent nothing and stores nothing.
func (s *Service) Suggest(ctx context.Context) (SuggestResult, error) {
	m, err := s.Store.CXSuggestMaterial(ctx, SuggestBatch, SuggestFeatures, SuggestFeatureDays)
	if err != nil {
		return SuggestResult{}, err
	}
	if len(m.Feedback) == 0 {
		return SuggestResult{Remaining: m.Remaining}, nil
	}
	b := newBatch(m)
	var in Input
	reply, err := s.Sender.Send(ctx, aisend.Request{
		Purpose: aisend.PurposeCXLink, SourceKind: SourceKind, Inputs: b.inputs(),
		Build: func(p []string) (aisend.Prompt, error) {
			in = b.input(p)
			pr, err := BuildPrompt(in)
			return aisend.Prompt{System: pr.System, User: pr.User}, err
		},
	})
	if err != nil {
		return SuggestResult{}, err
	}
	res, err := Parse(reply.Text, in)
	if err != nil {
		return SuggestResult{}, fmt.Errorf("%w: %v", ErrUnusableReply, err)
	}
	sugg := b.suggestions(res, reply.Table)
	if err := s.Store.SaveCXSuggestions(ctx, reply.CallID, b.feedbackIDs(), sugg); err != nil {
		return SuggestResult{}, err
	}
	return SuggestResult{Sent: len(m.Feedback), Linked: len(sugg), Rejected: len(res.Rejected), Remaining: m.Remaining}, nil
}

// batch maps refs (f1…, q1…) to stored ids and lays out the raw inputs:
// for each feature its title then its PR titles, then each message's text.
type batch struct {
	m        store.CXSuggestMaterial
	features map[string]string // ref → feature id
	feedback map[string]string // ref → feedback id
}

func newBatch(m store.CXSuggestMaterial) *batch {
	b := &batch{m: m, features: map[string]string{}, feedback: map[string]string{}}
	for i, f := range m.Features {
		b.features["f"+strconv.Itoa(i+1)] = f.ID
	}
	for i, f := range m.Feedback {
		b.feedback["q"+strconv.Itoa(i+1)] = f.ID
	}
	return b
}

func (b *batch) inputs() []string {
	out := []string{}
	for _, f := range b.m.Features {
		out = append(out, f.Title)
		out = append(out, f.PRTitles...)
	}
	for _, f := range b.m.Feedback {
		out = append(out, f.Text)
	}
	return out
}

func (b *batch) input(p []string) Input {
	in := Input{Features: []Feature{}, Feedback: []Feedback{}}
	i := 0
	for n, f := range b.m.Features {
		feat := Feature{Ref: "f" + strconv.Itoa(n+1), Title: p[i], ReleasedOn: day(f.ReleasedAt), PRs: []string{}}
		i++
		for range f.PRTitles {
			feat.PRs = append(feat.PRs, p[i])
			i++
		}
		in.Features = append(in.Features, feat)
	}
	for n, f := range b.m.Feedback {
		in.Feedback = append(in.Feedback, Feedback{Ref: "q" + strconv.Itoa(n+1), PostedOn: day(f.PostedAt), Text: p[i]})
		i++
	}
	return in
}

// day is the stored time's local date (released_on / posted_on compare as dates).
func day(stored string) string {
	t, err := time.Parse(store.TimeLayout, stored)
	if err != nil {
		return stored
	}
	return t.Local().Format("2006-01-02")
}

func (b *batch) feedbackIDs() []string {
	out := []string{}
	for _, f := range b.m.Feedback {
		out = append(out, f.ID)
	}
	return out
}

func (b *batch) suggestions(res Result, table pseudo.Table) []store.CXSuggestion {
	out := []store.CXSuggestion{}
	for _, l := range res.Links {
		sg := store.CXSuggestion{FeedbackID: b.feedback[l.Feedback], Kind: l.Kind, Confidence: l.Confidence}
		if l.Feature != nil {
			id := b.features[*l.Feature]
			sg.FeatureID = &id
		}
		if l.Reason != nil {
			r := pseudo.Restore(*l.Reason, table).Text
			sg.Reason = &r
		}
		out = append(out, sg)
	}
	return out
}
