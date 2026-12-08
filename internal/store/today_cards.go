package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// todayBasePath is where the Witems shell mounts this app; card links are
// full paths including it (TodayRow.href: "basePath 포함 전체 경로").
const todayBasePath = "/apps/chiron"

// todayCardMaxRows is the contract's "최대 3행".
const todayCardMaxRows = 3

// todayCandidateMetaNames caps the names on the candidates row so its meta
// stays one line.
const todayCandidateMetaNames = 3

// Card kinds of the shell home (TodayCard.kind).
const (
	CardKindTodo = "todo"
	CardKindRead = "read"
)

// TodayCard is one summary card the Witems home draws. It holds
// names and rule labels only: never evidence quotes, meeting notes, state
// values, the user's judgments or signal basis lines ("넘기지 않는 것").
type TodayCard struct {
	ID         string           `json:"id"`
	Kind       string           `json:"kind"`
	Title      string           `json:"title"`
	Count      int              `json:"count"`
	Rows       []TodayRow       `json:"rows"`
	More       TodayMore        `json:"more"`
	Onboarding *TodayOnboarding `json:"onboarding,omitempty"`
	AsOf       string           `json:"asOf"`
}

// TodayRow is one line of a card: a title (and meta) with the screen to open.
type TodayRow struct {
	Title string `json:"title"`
	Meta  string `json:"meta,omitempty"`
	Href  string `json:"href"`
}

// TodayMore is the "모두 보기" link at the end of the card header.
type TodayMore struct {
	Label string `json:"label"`
	Href  string `json:"href"`
}

// TodayOnboarding is the first-use note (the shell shows one app's only).
type TodayOnboarding struct {
	Text        string `json:"text"`
	ActionLabel string `json:"actionLabel"`
	Href        string `json:"href"`
}

// TodayCards builds the home cards from the same Today computation the app's
// own home uses. Cards with no rows are left out. Until the principles are
// confirmed, the first card carries the onboarding note.
func (s *SQLiteStore) TodayCards(ctx context.Context) ([]TodayCard, error) {
	v, err := s.Today(ctx, "")
	if err != nil {
		return nil, err
	}
	open, err := s.OpenSignals(ctx) // every open signal, not only the ones the home shows
	if err != nil {
		return nil, err
	}
	ack, err := s.PrinciplesAck(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	cards := buildTodayCards(v, open, now)
	if ack == nil && len(cards) > 0 {
		cards[0].Onboarding = &TodayOnboarding{
			Text:        i18n.T("screen.today.onboarding"),
			ActionLabel: i18n.T("screen.today.onboarding_action"),
			Href:        todayBasePath + "/settings/data",
		}
	}
	return cards, nil
}

// cardZone is the owner's day for the home cards: Asia/Seoul (no DST, so a
// fixed zone works even where the container has no tzdata). The shell turns
// asOf into "오후 12:43"·"어제 …" with this offset, so it must not be UTC.
var cardZone = time.FixedZone("Asia/Seoul", 9*60*60)

// buildTodayCards is the pure part of TodayCards. "Today" is the Seoul
// calendar day of now; asOf carries the +09:00 offset. The text is in
// i18n.Lang() at the time of the request.
func buildTodayCards(v TodayView, open []SignalView, now time.Time) []TodayCard {
	asOf := now.In(cardZone).Format(time.RFC3339)
	unrecorded, upcoming := SplitPlanned(v.Planned, now)
	cards := []TodayCard{}
	if rows, count := todoRows(v, open, unrecorded); count > 0 {
		cards = append(cards, TodayCard{ID: "todo", Kind: CardKindTodo, Title: i18n.T("screen.today.todo"), Count: count,
			Rows: capRows(rows), More: TodayMore{Label: i18n.T("screen.today.see_all"), Href: todayBasePath + "/"}, AsOf: asOf})
	}
	if len(upcoming) > 0 {
		cards = append(cards, TodayCard{ID: "upcoming", Kind: CardKindRead, Title: i18n.T("screen.today.upcoming"), Count: len(upcoming),
			Rows: capRows(upcomingRows(upcoming)), More: TodayMore{Label: i18n.T("screen.today.see_all"), Href: todayBasePath + "/members"}, AsOf: asOf})
	}
	return cards
}

// SplitPlanned divides the prepared (planned) meetings: a scheduled day after
// today is an upcoming meeting; no day, today or a past day is a meeting
// still to be recorded. A meeting on its calendar 1:1's day (019) is upcoming
// from the day before until the 1:1 ends, then to be recorded; earlier it is
// in neither. Upcoming ones come soonest first. Same rule as the web's
// splitPlanned, on the Seoul day (the stored scheduled day is read as written).
func SplitPlanned(planned []PlannedMeeting, now time.Time) (unrecorded, upcoming []PlannedMeeting) {
	today := now.In(cardZone).Format("2006-01-02")
	tomorrow := now.In(cardZone).AddDate(0, 0, 1).Format("2006-01-02")
	unrecorded, upcoming = []PlannedMeeting{}, []PlannedMeeting{}
	for _, p := range planned {
		if p.CalendarEnd != nil && p.Scheduled != nil {
			end, err := time.Parse(TimeLayout, *p.CalendarEnd)
			switch {
			case err == nil && !now.Before(end):
				unrecorded = append(unrecorded, p)
			case scheduledDay(*p.Scheduled) <= tomorrow:
				upcoming = append(upcoming, p)
			}
			continue
		}
		if p.Scheduled != nil && scheduledDay(*p.Scheduled) > today {
			upcoming = append(upcoming, p)
		} else {
			unrecorded = append(unrecorded, p)
		}
	}
	sort.SliceStable(upcoming, func(i, j int) bool {
		return scheduledDay(*upcoming[i].Scheduled) < scheduledDay(*upcoming[j].Scheduled)
	})
	return unrecorded, upcoming
}

func scheduledDay(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}

// TodoLineCount is the number of "처리할 것" lines: one per member with
// candidates, every open signal (hidden ones too), each unrecorded meeting,
// each waiting rehearsal and each quiet notice. The web's todoTotal must give
// the same number.
func TodoLineCount(v TodayView, unrecorded []PlannedMeeting) int {
	n := len(v.Candidates) + len(unrecorded) + len(v.Waiting) + len(v.Quiet)
	n += len(v.Signals)
	for _, m := range v.More {
		n += m.Hidden
	}
	return n
}

// todoRows lists the 처리할 것 rows in priority order — signal, unrecorded,
// candidates (one row), waiting, stale — and the line count.
func todoRows(v TodayView, open []SignalView, unrecorded []PlannedMeeting) ([]TodayRow, int) {
	rows := []TodayRow{}
	for _, sg := range open {
		rows = append(rows, TodayRow{Title: sg.MemberName + " · " + sg.RuleLabel, Href: memberHref(sg.MemberID) + "?tab=talk"})
	}
	for _, p := range unrecorded {
		title := i18n.T("screen.today.unrecorded", p.MemberName)
		if p.Scheduled != nil {
			if day := monthDay(*p.Scheduled); day != "" {
				title = i18n.T("screen.today.unrecorded_day", p.MemberName, day)
			}
		}
		rows = append(rows, TodayRow{Title: title, Href: memberHref(p.MemberID) + "/meetings/" + p.MeetingID + "?step=record"})
	}
	if len(v.Candidates) > 0 {
		rows = append(rows, candidatesRow(v.Candidates))
	}
	for _, w := range v.Waiting {
		rows = append(rows, TodayRow{Title: i18n.T("screen.today.practice_waiting", w.MemberName), Href: memberHref(w.MemberID) + "/practice/" + w.RehearsalID + "?step=5"})
	}
	for _, q := range v.Quiet {
		title := i18n.T("screen.today.no_state_check", q.MemberName)
		if q.Days != nil {
			title = i18n.T(i18n.Plural(*q.Days, "screen.today.state_check_day", "screen.today.state_check_days"), q.MemberName, *q.Days)
		}
		rows = append(rows, TodayRow{Title: title, Href: todayBasePath + "/?record=state&member=" + q.MemberID})
	}
	return rows, TodoLineCount(v, unrecorded)
}

func candidatesRow(cs []CandidateCount) TodayRow {
	total := 0
	parts := []string{}
	for i, c := range cs {
		total += c.Total
		if i < todayCandidateMetaNames {
			parts = append(parts, fmt.Sprintf("%s %d", c.MemberName, c.Total))
		}
	}
	if extra := len(cs) - todayCandidateMetaNames; extra > 0 {
		parts = append(parts, i18n.T("screen.today.more_members", extra))
	}
	return TodayRow{Title: i18n.T("screen.today.candidates", total), Meta: strings.Join(parts, " · "), Href: todayBasePath + "/review"}
}

func upcomingRows(upcoming []PlannedMeeting) []TodayRow {
	rows := []TodayRow{}
	for _, p := range upcoming {
		title := p.MemberName
		if day := monthDayWeekday(*p.Scheduled); day != "" {
			title += " · " + day
		}
		rows = append(rows, TodayRow{Title: title, Href: memberHref(p.MemberID) + "/meetings/" + p.MeetingID + "?step=prep"})
	}
	return rows
}

func memberHref(memberID string) string { return todayBasePath + "/members/" + memberID }

func capRows(rows []TodayRow) []TodayRow {
	if len(rows) > todayCardMaxRows {
		return rows[:todayCardMaxRows]
	}
	return rows
}

// parseDay reads the calendar day of a stored scheduled time as it was written
// (no time-zone shift), like the web does with the first 10 characters.
func parseDay(s string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", scheduledDay(s))
	return t, err == nil
}

// monthDay renders "11/20"; empty when the stored value has no usable day.
func monthDay(s string) string {
	t, ok := parseDay(s)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d/%d", int(t.Month()), t.Day())
}

// monthDayWeekday renders "12/3(수)" (Korean) or "12/3 Wed" (English).
func monthDayWeekday(s string) string {
	t, ok := parseDay(s)
	if !ok {
		return ""
	}
	return i18n.T("screen.today.day_weekday", fmt.Sprintf("%d/%d", int(t.Month()), t.Day()), i18n.T(fmt.Sprintf("screen.weekday.%d", t.Weekday())))
}
