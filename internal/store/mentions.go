package store

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
)

// slackMention is a user (U…/W…) or user group (S…) mention in Slack
// message text, with or without its label: <@U…> or <@U…|label>.
var slackMention = regexp.MustCompile(`<@([UWS][A-Z0-9]{2,20})(?:\|([^>]*))?>`)

// slackMarkup is the rest of Slack's <…> markup: a channel (<#C…|name>), a
// broadcast (<!channel>, <!here>, <!everyone>), a group (<!subteam^S…|@name>),
// a date (<!date^…|fallback>) and a link (<https://…|label>).
var slackMarkup = regexp.MustCompile(`<(#C[A-Z0-9]{2,20}|![a-z]+(?:\^[^|>]*)?|[a-z][a-z0-9+.-]*:[^|>]+)(?:\|([^>]*))?>`)

var slackEntities = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&")

// mentionNames maps Slack user ids to the name shown for a mention: the
// member's name for a member, else the person's display name or name from the
// Slack user list.
func mentionNames(ctx context.Context, q queryer) (map[string]string, error) {
	names := map[string]string{}
	rows, err := q.QueryContext(ctx, `SELECT id, COALESCE(NULLIF(TRIM(display_name), ''), name) FROM slack_people`)
	if err != nil {
		return nil, fmt.Errorf("mention names: %w", err)
	}
	if err := scanNames(rows, names); err != nil {
		return nil, err
	}
	rows, err = q.QueryContext(ctx, `SELECT TRIM(slack_name), display_name FROM members WHERE TRIM(COALESCE(slack_name, '')) <> ''`)
	if err != nil {
		return nil, fmt.Errorf("member mention names: %w", err)
	}
	if err := scanNames(rows, names); err != nil {
		return nil, err
	}
	// 채널 이름(C…): 가져온 글에 붙어 온 채널 이름.
	rows, err = q.QueryContext(ctx, `SELECT channel_id, MAX(channel) FROM slack_messages WHERE COALESCE(channel_id, '') <> '' GROUP BY channel_id`)
	if err != nil {
		return nil, fmt.Errorf("channel names: %w", err)
	}
	return names, scanNames(rows, names)
}

func scanNames(rows *sql.Rows, names map[string]string) error {
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return fmt.Errorf("scan mention name: %w", err)
		}
		if name = strings.TrimSpace(name); name != "" {
			names[id] = name
		}
	}
	return rows.Err()
}

// renderMentions turns Slack's raw markup into what a person reads: user
// mentions into @name (someone not in the lists keeps the label Slack sent,
// else a plain @someone, @group for a user group — the raw id is never shown),
// channels into #name, broadcasts into @channel·@here·@everyone, links into
// their label (a bare link stays as the address) and &lt; &gt; &amp; back into
// characters.
func renderMentions(text string, names map[string]string) string {
	if !strings.Contains(text, "<") && !strings.Contains(text, "&") {
		return text
	}
	text = slackMarkup.ReplaceAllStringFunc(text, func(m string) string {
		sub := slackMarkup.FindStringSubmatch(m)
		return renderMarkup(sub[1], strings.TrimSpace(sub[2]), names)
	})
	return slackEntities.Replace(slackMention.ReplaceAllStringFunc(text, func(m string) string {
		sub := slackMention.FindStringSubmatch(m)
		if name := names[sub[1]]; name != "" {
			return "@" + name
		}
		if label := strings.TrimSpace(sub[2]); label != "" {
			return "@" + label
		}
		if strings.HasPrefix(sub[1], "S") {
			return "@" + i18n.T("screen.mention.group")
		}
		return "@" + i18n.T("screen.mention.someone")
	}))
}

// renderMarkup is one slackMarkup match: target is what follows '<', label
// what follows '|' ("" when none).
func renderMarkup(target, label string, names map[string]string) string {
	switch {
	case strings.HasPrefix(target, "#"):
		if label == "" {
			label = names[target[1:]]
		}
		if label == "" {
			label = i18n.T("screen.mention.channel")
		}
		return "#" + label
	case strings.HasPrefix(target, "!subteam"):
		if label == "" {
			return "@" + i18n.T("screen.mention.group")
		}
		return "@" + strings.TrimPrefix(label, "@")
	case strings.HasPrefix(target, "!"):
		switch word := target[1:]; word {
		case "channel", "here", "everyone":
			return "@" + word
		}
		return label // <!date^…|fallback> and other commands: their fallback text
	case label != "":
		return label
	default:
		return target
	}
}

// renderTextPtr is renderMentions for a text that may have been removed.
func renderTextPtr(text *string, names map[string]string) *string {
	if text == nil {
		return nil
	}
	out := renderMentions(*text, names)
	return &out
}
