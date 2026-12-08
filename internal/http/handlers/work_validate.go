package handlers

import (
	"net/url"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

type workItemRequest struct {
	MemberID      *string  `json:"memberId"`
	TypeKey       *string  `json:"typeKey"`
	Title         *string  `json:"title"`
	EstimateHours *float64 `json:"estimateHours"`
	EstimateBy    *string  `json:"estimateBy"`
	Status        *string  `json:"status"`
	StartedAt     *string  `json:"startedAt"`
	FinishedAt    *string  `json:"finishedAt"`
	ActualHours   *float64 `json:"actualHours"`
	// ExternalRef is the PR/issue link (https only); "" clears it.
	ExternalRef *string `json:"externalRef"`
}

// maxExternalRefLen [제안값]: long GitHub/GitLab/Jira URLs fit, pasted text does not.
const maxExternalRefLen = 300

// externalRef checks a PR/issue link: https with a host, no spaces, at most
// maxExternalRefLen. The link is only shown — nothing is fetched from it.
func externalRef(s *string) (*string, error) {
	if s == nil {
		return nil, nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return &v, nil
	}
	if len(v) > maxExternalRefLen {
		return nil, fieldError("work.pr_link_too_long", i18n.P("max", maxExternalRefLen))
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.ContainsAny(v, " \t\n\r<>\"") {
		return nil, fieldError("work.pr_link_https")
	}
	return &v, nil
}

// validRestore checks the item of a restore request with the same limits the
// create/patch paths use (the body comes from the caller, so it is not trusted).
func validRestore(w store.WorkItem) error {
	if strings.TrimSpace(w.ID) == "" || strings.TrimSpace(w.MemberID) == "" || strings.TrimSpace(w.TypeKey) == "" {
		return fieldError("work.restore_incomplete")
	}
	if _, err := text(lbl("label.work_title"), w.Title, 1, maxWorkTitleLen); err != nil {
		return err
	}
	if _, err := hoursField(lbl("label.estimate_hours"), w.EstimateHours); err != nil {
		return err
	}
	if w.ActualHours != nil {
		if _, err := hoursField(lbl("label.actual_hours"), *w.ActualHours); err != nil {
			return err
		}
	}
	if w.EstimateBy != "me" && w.EstimateBy != "member" {
		return fieldError("work.bad_estimated_by")
	}
	if !workStatuses[w.Status] {
		return fieldError("work.unknown_status")
	}
	_, err := externalRef(w.ExternalRef)
	return err
}

var workStatuses = map[string]bool{store.WorkPlanned: true, store.WorkInProgress: true, store.WorkDone: true, store.WorkDropped: true}

func hoursField(field i18n.Msg, v float64) (float64, error) {
	if !(v > 0) || v > maxWorkHours {
		return 0, fieldError("field.hours_range", i18n.L("field", field), i18n.P("max", maxWorkHours))
	}
	return v, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (req workItemRequest) create() (store.NewWorkItem, error) {
	in := store.NewWorkItem{MemberID: strings.TrimSpace(deref(req.MemberID)), TypeKey: strings.TrimSpace(deref(req.TypeKey)),
		EstimateBy: "me", Status: store.WorkPlanned}
	if in.MemberID == "" || in.TypeKey == "" {
		return in, fieldError("work.member_type_required")
	}
	if req.EstimateHours == nil {
		return in, fieldError("work.estimate_required")
	}
	p, err := req.patch()
	if err != nil {
		return in, err
	}
	if p.Title == nil {
		return in, fieldError("work.title_required")
	}
	in.Title, in.EstimateHours = *p.Title, *p.EstimateHours
	if p.EstimateBy != nil {
		in.EstimateBy = *p.EstimateBy
	}
	if p.Status != nil {
		in.Status = *p.Status
	}
	in.StartedAt, in.FinishedAt, in.ActualHours = p.StartedAt, p.FinishedAt, p.ActualHours
	if p.ExternalRef != nil && *p.ExternalRef != "" {
		in.ExternalRef = p.ExternalRef
	}
	return in, nil
}

// patch validates the fields that were sent (create reuses it).
func (req workItemRequest) patch() (store.WorkItemPatch, error) {
	p := store.WorkItemPatch{MemberID: trimmed(req.MemberID), TypeKey: trimmed(req.TypeKey)}
	if req.Title != nil {
		t, err := text(lbl("label.work_title"), *req.Title, 1, maxWorkTitleLen)
		if err != nil {
			return p, err
		}
		p.Title = &t
	}
	if err := req.patchNumbers(&p); err != nil {
		return p, err
	}
	if req.EstimateBy != nil {
		if *req.EstimateBy != "me" && *req.EstimateBy != "member" {
			return p, fieldError("work.bad_estimated_by")
		}
		p.EstimateBy = req.EstimateBy
	}
	if req.Status != nil {
		if !workStatuses[*req.Status] {
			return p, fieldError("work.unknown_status")
		}
		p.Status = req.Status
	}
	var err error
	if p.StartedAt, err = optionalDay(lbl("label.started_on"), req.StartedAt); err != nil {
		return p, err
	}
	if p.FinishedAt, err = optionalDay(lbl("label.ended_on"), req.FinishedAt); err != nil {
		return p, err
	}
	p.ExternalRef, err = externalRef(req.ExternalRef)
	return p, err
}

func (req workItemRequest) patchNumbers(p *store.WorkItemPatch) error {
	if req.EstimateHours != nil {
		v, err := hoursField(lbl("label.estimate_hours"), *req.EstimateHours)
		if err != nil {
			return err
		}
		p.EstimateHours = &v
	}
	if req.ActualHours != nil {
		v, err := hoursField(lbl("label.actual_hours"), *req.ActualHours)
		if err != nil {
			return err
		}
		p.ActualHours = &v
	}
	return nil
}

func trimmed(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}

type interruptionRequest struct {
	MemberID   string   `json:"memberId"`
	WorkItemID *string  `json:"workItemId"`
	Kind       string   `json:"kind"`
	StartsOn   string   `json:"startsOn"`
	EndsOn     *string  `json:"endsOn"`
	Hours      *float64 `json:"hours"`
	Planned    *bool    `json:"planned"`
	Note       *string  `json:"note"`
}

func (req interruptionRequest) validate() (store.NewInterruption, error) {
	in := store.NewInterruption{MemberID: strings.TrimSpace(req.MemberID), WorkItemID: trimmed(req.WorkItemID), Kind: req.Kind}
	if in.MemberID == "" {
		return in, fieldError("work.member_required")
	}
	if !store.InterruptionKinds[in.Kind] {
		return in, fieldError("work.interruption_kind_required")
	}
	// [추정] Leave and on-call are known ahead; the others happen to you.
	in.Planned = in.Kind == "leave" || in.Kind == "oncall"
	if req.Planned != nil {
		in.Planned = *req.Planned
	}
	if err := req.dates(&in); err != nil {
		return in, err
	}
	if err := req.hours(&in); err != nil {
		return in, err
	}
	note, err := optionalText(lbl("label.note"), req.Note, maxNoteLen)
	in.Note = note
	return in, err
}

func (req interruptionRequest) dates(in *store.NewInterruption) error {
	start, startT, err := parseDay(lbl("label.start_date"), req.StartsOn)
	if err != nil {
		return err
	}
	in.StartsOn = start
	if req.EndsOn == nil || *req.EndsOn == "" {
		return nil
	}
	end, endT, err := parseDay(lbl("label.ends_on"), *req.EndsOn)
	if err != nil {
		return err
	}
	if endT.Before(startT) {
		return fieldError("work.end_before_start")
	}
	in.EndsOn = &end
	return nil
}

// hours: leave takes the whole day; every other kind needs hours per day.
func (req interruptionRequest) hours(in *store.NewInterruption) error {
	if in.Kind == "leave" {
		return nil
	}
	if req.Hours == nil {
		return fieldError("work.hours_per_day_required")
	}
	if !(*req.Hours > 0) || *req.Hours > maxFocusHours {
		return fieldError("work.bad_hours_per_day")
	}
	in.Hours = req.Hours
	return nil
}
