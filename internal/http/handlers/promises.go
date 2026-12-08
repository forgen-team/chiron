package handlers

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// PromiseStore is what the 약속 screens need (store.SQLiteStore, 026).
type PromiseStore interface {
	ListPromises(ctx context.Context, memberID string) ([]store.Promise, error)
	AddPromise(ctx context.Context, memberID string, in store.NewPromise) (store.Promise, error)
	UpdatePromise(ctx context.Context, id string, in store.PromisePatch) (store.Promise, error)
	CarryPromise(ctx context.Context, id string) (store.Promise, error)
	PromiseRepos(ctx context.Context, memberID string) ([]string, error)
	DeletePromise(ctx context.Context, id string) error
}

// PromisesHandler serves 약속(v5 ⑥): the 약속 section, the member 약속 tab and
// the promise row of a 1:1 (meetingId).
type PromisesHandler struct {
	Store PromiseStore
}

const (
	promiseNotFound = "promise.not_found"
	maxPromiseText  = 200
)

var (
	jiraKey = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,9}-[0-9]{1,7}$`)
	prKey   = regexp.MustCompile(`^#[0-9]{1,7}$`)
	// owner/repo#N, or the PR's address (github.com/owner/repo/pull/N…).
)

type promiseBody struct {
	Owner     *string `json:"owner"`
	Text      *string `json:"text"`
	DueOn     *string `json:"dueOn"`
	LinkKey   *string `json:"linkKey"`
	Status    *string `json:"status"`
	MeetingID string  `json:"meetingId"`
}

// All is GET /v1/promises: every promise of the members you work with.
func (h *PromisesHandler) All(w http.ResponseWriter, r *http.Request) {
	list, err := h.Store.ListPromises(r.Context(), "")
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"promises": list})
}

// List is GET /v1/members/{id}/promises.
func (h *PromisesHandler) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.Store.ListPromises(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"promises": list})
}

// Repos is GET /v1/members/{id}/promise-repos {repos}: what a bare '#N' can mean for this member
// (one → filled in on save, several → the lead picks one, none → '#N' follows any repository).
func (h *PromisesHandler) Repos(w http.ResponseWriter, r *http.Request) {
	repos, err := h.Store.PromiseRepos(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repos": repos})
}

// Create is POST /v1/members/{id}/promises {owner, text, dueOn?, linkKey?, meetingId?}.
func (h *PromisesHandler) Create(w http.ResponseWriter, r *http.Request) {
	var b promiseBody
	if !decodeJSON(w, r, &b) {
		return
	}
	in := store.NewPromise{MeetingID: strings.TrimSpace(b.MeetingID)}
	var err error
	if b.Owner != nil {
		in.Owner = *b.Owner
	}
	if in.Text, err = text(lbl("label.promise_text"), deref(b.Text), 1, maxPromiseText); err != nil {
		badRequest(w, r, err)
		return
	}
	if in.DueOn, err = promiseDue(deref(b.DueOn)); err != nil {
		badRequest(w, r, err)
		return
	}
	if in.LinkSource, in.LinkKey, err = promiseLink(deref(b.LinkKey)); err != nil {
		badRequest(w, r, err)
		return
	}
	p, err := h.Store.AddPromise(r.Context(), chi.URLParam(r, "id"), in)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

// Update is PATCH /v1/promises/{id}: text·owner·dueOn·linkKey·status, only those given.
// status done = 완료(확정), todo|doing = 아직 — either settles a 완료 후보.
func (h *PromisesHandler) Update(w http.ResponseWriter, r *http.Request) {
	var b promiseBody
	if !decodeJSON(w, r, &b) {
		return
	}
	patch := store.PromisePatch{Owner: b.Owner, Status: b.Status}
	if b.Text != nil {
		v, err := text(lbl("label.promise_text"), *b.Text, 1, maxPromiseText)
		if err != nil {
			badRequest(w, r, err)
			return
		}
		patch.Text = &v
	}
	if b.DueOn != nil {
		v, err := promiseDue(*b.DueOn)
		if err != nil {
			badRequest(w, r, err)
			return
		}
		patch.DueOn = &v
	}
	if b.LinkKey != nil {
		src, key, err := promiseLink(*b.LinkKey)
		if err != nil {
			badRequest(w, r, err)
			return
		}
		patch.LinkSource, patch.LinkKey = &src, &key
	}
	p, err := h.Store.UpdatePromise(r.Context(), chi.URLParam(r, "id"), patch)
	if err != nil {
		writeStoreError(w, r, err, promiseNotFound)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// Carry is POST /v1/promises/{id}/carry: 다음 1:1 로 넘김 (1:1 준비가 carriedAt 으로 읽는다).
func (h *PromisesHandler) Carry(w http.ResponseWriter, r *http.Request) {
	p, err := h.Store.CarryPromise(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, promiseNotFound)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// Delete is DELETE /v1/promises/{id}: a promise written by mistake.
func (h *PromisesHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.Store.DeletePromise(r.Context(), chi.URLParam(r, "id")); err != nil {
		writeStoreError(w, r, err, promiseNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// promiseDue: "" (no date) or YYYY-MM-DD.
func promiseDue(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if _, err := time.Parse(time.DateOnly, s); err != nil {
		return "", fieldError("field.bad_date", i18n.L("field", lbl("label.promise_due")))
	}
	return s, nil
}

// promiseLink reads what the lead typed: a Jira key (pay-412 → PAY-412) or a PR/MR —
// a number (#2231, 2231 → #2231; the store fills the repository), or a repository with a
// number or the PR/MR address on any code host, which the store reads (store.ParsePRLink,
// it knows the self-hosted hosts) and refuses as promise.bad_link. "" = no link.
func promiseLink(s string) (source, key string, err error) {
	s = strings.TrimSpace(s)
	switch up := strings.ToUpper(s); {
	case s == "":
		return "", "", nil
	case jiraKey.MatchString(up):
		return store.LinkJira, up, nil
	case prKey.MatchString(s):
		return store.LinkGitHub, s, nil
	case prKey.MatchString("#" + s):
		return store.LinkGitHub, "#" + s, nil
	}
	if low := strings.ToLower(s); len(low) <= 300 && strings.ContainsAny(low, "#!/") && !strings.ContainsAny(low, " \t") {
		return store.LinkGitHub, low, nil
	}
	return "", "", fieldError("promise.bad_link")
}
