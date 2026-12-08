package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
)

// InvalidError is a request the data does not allow (unknown axis, a
// hypothesis of another member…); handlers answer 400 with its message key.
type InvalidError struct{ Msg i18n.Msg }

func (e *InvalidError) Error() string { return e.Msg.Text() }

func invalid(key string, params ...i18n.Param) error {
	return &InvalidError{Msg: i18n.M(key, params...)}
}

// Invalid is an InvalidError for the packages above the store (meetings).
func Invalid(key string, params ...i18n.Param) error { return invalid(key, params...) }

// Member is a teammate the user keeps notes about (members).
type Member struct {
	ID                 string  `json:"id"`
	DisplayName        string  `json:"displayName"`
	Role               *string `json:"role"`
	StartedWithAt      *string `json:"startedWithAt"`
	MeetingCadenceDays int     `json:"meetingCadenceDays"`
	FocusHoursPerDay   float64 `json:"focusHoursPerDay"`
	PrinciplesAckAt    *string `json:"principlesAckAt"`
	ArchivedAt         *string `json:"archivedAt"`
	// NextMeetingAt is the scheduled day of the planned 1:1 (R2), nil if none.
	NextMeetingAt *string `json:"nextMeetingAt"`
	// SlackName is the member's Slack display name or @handle (009, 슬랙 가져오기); nil = not pulled.
	SlackName *string `json:"slackName"`
	// JobFamily is the 직군 (011): dev·design·pm·cx·other, nil = 미정. Only dev is
	// allocated (배분·속도, 직군).
	JobFamily *string `json:"jobFamily"`
	// GitHubLogin links the member to the PRs they authored or co-authored (016,
	// CX 피드백 — '이 사람이 만든 기능'); lower case, nil = not linked.
	GitHubLogin *string `json:"githubLogin"`
	// CalendarEmail is the member's calendar address (019, 캘린더 연동 — 1:1 일정의 상대를 맞출 때);
	// lower case, nil = the Slack directory email (014) is used if there is one.
	CalendarEmail *string `json:"calendarEmail"`
	// JiraAccount is the member's Jira accountId, or an e-mail the collector turns into one (024,
	// 활동·약속 따라가기); nil = the Slack directory email is tried.
	JiraAccount *string `json:"jiraAccount"`
	// GitLabAccount (username, lower case) and BitbucketAccount (Cloud account id or Data Center user slug)
	// are the member's code host accounts (027); nil = the collector tries the e-mail where the host allows it.
	GitLabAccount    *string `json:"gitlabAccount"`
	BitbucketAccount *string `json:"bitbucketAccount"`
	CreatedAt        string  `json:"createdAt"`
	UpdatedAt        string  `json:"updatedAt"`
}

// NewMember is a validated create request; the principles were acknowledged
// on the registration screen.
type NewMember struct {
	DisplayName        string
	Role               *string
	StartedWithAt      *string
	MeetingCadenceDays int
	FocusHoursPerDay   float64
	JobFamily          *string
	GitHubLogin        *string
	CalendarEmail      *string
	JiraAccount        *string
	GitLabAccount      *string
	BitbucketAccount   *string
	// SlackName is the Slack user id (nil = not pulled), saved with the member.
	SlackName *string
	// Aliases are extra spellings for the pseudonym dictionary (부르는 이름·슬랙
	// 표시명). Saved in the same transaction as the member: if one fails, the
	// member is not created either.
	Aliases []string
}

// MemberPatch changes only the non-nil fields. An empty Role or StartedWithAt
// clears it; Archived sets or clears archived_at.
type MemberPatch struct {
	DisplayName        *string
	Role               *string
	StartedWithAt      *string
	MeetingCadenceDays *int
	FocusHoursPerDay   *float64
	Archived           *bool
	// SlackName: "" clears it (the member is then not pulled from Slack).
	SlackName *string
	// JobFamily: "" clears it (미정, out of allocation).
	JobFamily *string
	// GitHubLogin: "" clears it (lower case, unique among members).
	GitHubLogin *string
	// CalendarEmail: "" clears it (lower case, unique among members).
	CalendarEmail *string
	// JiraAccount: "" clears it.
	JiraAccount *string
	// GitLabAccount, BitbucketAccount: "" clears it (unique among members).
	GitLabAccount    *string
	BitbucketAccount *string
}

// memberColumns read FROM members (unaliased); the next meeting is the newest
// planned meeting's day, the same row the prep screen edits (plannedMeeting).
const memberColumns = `id, display_name, role, started_with_at, meeting_cadence_days, focus_hours_per_day,
	principles_ack_at, archived_at,
	(SELECT mt.scheduled_at FROM meetings mt WHERE mt.member_id = members.id AND mt.status = 'planned'
		ORDER BY mt.created_at DESC, mt.id DESC LIMIT 1),
	slack_name, job_family, github_login, calendar_email, jira_account, gitlab_account, bitbucket_account, created_at, updated_at`

type rowScanner interface{ Scan(dest ...any) error }

func scanMember(row rowScanner) (Member, error) {
	var m Member
	err := row.Scan(&m.ID, &m.DisplayName, &m.Role, &m.StartedWithAt, &m.MeetingCadenceDays, &m.FocusHoursPerDay,
		&m.PrinciplesAckAt, &m.ArchivedAt, &m.NextMeetingAt, &m.SlackName, &m.JobFamily, &m.GitHubLogin, &m.CalendarEmail, &m.JiraAccount,
		&m.GitLabAccount, &m.BitbucketAccount, &m.CreatedAt, &m.UpdatedAt)
	return m, err
}

// ListMembers returns every member by name (fixed order, never by any measure —).
func (s *SQLiteStore) ListMembers(ctx context.Context) ([]Member, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+memberColumns+` FROM members ORDER BY display_name, id`)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	defer rows.Close()
	members := []Member{}
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, fmt.Errorf("scan member: %w", err)
		}
		members = append(members, m)
	}
	return members, rows.Err()
}

func (s *SQLiteStore) GetMember(ctx context.Context, id string) (Member, error) {
	m, err := scanMember(s.db.QueryRowContext(ctx, `SELECT `+memberColumns+` FROM members WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Member{}, ErrNotFound
	}
	if err != nil {
		return Member{}, fmt.Errorf("get member: %w", err)
	}
	return m, nil
}

// CreateMember saves the member and their aliases in one transaction.
func (s *SQLiteStore) CreateMember(ctx context.Context, in NewMember) (Member, error) {
	now := s.now()
	ts := formatTime(now)
	id := NewID(now)
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO members
			(id, display_name, role, started_with_at, meeting_cadence_days, focus_hours_per_day, job_family, github_login, slack_name, calendar_email, jira_account,
				gitlab_account, bitbucket_account, principles_ack_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, in.DisplayName, in.Role, in.StartedWithAt, in.MeetingCadenceDays, in.FocusHoursPerDay, in.JobFamily, in.GitHubLogin, in.SlackName, in.CalendarEmail, in.JiraAccount,
			in.GitLabAccount, in.BitbucketAccount, ts, ts, ts)
		if err := uniqueMemberError(err); err != nil {
			return err
		}
		if err != nil {
			return fmt.Errorf("create member: %w", err)
		}
		return addMemberAliases(ctx, tx, s, id, in.Aliases)
	})
	if err != nil {
		return Member{}, err
	}
	return s.GetMember(ctx, id)
}

// UpdateMember applies the patch and returns the updated member.
func (s *SQLiteStore) UpdateMember(ctx context.Context, id string, p MemberPatch) (Member, error) {
	sets := []string{}
	args := []any{}
	add := func(col string, v any) {
		sets = append(sets, col+" = ?")
		args = append(args, v)
	}
	if p.DisplayName != nil {
		add("display_name", *p.DisplayName)
	}
	if p.Role != nil {
		add("role", nullIfEmpty(*p.Role))
	}
	if p.StartedWithAt != nil {
		add("started_with_at", nullIfEmpty(*p.StartedWithAt))
	}
	if p.MeetingCadenceDays != nil {
		add("meeting_cadence_days", *p.MeetingCadenceDays)
	}
	if p.FocusHoursPerDay != nil {
		add("focus_hours_per_day", *p.FocusHoursPerDay)
	}
	if p.SlackName != nil {
		add("slack_name", nullIfEmpty(*p.SlackName))
	}
	if p.JobFamily != nil {
		add("job_family", nullIfEmpty(*p.JobFamily))
	}
	if p.GitHubLogin != nil {
		add("github_login", nullIfEmpty(*p.GitHubLogin))
	}
	if p.CalendarEmail != nil {
		add("calendar_email", nullIfEmpty(*p.CalendarEmail))
	}
	if p.JiraAccount != nil {
		add("jira_account", nullIfEmpty(*p.JiraAccount))
	}
	if p.GitLabAccount != nil {
		add("gitlab_account", nullIfEmpty(*p.GitLabAccount))
	}
	if p.BitbucketAccount != nil {
		add("bitbucket_account", nullIfEmpty(*p.BitbucketAccount))
	}
	now := formatTime(s.now())
	if p.Archived != nil {
		if *p.Archived {
			sets = append(sets, "archived_at = COALESCE(archived_at, ?)")
			args = append(args, now)
		} else {
			sets = append(sets, "archived_at = NULL")
		}
	}
	add("updated_at", now)
	args = append(args, id)
	res, err := s.db.ExecContext(ctx, `UPDATE members SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	if err := uniqueMemberError(err); err != nil {
		return Member{}, err
	}
	if err != nil {
		return Member{}, fmt.Errorf("update member: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return Member{}, fmt.Errorf("update member: %w", err)
	} else if n == 0 {
		return Member{}, ErrNotFound
	}
	return s.GetMember(ctx, id)
}

// DeleteMember removes the member and everything recorded about them
// (ON DELETE CASCADE plus the send-record and dictionary cleanup and VACUUM,
// see purgeMember).
func (s *SQLiteStore) DeleteMember(ctx context.Context, id string) error {
	return s.purgeMember(ctx, id)
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

var errGitHubLoginTaken = invalid("member.github_login_taken")

var errCalendarEmailTaken = invalid("member.calendar_email_taken")

var errCodeAccountTaken = invalid("member.code_account_taken")

// uniqueMemberError turns a refused unique index (GitHub login, calendar email) into a field error; nil otherwise.
func uniqueMemberError(err error) error {
	switch {
	case isGitHubLoginTaken(err):
		return errGitHubLoginTaken
	case err != nil && strings.Contains(err.Error(), "UNIQUE") && strings.Contains(err.Error(), "calendar_email"):
		return errCalendarEmailTaken
	case err != nil && strings.Contains(err.Error(), "UNIQUE") && (strings.Contains(err.Error(), "gitlab_account") || strings.Contains(err.Error(), "bitbucket_account")):
		return errCodeAccountTaken
	}
	return nil
}

// isGitHubLoginTaken: the members_github_login unique index refused the write.
func isGitHubLoginTaken(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE") && strings.Contains(err.Error(), "github_login")
}
