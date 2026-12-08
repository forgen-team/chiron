package handlers

import (
	"context"
	"net/http"
	"regexp"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// TeamStore is the part of the store the member, evidence and hypothesis API needs.
type TeamStore interface {
	ListMembers(ctx context.Context) ([]store.Member, error)
	GetMember(ctx context.Context, id string) (store.Member, error)
	CreateMember(ctx context.Context, in store.NewMember) (store.Member, error)
	UpdateMember(ctx context.Context, id string, p store.MemberPatch) (store.Member, error)
	DeleteMember(ctx context.Context, id string) error
	MemberProfile(ctx context.Context, memberID string) ([]store.AxisView, error)
	AddHypothesis(ctx context.Context, memberID, axisKey string, in store.NewHypothesis) (store.Hypothesis, error)
	AddHypothesisWithEvidence(ctx context.Context, memberID, axisKey string, in store.NewHypothesis, evidenceIDs []string) (store.Hypothesis, error)
	AddEvidence(ctx context.Context, in store.NewEvidence) (store.Evidence, error)
	SetEvidenceExcluded(ctx context.Context, memberID, evidenceID string, excluded bool, reason *string) (store.Evidence, error)
	ConfirmExplainedCaution(ctx context.Context, memberID, evidenceID string) (store.Evidence, error)
	UndoConfirmExplainedCaution(ctx context.Context, memberID, evidenceID string) (store.Evidence, error)
	SetHypothesisRetired(ctx context.Context, memberID, hypothesisID string, retired bool, reason *string) (store.Hypothesis, error)
	PrinciplesAck(ctx context.Context) (*string, error)
	AckPrinciples(ctx context.Context) (string, error)
}

// MembersHandler serves /v1/members (design S1-1).
type MembersHandler struct {
	Store TeamStore
	// OnSlackUser runs when a member gets a new Slack user id (슬랙 사용자로 고름):
	// one '지금 가져오기' of that member (nil = Slack not mounted).
	OnSlackUser func(ctx context.Context, memberID string)
	// OnAdded runs for every new member before OnSlackUser: the 56-day backfill (되긁기, 024·028).
	OnAdded func(ctx context.Context, memberID string)
}

const memberNotFound = "member.not_found"

// Limits [제안값]: short enough for a card, long enough for real names and roles.
const (
	maxNameLen     = 60
	maxRoleLen     = 60
	maxCadenceDays = 365
	maxFocusHours  = 24
)

type createMemberRequest struct {
	DisplayName        string   `json:"displayName"`
	Role               *string  `json:"role"`
	StartedWithAt      *string  `json:"startedWithAt"`
	MeetingCadenceDays *int     `json:"meetingCadenceDays"`
	FocusHoursPerDay   *float64 `json:"focusHoursPerDay"`
	// JobFamily: dev|design|pm|cx|other; empty or missing = 미정 (배분 대상 아님).
	JobFamily *string `json:"jobFamily"`
	// GitHubLogin: the member's GitHub login (016, CX 피드백); empty or missing = 연결 안 함.
	GitHubLogin *string `json:"githubLogin"`
	// CalendarEmail: the member's calendar address (019, 캘린더 연동); empty or missing = 연결 안 함.
	CalendarEmail *string `json:"calendarEmail"`
	// JiraAccount: Jira accountId or e-mail (024); empty or missing = the Slack directory e-mail is tried.
	JiraAccount *string `json:"jiraAccount"`
	// GitLabAccount, BitbucketAccount: code host accounts (027); empty or missing = 연결 안 함.
	GitLabAccount    *string `json:"gitlabAccount"`
	BitbucketAccount *string `json:"bitbucketAccount"`
	// SlackName: Slack user id (009); empty or missing = not pulled. Saved with the member.
	SlackName *string `json:"slackName"`
	// Aliases: extra spellings (부르는 이름·슬랙 표시명) for the pseudonym dictionary.
	// Saved in the same transaction as the member — one failing leaves no member.
	Aliases []string `json:"aliases"`
	// PrinciplesAck: the user confirmed the principles text on this screen.
	// Not needed once it was confirmed at first run (R5).
	PrinciplesAck bool `json:"principlesAck"`
}

type updateMemberRequest struct {
	DisplayName        *string  `json:"displayName"`
	Role               *string  `json:"role"`
	StartedWithAt      *string  `json:"startedWithAt"`
	MeetingCadenceDays *int     `json:"meetingCadenceDays"`
	FocusHoursPerDay   *float64 `json:"focusHoursPerDay"`
	Archived           *bool    `json:"archived"`
	// SlackName: display name or @handle for 슬랙 가져오기 (009); "" clears it.
	SlackName *string `json:"slackName"`
	// JobFamily: 직군 (011); "" clears it (미정).
	JobFamily *string `json:"jobFamily"`
	// GitHubLogin: GitHub 로그인 (016); "" clears it.
	GitHubLogin *string `json:"githubLogin"`
	// CalendarEmail: 캘린더 이메일 (019); "" clears it.
	CalendarEmail *string `json:"calendarEmail"`
	// JiraAccount: Jira accountId 또는 이메일 (024); "" clears it.
	JiraAccount *string `json:"jiraAccount"`
	// GitLabAccount, BitbucketAccount: 코드 호스트 계정 (027); "" clears it.
	GitLabAccount    *string `json:"gitlabAccount"`
	BitbucketAccount *string `json:"bitbucketAccount"`
}

func (h *MembersHandler) List(w http.ResponseWriter, r *http.Request) {
	members, err := h.Store.ListMembers(r.Context())
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

func (h *MembersHandler) Get(w http.ResponseWriter, r *http.Request) {
	m, err := h.Store.GetMember(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *MembersHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req createMemberRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in, err := req.validate()
	if err != nil {
		badRequest(w, r, err)
		return
	}
	if !h.principlesConfirmed(w, r, req.PrinciplesAck) {
		return
	}
	m, err := h.Store.CreateMember(r.Context(), in)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	if h.OnAdded != nil {
		h.OnAdded(r.Context(), m.ID)
	}
	if h.OnSlackUser != nil && m.SlackName != nil && slackpull.ValidUserID(*m.SlackName) {
		h.OnSlackUser(r.Context(), m.ID)
	}
	writeJSON(w, http.StatusCreated, m)
}

func (req createMemberRequest) validate() (store.NewMember, error) {
	in := store.NewMember{MeetingCadenceDays: 14, FocusHoursPerDay: 5.0} // defaults
	var err error
	if in.DisplayName, err = text(lbl("label.name"), req.DisplayName, 1, maxNameLen); err != nil {
		return in, err
	}
	if in.Role, err = optionalText(lbl("label.role"), req.Role, maxRoleLen); err != nil {
		return in, err
	}
	if in.StartedWithAt, err = optionalDay(lbl("label.started_with"), req.StartedWithAt); err != nil {
		return in, err
	}
	if req.MeetingCadenceDays != nil {
		if in.MeetingCadenceDays, err = cadence(*req.MeetingCadenceDays); err != nil {
			return in, err
		}
	}
	if req.FocusHoursPerDay != nil {
		if in.FocusHoursPerDay, err = focusHours(*req.FocusHoursPerDay); err != nil {
			return in, err
		}
	}
	job, err := jobFamily(req.JobFamily)
	if err != nil {
		return in, err
	}
	if job != nil && *job != "" {
		in.JobFamily = job
	}
	if req.GitHubLogin != nil {
		login, err := githubLogin(*req.GitHubLogin)
		if err != nil {
			return in, err
		}
		if login != "" {
			in.GitHubLogin = &login
		}
	}
	if req.CalendarEmail != nil {
		email, err := calendarEmail(*req.CalendarEmail)
		if err != nil {
			return in, err
		}
		if email != "" {
			in.CalendarEmail = &email
		}
	}
	if req.JiraAccount != nil {
		account, err := jiraAccount(*req.JiraAccount)
		if err != nil {
			return in, err
		}
		if account != "" {
			in.JiraAccount = &account
		}
	}
	var err2 error
	if in.GitLabAccount, err2 = codeAccount(store.HostGitLab, req.GitLabAccount, true); err2 != nil {
		return in, err2
	}
	if in.BitbucketAccount, err2 = codeAccount(store.HostBitbucket, req.BitbucketAccount, true); err2 != nil {
		return in, err2
	}
	return in, req.validateAliases(&in)
}

// maxAliases bounds the aliases of one request [제안값]: 부르는 이름·슬랙 표시명 등 몇 개면 된다.
const maxAliases = 10

// validateAliases fills the Slack user id and the alias spellings (two letters or more, like the dictionary).
func (req createMemberRequest) validateAliases(in *store.NewMember) error {
	if req.SlackName != nil {
		name, err := slackName(*req.SlackName)
		if err != nil {
			return err
		}
		if name != "" {
			in.SlackName = &name
		}
	}
	if len(req.Aliases) > maxAliases {
		return fieldError("member.too_many_aliases")
	}
	for _, a := range req.Aliases {
		surface, err := text(lbl("label.alias"), a, 0, maxSurfaceLen)
		if err != nil {
			return err
		}
		if surface == "" {
			continue
		}
		if len([]rune(surface)) < 2 {
			return fieldError("member.alias_too_short")
		}
		in.Aliases = append(in.Aliases, surface)
	}
	return nil
}

// principlesConfirmed records an ack sent with the request, or checks the
// first-run ack (R5); without either it answers 400.
func (h *MembersHandler) principlesConfirmed(w http.ResponseWriter, r *http.Request, ack bool) bool {
	if ack {
		if _, err := h.Store.AckPrinciples(r.Context()); err != nil {
			writeStoreError(w, r, err, memberNotFound)
			return false
		}
		return true
	}
	at, err := h.Store.PrinciplesAck(r.Context())
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return false
	}
	if at == nil {
		badRequest(w, r, fieldError("member.principles_unconfirmed"))
		return false
	}
	return true
}

func (h *MembersHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req updateMemberRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := req.validate()
	if err != nil {
		badRequest(w, r, err)
		return
	}
	id := chi.URLParam(r, "id")
	var before *string
	if h.OnSlackUser != nil && p.SlackName != nil {
		if old, err := h.Store.GetMember(r.Context(), id); err == nil {
			before = old.SlackName
		}
	}
	m, err := h.Store.UpdateMember(r.Context(), id, p)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	if h.OnSlackUser != nil && m.SlackName != nil && slackpull.ValidUserID(*m.SlackName) &&
		(before == nil || strings.TrimSpace(*before) != strings.TrimSpace(*m.SlackName)) {
		h.OnSlackUser(r.Context(), m.ID)
	}
	writeJSON(w, http.StatusOK, m)
}

// validate turns the patch into store terms; an empty role or start date clears it.
func (req updateMemberRequest) validate() (store.MemberPatch, error) {
	p := store.MemberPatch{Archived: req.Archived}
	if req.DisplayName != nil {
		name, err := text(lbl("label.name"), *req.DisplayName, 1, maxNameLen)
		if err != nil {
			return p, err
		}
		p.DisplayName = &name
	}
	if req.Role != nil {
		role, err := text(lbl("label.role"), *req.Role, 0, maxRoleLen)
		if err != nil {
			return p, err
		}
		p.Role = &role
	}
	if req.StartedWithAt != nil {
		day, err := optionalDay(lbl("label.started_with"), req.StartedWithAt)
		if err != nil {
			return p, err
		}
		cleared := ""
		p.StartedWithAt = &cleared
		if day != nil {
			p.StartedWithAt = day
		}
	}
	if req.MeetingCadenceDays != nil {
		days, err := cadence(*req.MeetingCadenceDays)
		if err != nil {
			return p, err
		}
		p.MeetingCadenceDays = &days
	}
	if req.FocusHoursPerDay != nil {
		hours, err := focusHours(*req.FocusHoursPerDay)
		if err != nil {
			return p, err
		}
		p.FocusHoursPerDay = &hours
	}
	return p, req.validateMore(&p)
}

// validateMore covers the fields added after S1 (슬랙 이름 009, 직군 011).
func (req updateMemberRequest) validateMore(p *store.MemberPatch) error {
	if req.SlackName != nil {
		name, err := slackName(*req.SlackName)
		if err != nil {
			return err
		}
		p.SlackName = &name
	}
	if req.GitHubLogin != nil {
		login, err := githubLogin(*req.GitHubLogin)
		if err != nil {
			return err
		}
		p.GitHubLogin = &login
	}
	if req.CalendarEmail != nil {
		email, err := calendarEmail(*req.CalendarEmail)
		if err != nil {
			return err
		}
		p.CalendarEmail = &email
	}
	if req.JiraAccount != nil {
		account, err := jiraAccount(*req.JiraAccount)
		if err != nil {
			return err
		}
		p.JiraAccount = &account
	}
	var err error
	if p.GitLabAccount, err = codeAccount(store.HostGitLab, req.GitLabAccount, false); err != nil {
		return err
	}
	if p.BitbucketAccount, err = codeAccount(store.HostBitbucket, req.BitbucketAccount, false); err != nil {
		return err
	}
	p.JobFamily, err = jobFamily(req.JobFamily)
	return err
}

// githubLoginPattern is GitHub's login rule (letters, digits, single hyphens, ≤ 39).
var githubLoginPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9]|-[a-z0-9]){0,38}$`)

// githubLogin: empty (not linked) or a GitHub login, stored lower case (a leading @ is dropped).
func githubLogin(s string) (string, error) {
	login, err := text(lbl("label.github_login"), s, 0, 40)
	if err != nil || login == "" {
		return login, err
	}
	login = strings.ToLower(strings.TrimPrefix(login, "@"))
	if !githubLoginPattern.MatchString(login) {
		return "", fieldError("member.bad_github_login")
	}
	return login, nil
}

// calendarEmail: empty (not linked) or one e-mail address, stored lower case.
func calendarEmail(s string) (string, error) {
	email, err := text(lbl("label.calendar_email"), s, 0, 254)
	if err != nil || email == "" {
		return email, err
	}
	email = strings.ToLower(email)
	if !store.ValidCalendarEmail(email) {
		return "", fieldError("member.bad_calendar_email")
	}
	return email, nil
}

// jiraAccount: empty (the Slack directory e-mail is tried), an Atlassian accountId, or an e-mail (lower case).
func jiraAccount(s string) (string, error) {
	v, err := text(lbl("label.jira_account"), s, 0, 254)
	if err != nil || v == "" {
		return v, err
	}
	if strings.Contains(v, "@") {
		v = strings.ToLower(v)
	}
	if !store.ValidJiraAccount(v) {
		return "", fieldError("member.bad_jira_account")
	}
	return v, nil
}

// codeAccount checks a GitLab username (lower-cased) or a Bitbucket account (027). nil stays nil;
// "" is nil on create and clears on update (dropEmpty false).
func codeAccount(kind string, s *string, dropEmpty bool) (*string, error) {
	if s == nil {
		return nil, nil
	}
	label := map[string]string{store.HostGitLab: "label.gitlab_account", store.HostBitbucket: "label.bitbucket_account"}[kind]
	v, err := text(lbl(label), *s, 0, 128)
	if err != nil {
		return nil, err
	}
	if kind == store.HostGitLab {
		v = strings.ToLower(v)
	}
	if v == "" {
		if dropEmpty {
			return nil, nil
		}
		return &v, nil
	}
	if kind == store.HostGitLab && !store.ValidGitLabAccount(v) || kind == store.HostBitbucket && !store.ValidBitbucketAccount(v) {
		return nil, fieldError("member.bad_code_account", i18n.L("field", lbl(label)))
	}
	return &v, nil
}

// jobFamily checks a 직군: nil stays nil, "" means 미정 (the patch clears it).
func jobFamily(s *string) (*string, error) {
	if s == nil || *s == "" || store.JobFamilies[*s] {
		return s, nil
	}
	return nil, fieldError("member.bad_job_family")
}

// slackName: empty (not collected) or the member's Slack user id (U…/W…) —
// ids only, so the collector cannot match someone else (보안 검토 M1). The
// field keeps its name (members.slack_name).
func slackName(s string) (string, error) {
	name, err := text(lbl("label.slack_user_id"), s, 0, 30)
	if err != nil || name == "" {
		return name, err
	}
	if !slackpull.ValidUserID(name) {
		return "", fieldError("member.bad_slack_user")
	}
	return name, nil
}

func (h *MembersHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.Store.DeleteMember(r.Context(), chi.URLParam(r, "id")); err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func optionalDay(field i18n.Msg, s *string) (*string, error) {
	if s == nil || *s == "" {
		return nil, nil
	}
	day, _, err := parseDay(field, *s)
	if err != nil {
		return nil, err
	}
	return &day, nil
}

func cadence(days int) (int, error) {
	if days < 1 || days > maxCadenceDays {
		return 0, fieldError("member.bad_cadence")
	}
	return days, nil
}

func focusHours(hours float64) (float64, error) {
	if hours <= 0 || hours > maxFocusHours {
		return 0, fieldError("member.bad_focus_hours")
	}
	return hours, nil
}
