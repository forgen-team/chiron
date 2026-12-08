package collector

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/cxfeedback"
	"github.com/forgen-team/chiron/internal/slackpull"
)

// CX 피드백(016): 서버가 지정한 CX 채널 글(conversations.history, 그 채널만)과 지정한 저장소의
// 머지된 PR 메타데이터를 읽어 올린다. 글쓴이 ID 는 올리지 않는다. AI 는 쓰지 않는다.

// cxMaxPages: 200 messages per page, at most 10 pages per channel per run [제안값].
const cxMaxPages = 10

// keptSubtypes: ordinary messages, bot-forwarded customer messages (CX tools
// post as bots), thread broadcasts and file shares. Joins, topic changes and
// the like are not feedback.
var keptSubtypes = map[string]bool{"": true, "bot_message": true, "thread_broadcast": true, "file_share": true}

// CXSummary is one run, for the log line (counts only).
type CXSummary struct {
	Off                  bool
	Channels, Messages   int
	Repos, PRs, Failures int
	// ChannelsSkipped: no Slack token on this Mac, so the CX channels were not read.
	ChannelsSkipped bool
}

// collectCX reads the designated channels and repositories and uploads them.
// slack is nil without a Slack token: the channels are skipped, the repositories still run.
// Off (409) or a server without CX (404) is not an error.
func collectCX(ctx context.Context, chiron *Chiron, slack *Slack, gh func(repos []string) *GitHub, now time.Time) (CXSummary, error) {
	t, err := chiron.CXTargets(ctx)
	if errors.Is(err, ErrChironOff) || errors.Is(err, ErrChironMissing) {
		return CXSummary{Off: true}, nil
	}
	if err != nil {
		return CXSummary{}, err
	}
	sum := CXSummary{Channels: len(t.Channels), Repos: len(t.Repos)}
	if len(t.Channels) > 0 && slack == nil {
		sum.ChannelsSkipped = true
	} else if len(t.Channels) > 0 {
		ids := []string{}
		for _, c := range t.Channels {
			ids = append(ids, c.ID)
		}
		slack.AllowChannels(ids)
		workspace, err := slack.WorkspaceURL(ctx)
		if err != nil {
			sum.Failures += len(t.Channels)
		} else {
			for _, c := range t.Channels {
				n, err := collectChannel(ctx, chiron, slack, workspace, c)
				if errors.Is(err, ErrChironToken) || errors.Is(err, ErrChironOff) {
					return sum, err
				}
				if err != nil {
					sum.Failures++
				}
				sum.Messages += n
			}
		}
	}
	repos := []string{}
	for _, r := range t.Repos {
		repos = append(repos, r.Repo)
	}
	client := gh(repos)
	for _, r := range t.Repos {
		n, err := collectRepo(ctx, chiron, client, r)
		if errors.Is(err, ErrChironToken) || errors.Is(err, ErrChironOff) {
			return sum, err
		}
		if err != nil {
			sum.Failures++
		}
		sum.PRs += n
	}
	return sum, nil
}

// collectChannel reads one designated channel since its oldest ts and uploads
// the messages in parts.
func collectChannel(ctx context.Context, chiron *Chiron, slack *Slack, workspace string, c cxfeedback.ChannelTarget) (int, error) {
	msgs := []cxfeedback.IncomingMessage{}
	cursor := ""
	for page := 0; page < cxMaxPages; page++ {
		got, next, err := slack.History(ctx, c.ID, c.Oldest, cursor)
		if err != nil {
			return 0, err
		}
		for _, m := range got {
			if !keptSubtypes[m.Subtype] || strings.TrimSpace(m.Text) == "" {
				continue
			}
			msgs = append(msgs, cxfeedback.IncomingMessage{TS: m.TS, Text: m.Text,
				Permalink: workspace + "archives/" + c.ID + "/p" + strings.ReplaceAll(m.TS, ".", "")})
		}
		if next == "" {
			break
		}
		cursor = next
	}
	sent := 0
	for _, part := range splitItems(msgs) {
		if _, err := chiron.UploadFeedback(ctx, cxfeedback.FeedbackUpload{ChannelID: c.ID, Messages: part}); err != nil {
			return sent, err
		}
		sent += len(part)
	}
	return sent, nil
}

// collectRepo reads one designated repository's merged PRs and uploads them in parts.
func collectRepo(ctx context.Context, chiron *Chiron, gh *GitHub, r cxfeedback.RepoTarget) (int, error) {
	since, err := time.Parse(time.RFC3339, r.Since)
	if err != nil {
		return 0, err
	}
	prs, err := gh.MergedPRs(ctx, r.Repo, since)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, part := range splitItems(prs) {
		if _, err := chiron.UploadPRs(ctx, cxfeedback.PRUpload{Repo: r.Repo, PRs: part}); err != nil {
			return sent, err
		}
		sent += len(part)
	}
	return sent, nil
}

// splitItems cuts items into parts of at most cxfeedback.MaxUploadItems
// whose JSON stays under slackpull.CollectorPartBytes. An item over the
// limit alone (a message is ≤ 40,000 bytes in Slack) gets its own part.
func splitItems[T any](items []T) [][]T {
	parts := [][]T{}
	cur, size := []T{}, 256
	for _, it := range items {
		b, _ := json.Marshal(it)
		if len(cur) > 0 && (len(cur) >= cxfeedback.MaxUploadItems || size+len(b)+1 > slackpull.CollectorPartBytes) {
			parts = append(parts, cur)
			cur, size = []T{}, 256
		}
		cur = append(cur, it)
		size += len(b) + 1
	}
	if len(cur) > 0 {
		parts = append(parts, cur)
	}
	return parts
}
