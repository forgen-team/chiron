// Package work turns stored work records into the forecast inputs and
// back into what the allocation screens show (S5-1, S5-3): ranges and reasons
// per member in name order, never a rank, score or speed multiplier.
package work

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/forgen-team/chiron/internal/forecast"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// Store is the part of the store the planner reads and writes.
type Store interface {
	ListMembers(ctx context.Context) ([]store.Member, error)
	ListWorkItems(ctx context.Context, f store.WorkItemFilter) ([]store.WorkItem, error)
	ListInterruptions(ctx context.Context, memberID, since string) ([]store.Interruption, error)
	ListEstimateReviews(ctx context.Context, memberID string) ([]store.EstimateReview, error)
	ListWorkTypes(ctx context.Context, withArchived bool) ([]store.WorkType, error)
	ListForecasts(ctx context.Context, workItemID string) ([]store.Forecast, error)
	ListCheckedForecasts(ctx context.Context) ([]store.CheckedForecast, error)
	SaveForecast(ctx context.Context, f store.Forecast) (store.Forecast, error)
	FixAssignment(ctx context.Context, item *store.NewWorkItem, existingID string, f store.Forecast) (store.WorkItem, store.Forecast, error)
	FixBundle(ctx context.Context, items []store.FixItem) ([]store.WorkItem, []store.Forecast, error)
	Holidays(ctx context.Context) ([]store.Holiday, error)
}

// Planner runs allocation simulations against the store.
type Planner struct {
	Store Store
	// Now is the clock (tests pin it).
	Now func() time.Time
	// Params overrides forecast.DefaultParams (zero value = defaults).
	Params *forecast.Params
	// State feeds the state link (nil = every plan unwidened).
	State StateSource
}

// MaxSeed keeps seeds exact in JavaScript numbers (2^53 − 1), so the screen
// can carry one in the address and send it back unchanged.
const MaxSeed = 1<<53 - 1

// MaxCandidates [제안값]: a team lead's direct reports fit comfortably.
const MaxCandidates = 20

// Notice is the fixed allocation text, in i18n.Lang().
func Notice() string { return i18n.T("screen.work.notice") }

// ErrInvalid wraps request problems the user can fix (handlers answer 400).
var ErrInvalid = errors.New("work: invalid request")

// invalidInput is an ErrInvalid whose message is a key (an *i18n.Error inside).
func invalidInput(key string, params ...i18n.Param) error {
	return fmt.Errorf("%w: %w", ErrInvalid, i18n.E(key, params...))
}

// Request is one simulation: an existing planned item (WorkItemID) or a new
// one (Title, TypeKey, EstimateHours), the members to try, and the seed.
type Request struct {
	WorkItemID    string
	Title         string
	TypeKey       string
	EstimateHours float64
	Start         time.Time // date; zero = today
	// StartOn is the first day this task may be worked on (date; zero = Start).
	// Work already queued for a member keeps running from Start.
	StartOn    time.Time
	Candidates []string
	Seed       *uint64 // nil = pick one
	// StateOff lists members whose state link is off for this run ("이번엔
	// 끄기"); the fixed forecast records it as state_link "disabled".
	StateOff []string
}

func (p *Planner) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Planner) params() forecast.Params {
	if p.Params != nil {
		return *p.Params
	}
	return forecast.DefaultParams()
}

func (p *Planner) today() time.Time { return dayOf(p.now()) }

// notBefore is the day a task may start, or the zero time when it follows
// the queue before it (no later than start).
func notBefore(startOn, start time.Time) time.Time {
	if startOn.IsZero() || !dayOf(startOn).After(start) {
		return time.Time{}
	}
	return dayOf(startOn)
}

func pickSeed(seed *uint64) uint64 {
	if seed != nil {
		return *seed
	}
	return rand.Uint64N(MaxSeed + 1)
}

// fit builds the model from every finished item as of today.
func (p *Planner) fit(d *memberData) (*forecast.Model, error) {
	obs, err := observations(d.items)
	if err != nil {
		return nil, err
	}
	return forecast.Fit(obs, p.now(), d.state.params(p.params()))
}
