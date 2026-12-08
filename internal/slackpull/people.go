package slackpull

import (
	"context"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/forgen-team/chiron/internal/store"
)

// 슬랙 사용자 목록과 '서로 부른 횟수'(014). 따로 둔 스위치
// "슬랙 사람 목록·호출 횟수"(기본 꺼짐, 리드 결정 2026-11-28)가 켜져 있을 때만 받는다.
// 수집기가 targets 응답의 people.due 를 보고 하루 한 번 users.list(봇·삭제·게스트·나 제외)와
// 최근 MentionDays 일의 search.messages 로 센 횟수를 올린다. 본문은 수집기 메모리에서만
// 세고 버리고, 여기로는 상대 ID·방향·횟수·기간만 온다(MentionsUpload 에 본문 칸이 없고,
// 서버는 모르는 칸이 든 본문을 거절한다).

// MentionDays is the counting window of the suggestions (최근 90일).
const MentionDays = 90

// PeopleInterval: the directory and counts are refreshed at most this often [제안값: 하루 한 번].
const PeopleInterval = 24 * time.Hour

// Limits of one upload [제안값]: a part holds at most MaxPeoplePart people; a
// count upload at most MaxMentionRows pairs.
const (
	MaxPeoplePart  = 3000
	MaxMentionRows = 5000
	maxPersonText  = 200
	maxMentionNum  = 100000
)

// PeopleDue tells the collector whether to refresh the directory and counts now.
type PeopleDue struct {
	Due  bool `json:"due"`
	Days int  `json:"days"`
}

// PeopleUpload is one part of the directory of one run; every part but the
// last sets More. The last part removes the people the run did not send.
type PeopleUpload struct {
	RunID  string              `json:"runId"`
	People []store.SlackPerson `json:"people"`
	More   bool                `json:"more,omitempty"`
}

// MentionsUpload is the counts of one run — counterpart, direction, times and
// the period only (no message text).
type MentionsUpload struct {
	RunID  string               `json:"runId"`
	Since  string               `json:"since"`
	Until  string               `json:"until"`
	Counts []store.SlackMention `json:"counts"`
}

// PeopleReceipt is what the server kept.
type PeopleReceipt struct {
	Kept    int `json:"kept"`
	Dropped int `json:"dropped"`
}

// PeopleDue: the owner switched "슬랙 사람 목록·호출 횟수" on (its own switch,
// off by default) and it was not refreshed within PeopleInterval — or the
// running '지금 가져오기' request (requestID) asks for it.
func (s *Service) PeopleDue(ctx context.Context, requestID string) (PeopleDue, error) {
	out := PeopleDue{Days: MentionDays}
	on, err := s.Store.SlackPeopleEnabled(ctx)
	if err != nil || !on {
		return out, err
	}
	if run := s.running(ctx, requestID); run != nil && run.People {
		out.Due = true
		return out, nil
	}
	at, err := s.Store.SlackPeopleSyncedAt(ctx)
	if err != nil {
		return out, err
	}
	if at == nil {
		out.Due = true
		return out, nil
	}
	last, perr := time.Parse(store.TimeLayout, *at)
	out.Due = perr != nil || s.now().Sub(last) >= PeopleInterval
	return out, nil
}

// ReceivePeople checks and stores one directory part (refused when off).
func (s *Service) ReceivePeople(ctx context.Context, up PeopleUpload) (PeopleReceipt, error) {
	on, err := s.Store.SlackPeopleEnabled(ctx)
	if err != nil {
		return PeopleReceipt{}, err
	}
	if !on {
		return PeopleReceipt{}, ErrDisabled
	}
	if !runIDPattern.MatchString(up.RunID) || len(up.People) > MaxPeoplePart {
		return PeopleReceipt{}, ErrBadPart
	}
	kept := []store.SlackPerson{}
	seen := map[string]bool{}
	for _, p := range up.People {
		if c, ok := checkPerson(p); ok && !seen[c.ID] {
			seen[c.ID] = true
			kept = append(kept, c)
		}
	}
	if err := s.Store.SaveSlackPeople(ctx, up.RunID, kept, !up.More); err != nil {
		return PeopleReceipt{}, err
	}
	return PeopleReceipt{Kept: len(kept), Dropped: len(up.People) - len(kept)}, nil
}

// ReceiveMentions checks and replaces the counts (refused when off).
func (s *Service) ReceiveMentions(ctx context.Context, up MentionsUpload) (PeopleReceipt, error) {
	on, err := s.Store.SlackPeopleEnabled(ctx)
	if err != nil {
		return PeopleReceipt{}, err
	}
	if !on {
		return PeopleReceipt{}, ErrDisabled
	}
	since, serr := time.Parse("2006-01-02", up.Since)
	until, uerr := time.Parse("2006-01-02", up.Until)
	if !runIDPattern.MatchString(up.RunID) || serr != nil || uerr != nil || until.Before(since) ||
		until.Sub(since) > (MentionDays+2)*24*time.Hour || len(up.Counts) > MaxMentionRows {
		return PeopleReceipt{}, ErrBadPart
	}
	kept := []store.SlackMention{}
	seen := map[string]bool{}
	for _, c := range up.Counts {
		c.User = strings.TrimSpace(c.User)
		key := c.User + " " + c.Direction
		if !ValidUserID(c.User) || (c.Direction != store.MentionOut && c.Direction != store.MentionIn) ||
			c.Times < 1 || c.Times > maxMentionNum || seen[key] {
			continue
		}
		seen[key] = true
		kept = append(kept, c)
	}
	if err := s.Store.ReplaceSlackMentions(ctx, up.Since, up.Until, kept); err != nil {
		return PeopleReceipt{}, err
	}
	return PeopleReceipt{Kept: len(kept), Dropped: len(up.Counts) - len(kept)}, nil
}

// checkPerson trims the fields; a person needs a user id and a name. An
// e-mail must look like one, a picture must be an https URL; otherwise the
// field is dropped (not the person). Slackbot is never a person.
func checkPerson(p store.SlackPerson) (store.SlackPerson, bool) {
	p.ID = strings.TrimSpace(p.ID)
	p.Name = shortText(p.Name)
	p.DisplayName = shortText(p.DisplayName)
	p.Title = shortText(p.Title)
	p.Email = strings.TrimSpace(p.Email)
	p.ImageURL = strings.TrimSpace(p.ImageURL)
	if !ValidUserID(p.ID) || p.ID == "USLACKBOT" || p.Name == "" {
		return p, false
	}
	if len(p.Email) > 254 || !strings.Contains(p.Email, "@") || strings.ContainsAny(p.Email, " \t\r\n<>") {
		p.Email = ""
	}
	if u, err := url.Parse(p.ImageURL); err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(p.ImageURL) > 500 {
		p.ImageURL = ""
	}
	return p, true
}

// shortText trims and cuts to maxPersonText runes, without control characters.
func shortText(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if utf8.RuneCountInString(s) > maxPersonText {
		s = string([]rune(s)[:maxPersonText])
	}
	return s
}
