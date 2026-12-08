package slackpull

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/store"
)

// ErrUnusableExtraction: the model answered but the reply breaks the contract.
var ErrUnusableExtraction = errors.New("slackpull: unusable extraction reply")

// slackNote is added to the instructions: the note is the member's own
// channel messages, so every candidate is '말'(said) and no state is read
// from them (상태 자동 판정 금지 — 말투·문체 분석 없음).
const slackNote = `

이번 입력의 note 는 면담 기록이 아니라 member 팀원이 업무 채팅 채널에 직접 쓴 메시지 모음이다(메시지 사이는 빈 줄).
- 모든 후보는 팀원이 한 말이다: mode 는 "said", grade 는 "G2"~"G5" 만 쓴다("G1" 을 쓰지 않는다).
- 말투·단어 선택·문장 길이·이모지·문장부호에서 감정이나 상태를 추론하지 않는다. state_candidates 는 빈 배열로 낸다.
- 다른 사람에 대한 말을 그 사람의 근거로 바꾸지 않는다.`

// systemPrompt is the extraction instruction in the AI output language plus slackNote.
func systemPrompt() string { return extract.SystemPrompt(i18n.AILang()) + slackNote }

// ReasonSaidOnly marks a grade or mode the server lowered to '말' G2.
const ReasonSaidOnly extract.Reason = "slack_said_only"

// messageSeparator joins the messages of a pull into the note.
const messageSeparator = "\n\n"

// SourceText is the note sent for a pull: the message texts only (no channel
// names or links — they can name the company), oldest first.
func SourceText(msgs []store.SlackMessage) string {
	parts := make([]string, 0, len(msgs))
	for _, m := range msgs {
		if m.Text != nil && strings.TrimSpace(*m.Text) != "" {
			parts = append(parts, strings.TrimSpace(*m.Text))
		}
	}
	return strings.Join(parts, messageSeparator)
}

// Extract (re)runs extraction for one pull ("다시 뽑기" after a hold).
func (s *Service) Extract(ctx context.Context, pullID string) (meetings.Notes, error) {
	p, err := s.Store.GetSlackPull(ctx, pullID)
	if err != nil {
		return meetings.Notes{}, err
	}
	msgs, err := s.Store.SlackPullMessages(ctx, pullID)
	if err != nil {
		return meetings.Notes{}, err
	}
	source := SourceText(msgs)
	if source == "" {
		return meetings.Notes{}, ErrNoText
	}
	prep, err := meetings.PrepareSource(ctx, s.Store, p.MemberID, source)
	if err != nil {
		return meetings.Notes{}, err
	}
	var in extract.Input
	reply, err := s.Sender.Send(ctx, aisend.Request{
		Purpose: aisend.PurposeExtract, MemberID: p.MemberID, SourceKind: store.SourceSlack, SourceID: pullID,
		Inputs: prep.Inputs(),
		// 자동 수집: 모르는 이름 후보는 보류하지 않고 가려서 보낸다.
		MaskUnknown: true,
		Build: func(ps []string) (aisend.Prompt, error) {
			in = prep.Input(ps)
			pr, err := extract.BuildPrompt(in, extract.Templates{System: systemPrompt()})
			return aisend.Prompt{System: pr.System, User: pr.User}, err
		},
	})
	if err != nil {
		s.fail(ctx, pullID, err)
		return meetings.Notes{}, err
	}
	notes, err := s.save(ctx, p, source, prep, in, reply)
	if err != nil {
		return notes, err
	}
	if s.Auto {
		s.autoAfter(ctx, p.MemberID)
	}
	return notes, nil
}

// autoAfter applies the member's new candidates as evidence and asks for a
// re-draft when any came in. A failure leaves the candidates pending.
func (s *Service) autoAfter(ctx context.Context, memberID string) {
	res, err := s.AutoApply(ctx, memberID)
	if err != nil {
		logf("slackpull: auto apply %s: %v", memberID, err)
		return
	}
	if res.Held > 0 {
		// 보류는 조용히 남았다 — 왜 남았는지는 근거 후보 화면(성씨 붙임 확인·민감 표시)에서 본다.
		logf("slackpull: auto apply %s: applied %d, held %d for review", memberID, res.Applied[memberID], res.Held)
	}
	if res.Applied[memberID] > 0 && s.OnEvidence != nil {
		s.OnEvidence(memberID)
	}
}

func (s *Service) save(ctx context.Context, p store.SlackPull, source string, prep meetings.Prepared, in extract.Input, reply aisend.Reply) (meetings.Notes, error) {
	res, err := extract.Parse(reply.Text, reply.Prompt.User, in)
	if err != nil {
		err = fmt.Errorf("%w: %v", ErrUnusableExtraction, err)
		s.fail(ctx, p.ID, err)
		return meetings.Notes{}, err
	}
	CapSaid(&res)
	cands, err := meetings.RestoreCandidates(source, prep.Hypotheses(), reply, res)
	if err != nil {
		return meetings.Notes{}, err
	}
	notes := meetings.Notes{CallID: reply.CallID, Joined: meetings.JoinedOf(reply), Rejected: map[string]int{}, UnansweredAxes: []string{}}
	for _, rj := range res.Rejected {
		notes.Rejected[string(rj.Reason)]++
	}
	if err := s.Store.ReplaceSourceCandidates(ctx, p.MemberID, store.SourceSlack, p.ID, cands); err != nil {
		return notes, err
	}
	return notes, s.Store.SetSlackPullExtraction(ctx, p.ID, store.ExtractionDone, meetings.EncodeNotes(notes))
}

// CapSaid keeps Slack candidates at '말'(said) G2 이하 [추정: 팀원이 쓴 글은
// 사용자가 본 행동(G1)이 아니라 본인의 말이고, 채널 밖 맥락이 빠져 있어 과거 사례(G2)보다
// 무겁게 두지 않는다]. State candidates are dropped: no state is read from a
// member's own messages.
func CapSaid(res *extract.Result) {
	for i := range res.Candidates {
		c := &res.Candidates[i]
		if c.Mode != extract.ModeSaid || c.Grade == extract.GradeG1 {
			c.Mode = extract.ModeSaid
			if c.Grade == extract.GradeG1 {
				c.Grade = extract.GradeG2
			}
			c.Adjusted = append(c.Adjusted, extract.Adjustment{Field: "grade", Reason: ReasonSaidOnly})
		}
	}
	res.StateCandidates = nil
}

// fail records why the extraction stopped. A hold or block sent nothing.
func (s *Service) fail(ctx context.Context, pullID string, cause error) {
	state, code := store.ExtractionFailed, aisend.ErrorCode(cause)
	var hold *aisend.HoldError
	var blocked *aisend.BlockedError
	switch {
	case errors.As(cause, &hold):
		state, code = store.SlackExtractionHeld, "pseudonym_hold"
	case errors.As(cause, &blocked):
		state, code = store.SlackExtractionHeld, "pseudonym_blocked"
	case errors.Is(cause, ErrUnusableExtraction):
		code = CodeUnusableReply
	}
	if err := s.Store.SetSlackPullExtraction(ctx, pullID, state, meetings.EncodeNotes(meetings.Notes{ErrorCode: code})); err != nil {
		logf("slackpull: mark extraction %s: %v", state, err)
	}
}
