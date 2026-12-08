package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/persona"
)

// PrepAdd is one user addition to the prep: a bank item (ScenarioID) or a
// question the user writes for this member (New).
type PrepAdd struct {
	ScenarioID string
	New        *NewScenario
	// Restore puts a just-removed item back as it was (되돌리기): same slot, reason,
	// picker and — when already filled in — outcome and answer note. Only with ScenarioID.
	Restore *PrepItemState
}

// PrepItemState is what 빼기 drops along with the meeting_items row.
type PrepItemState struct {
	Position   int
	Reason     string
	PickedBy   string
	Outcome    string
	AnswerNote string
}

func (r PrepItemState) validate() error {
	if r.Position < 1 || r.Position > 99 {
		return invalid("prep.bad_undo_slot")
	}
	if r.PickedBy != PickedByEngine && r.PickedBy != PickedByUser {
		return invalid("prep.bad_undo_picker")
	}
	if strings.TrimSpace(r.Reason) == "" {
		return invalid("prep.undo_reason_empty")
	}
	if r.Outcome != "" && !meetingOutcomes[r.Outcome] {
		return invalid("meeting.bad_outcome")
	}
	return nil
}

// Reasons stored for user items (meeting_items.reason is required): message
// keys, saved as their text in i18n.Lang().
const (
	reasonUserBankKey    = "screen.source.picked"
	reasonUserWrittenKey = "screen.source.written"
)

// AddPrepItem adds the user's pick to the planned prep (created if needed),
// within the limits: 3 questions, 2 observation tasks, one per scenario.
func (s *SQLiteStore) AddPrepItem(ctx context.Context, memberID string, in PrepAdd) (PrepResult, error) {
	if in.Restore != nil {
		if in.New != nil {
			return PrepResult{}, invalid("prep.undo_written")
		}
		if err := in.Restore.validate(); err != nil {
			return PrepResult{}, err
		}
	}
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return PrepResult{}, err
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		scenarioID, kind, reason, err := s.resolveAdd(ctx, tx, memberID, in)
		if err != nil {
			return err
		}
		meetingID, err := s.ensurePlanned(ctx, tx, memberID)
		if err != nil {
			return err
		}
		items, err := listPrepItems(ctx, tx, meetingID)
		if err != nil {
			return err
		}
		if err := checkRoom(items, scenarioID, kind); err != nil {
			return err
		}
		position, pickedBy, outcome, note := nextPosition(items), PickedByUser, "", ""
		if r := in.Restore; r != nil {
			position, reason, pickedBy, outcome, note = r.Position, r.Reason, r.PickedBy, r.Outcome, r.AnswerNote
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO meeting_items (meeting_id, scenario_id, position, reason, picked_by, outcome, answer_note) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			meetingID, scenarioID, position, reason, pickedBy, nullIfEmpty(outcome), nullIfEmpty(note)); err != nil {
			return fmt.Errorf("insert prep item: %w", err)
		}
		return touchMeeting(ctx, tx, meetingID, s.now())
	})
	if err != nil {
		return PrepResult{}, err
	}
	return s.GetPrep(ctx, memberID)
}

func (s *SQLiteStore) resolveAdd(ctx context.Context, tx *sql.Tx, memberID string, in PrepAdd) (id, kind, reason string, err error) {
	if in.New != nil {
		id, err = s.insertScenario(ctx, tx, *in.New, i18n.T(sourceUserMemberKey), &memberID)
		return id, in.New.Kind, i18n.T(reasonUserWrittenKey), err
	}
	sc, err := pickableScenario(ctx, tx, memberID, in.ScenarioID)
	if err != nil {
		return "", "", "", err
	}
	return sc.ID, sc.Kind, i18n.T(reasonUserBankKey), nil
}

func checkRoom(items []PrepItem, scenarioID, kind string) error {
	for _, it := range items {
		if it.ScenarioID == scenarioID {
			return invalid("prep.already_in")
		}
	}
	if kind == string(persona.KindObserve) {
		if len(observationsOf(items)) >= persona.MaxObservations {
			return invalid("prep.too_many_observations", i18n.P("max", persona.MaxObservations))
		}
		return nil
	}
	if len(questionsOf(items)) >= persona.MaxQuestions {
		return invalid("prep.too_many_questions", i18n.P("max", persona.MaxQuestions))
	}
	return nil
}

func nextPosition(items []PrepItem) int {
	n := 0
	for _, it := range items {
		n = max(n, it.Position)
	}
	return n + 1
}

// RemovePrepItem (빼기) drops one item; the slot stays empty until 다시 고르기.
func (s *SQLiteStore) RemovePrepItem(ctx context.Context, memberID, scenarioID string) (PrepResult, error) {
	meetingID, err := plannedMeeting(ctx, s.db, memberID)
	if err != nil {
		return PrepResult{}, err
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM meeting_items WHERE meeting_id = ? AND scenario_id = ?`, meetingID, scenarioID)
		if err != nil {
			return fmt.Errorf("remove prep item: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return notFoundOr(err)
		}
		return touchMeeting(ctx, tx, meetingID, s.now())
	})
	if err != nil {
		return PrepResult{}, err
	}
	return s.GetPrep(ctx, memberID)
}

func notFoundOr(err error) error {
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	return ErrNotFound
}

// ReplacePrepItem (바꾸기) swaps one item for the engine's next pick of the
// same type (question or observation), keeping every other item fixed.
// exclude lists items already seen in this prep so repeated swaps move on.
func (s *SQLiteStore) ReplacePrepItem(ctx context.Context, memberID, scenarioID string, exclude []string, purpose persona.Purpose) (PrepResult, error) {
	meetingID, err := plannedMeeting(ctx, s.db, memberID)
	if err != nil {
		return PrepResult{}, err
	}
	items, err := listPrepItems(ctx, s.db, meetingID)
	if err != nil {
		return PrepResult{}, err
	}
	target, others, ok := splitItem(items, scenarioID)
	if !ok {
		return PrepResult{}, ErrNotFound
	}
	in, err := s.selectionInput(ctx, memberID, purpose)
	if err != nil {
		return PrepResult{}, err
	}
	in.Fixed, in.Exclude = picksOf(others), append([]string{scenarioID}, exclude...)
	pick, ok := replacementFor(in, target.Kind == string(persona.KindObserve))
	if !ok {
		return PrepResult{}, invalid("prep.no_alternative")
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM meeting_items WHERE meeting_id = ? AND scenario_id = ?`, meetingID, scenarioID); err != nil {
			return fmt.Errorf("replace prep item: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO meeting_items (meeting_id, scenario_id, position, reason, picked_by) VALUES (?, ?, ?, ?, ?)`,
			meetingID, pick.ScenarioID, target.Position, pick.Reason, PickedByEngine); err != nil {
			return fmt.Errorf("replace prep item: %w", err)
		}
		return touchMeeting(ctx, tx, meetingID, s.now())
	})
	if err != nil {
		return PrepResult{}, err
	}
	return s.GetPrep(ctx, memberID)
}

func splitItem(items []PrepItem, scenarioID string) (PrepItem, []PrepItem, bool) {
	var target PrepItem
	found := false
	others := []PrepItem{}
	for _, it := range items {
		if it.ScenarioID == scenarioID {
			target, found = it, true
		} else {
			others = append(others, it)
		}
	}
	return target, others, found
}

// replacementFor runs the selection for exactly one slot of the given type.
// In the settled state (중단 조건) a question swap yields the next
// "확인할 것", and there is no new observation task.
func replacementFor(in persona.SelectInput, observation bool) (persona.Pick, bool) {
	in.QuestionSlots, in.ObservationSlots = 1, 0
	if observation {
		in.QuestionSlots, in.ObservationSlots = 0, 1
	}
	sel := persona.SelectScenarios(in)
	picks := sel.Questions
	if observation {
		picks = sel.Observations
	}
	if len(picks) == 0 {
		return persona.Pick{}, false
	}
	return picks[0], true
}
