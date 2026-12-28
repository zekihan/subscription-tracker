//nolint:tagliatelle // Wire names are snake_case.
package tracker

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/store"
)

const (
	opUndo = "undo"

	undid    = "Undid: "
	restored = "Restored: "

	// A call that is repeated within this time gets the ID of the change that
	// it already made.
	repeatWithin = 10 * time.Minute
)

// edit is what a change did to one record.
type edit struct {
	Table  string          `json:"table"`
	ID     string          `json:"id"`
	Before json.RawMessage `json:"before,omitempty"`
	After  json.RawMessage `json:"after,omitempty"`
}

var errChangedSince = conflict("changed since, so it can't be undone any more")

// Changed says which history entry a request made. A request that changed
// nothing, because everything was like that already, names the entry that did
// it if that was a moment ago.
type Changed struct {
	ChangeID *string `json:"change_id"`
	Changed  bool    `json:"changed"`
}

func noChange() Changed { return Changed{ChangeID: nil, Changed: false} }

// commit saves what differs from the loaded records as one history entry.
func (current *state) commit(
	ctx context.Context, op, text string, subscriptionIDs ...string,
) (Changed, error) {
	return current.commitUndo(ctx, op, text, nil, subscriptionIDs)
}

func (current *state) commitUndo(
	ctx context.Context, op, text string, undoes *string, subscriptionIDs []string,
) (Changed, error) {
	caller := callerOf(ctx)
	after := current.flatten()

	edits, err := current.save(ctx, after)
	if err != nil {
		return Changed{}, err
	}

	if len(edits) == 0 {
		return current.unchanged(ctx, caller, op)
	}

	err = current.covered(caller, op, edits)
	if err != nil {
		return Changed{}, err
	}

	body, err := json.Marshal(edits)
	if err != nil {
		return Changed{}, fmt.Errorf("encode history entry: %w", err)
	}

	change := &store.Change{
		Undoes: undoes, ID: newID(), Actor: caller.Actor, Op: op, Text: text,
		Body: store.Body(body), Request: caller.Input,
		SubscriptionIDs: subscriptionIDs, Seq: 0, CreatedAt: current.stamp,
	}

	err = current.tx.AddChange(ctx, change)
	if err != nil {
		return Changed{}, fmt.Errorf("append history entry: %w", err)
	}

	current.before = after

	return Changed{ChangeID: &change.ID, Changed: true}, nil
}

// unchanged returns the caller's latest change when this is the same request
// again, because its answer was lost.
func (current *state) unchanged(ctx context.Context, caller Caller, op string) (Changed, error) {
	latest, err := current.tx.LatestChange(ctx, caller.Actor)
	if err != nil {
		return Changed{}, fmt.Errorf("read latest change: %w", err)
	}

	if latest == nil || latest.Op != op || latest.Request != caller.Input ||
		current.now.Sub(time.UnixMicro(latest.CreatedAt)) > repeatWithin {
		return noChange(), nil
	}

	return Changed{ChangeID: &latest.ID, Changed: false}, nil
}

// save writes the rows that differ from the loaded ones, removals first.
func (current *state) save(ctx context.Context, after rows) ([]edit, error) {
	var edits []edit

	names := slices.SortedFunc(maps.Keys(after), compareKeys)
	for name := range current.before {
		if _, ok := after[name]; !ok {
			names = append(names, name)
		}
	}

	slices.SortStableFunc(names, compareKeys)

	for _, name := range names {
		if _, ok := after[name]; ok {
			continue
		}

		err := current.tx.Delete(ctx, name.table, name.id)
		if err != nil {
			return nil, fmt.Errorf("delete record: %w", err)
		}
	}

	for _, name := range names {
		was, now := current.before[name], after[name]
		if reflect.DeepEqual(was, now) {
			continue
		}

		if now != nil {
			err := current.tx.Save(ctx, name.table, now)
			if err != nil {
				return nil, fmt.Errorf("save record: %w", err)
			}
		}

		change := edit{Table: name.table, ID: name.id, Before: nil, After: nil}

		var err error

		change.Before, err = encodeRow(was)
		if err != nil {
			return nil, err
		}

		change.After, err = encodeRow(now)
		if err != nil {
			return nil, err
		}

		edits = append(edits, change)
	}

	return edits, nil
}

func compareKeys(left, right key) int {
	return cmp.Or(cmp.Compare(left.table, right.table), cmp.Compare(left.id, right.id))
}

func encodeRow(row any) (json.RawMessage, error) {
	if row == nil {
		return nil, nil
	}

	encoded, err := json.Marshal(row)
	if err != nil {
		return nil, fmt.Errorf("encode record: %w", err)
	}

	return encoded, nil
}

// UndoInput is the input of undo.
type UndoInput struct {
	ChangeID string `json:"change_id"`
}

// UndoOutput names what was reverted.
type UndoOutput struct {
	Changed

	Undone string `json:"undone"`
}

// Undo reverts a history entry while every record it changed is still as the
// entry left it.
func (svc *Service) Undo(ctx context.Context, input *UndoInput) (UndoOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (UndoOutput, error) {
		change, err := current.tx.Change(ctx, input.ChangeID)
		if err != nil {
			return UndoOutput{}, fmt.Errorf("read history entry: %w", err)
		}

		if change == nil {
			return UndoOutput{}, &Error{
				Code: CodeNotFound, Message: "change_id not found", field: "", rule: "",
			}
		}

		earlier, err := current.undoneBefore(ctx, change.ID)
		if err != nil || earlier != nil {
			return UndoOutput{
				Changed: Changed{ChangeID: earlier, Changed: false}, Undone: change.Text,
			}, err
		}

		reverted, err := current.revert(change)
		if err != nil {
			return UndoOutput{}, err
		}

		current.build(reverted)

		result, err := current.commitUndo(
			ctx, opUndo, undoText(change), &change.ID, change.SubscriptionIDs,
		)

		return UndoOutput{Changed: result, Undone: change.Text}, err
	})
}

func undoText(change *store.Change) string {
	if change.Op != opUndo {
		return undid + change.Text
	}

	if text, ok := strings.CutPrefix(change.Text, undid); ok {
		return restored + text
	}

	return undid + strings.TrimPrefix(change.Text, restored)
}

// undoneBefore returns the entry that already reverted a change, as long as
// that still holds.
func (current *state) undoneBefore(ctx context.Context, id string) (*string, error) {
	undo, err := current.tx.LatestUndo(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("read undo entry: %w", err)
	}

	if undo == nil {
		return nil, nil //nolint:nilnil // It wasn't undone.
	}

	_, err = current.unedited(undo)
	if err != nil {
		return nil, nil //nolint:nilnil,nilerr // Something changed since that undo.
	}

	return &undo.ID, nil
}

// unedited returns the edits of an entry if every record is still as the entry
// left it.
func (current *state) unedited(change *store.Change) ([]edit, error) {
	var edits []edit

	err := json.Unmarshal([]byte(change.Body), &edits)
	if err != nil {
		return nil, fmt.Errorf("decode history entry: %w", err)
	}

	for _, one := range edits {
		row, ok := current.before[key{one.Table, one.ID}]
		if ok != (one.After != nil) {
			return nil, errChangedSince
		}

		if !ok {
			continue
		}

		left, err := decodeRow(one.Table, one.After)
		if err != nil {
			return nil, err
		}

		same, err := sameRow(row, left)
		if err != nil {
			return nil, err
		}

		if !same {
			return nil, errChangedSince
		}
	}

	return edits, nil
}

func sameRow(left, right any) (bool, error) {
	one, err := encodeRow(left)
	if err != nil {
		return false, err
	}

	other, err := encodeRow(right)

	return bytes.Equal(one, other), err
}

// revert returns the records as they are without a change.
func (current *state) revert(change *store.Change) (rows, error) {
	edits, err := current.unedited(change)
	if err != nil {
		return nil, err
	}

	reverted, err := current.without(edits)
	if err != nil {
		return nil, err
	}

	forgetRemovedCharges(reverted)

	if movedAcrossEnd(current.before, reverted) || !consistent(current.before, reverted) ||
		!current.sound(reverted, change.SubscriptionIDs) {
		return nil, errChangedSince
	}

	return reverted, nil
}

// rowsBefore returns the records as they were before a change, or nil when
// something changed since.
func (current *state) rowsBefore(ctx context.Context, changeID string) (rows, error) {
	change, err := current.tx.Change(ctx, changeID)
	if err != nil {
		return nil, fmt.Errorf("read latest change: %w", err)
	}

	edits, err := current.unedited(change)
	if err != nil {
		return nil, nil //nolint:nilnil,nilerr // It can't be told any more.
	}

	return current.without(edits)
}

// at returns the state with other records.
func (current *state) at(stored rows) *state {
	other := *current
	other.build(stored)

	return &other
}

// without returns the records with some edits taken back.
func (current *state) without(edits []edit) (rows, error) {
	reverted := maps.Clone(current.before)

	for _, one := range edits {
		name := key{one.Table, one.ID}

		if one.Before != nil {
			row, decodeErr := decodeRow(one.Table, one.Before)
			if decodeErr != nil {
				return nil, decodeErr
			}

			reverted[name] = row
		} else {
			current.revertCreated(reverted, name)
		}
	}

	return reverted, nil
}

// revertCreated takes back a new record. A charge whose recording is undone
// counts as removed, so that the same mail is recognized later.
func (current *state) revertCreated(reverted rows, name key) {
	if charge, ok := reverted[name].(store.Charge); ok && charge.RemovedAt == nil {
		charge.RemovedAt = &current.stamp
		reverted[name] = charge

		return
	}

	delete(reverted, name)
}

func subscriptionOf(row any) string {
	switch row := row.(type) {
	case store.Subscription:
		return row.ID
	case store.Price:
		return row.SubscriptionID
	case store.Charge:
		return row.SubscriptionID
	default:
		return ""
	}
}

// forgetRemovedCharges drops the removed charges of a subscription that is
// taken back. One that wasn't removed stands in the way of that.
func forgetRemovedCharges(reverted rows) {
	for name, row := range reverted {
		if charge, ok := row.(store.Charge); ok && charge.RemovedAt != nil &&
			reverted[key{store.Subscriptions, charge.SubscriptionID}] == nil {
			delete(reverted, name)
		}
	}
}

// movedAcrossEnd reports a price that would move across an end date.
func movedAcrossEnd(before, after rows) bool {
	for name, row := range before {
		was, ok := row.(store.Price)
		if !ok {
			continue
		}

		now, kept := after[name].(store.Price)
		sub, found := after[key{store.Subscriptions, was.SubscriptionID}].(store.Subscription)

		if !kept || !found {
			continue
		}

		low := min(was.FirstChargeOn, now.FirstChargeOn)
		high := max(was.FirstChargeOn, now.FirstChargeOn)

		if slices.ContainsFunc(sub.EndDates, func(end date.Date) bool {
			return low < end && end <= high
		}) {
			return true
		}
	}

	return false
}

// consistent checks what an undo leaves: every record of a subscription still
// has it, each subscription has a price on every first charge date, and a
// payment method that goes away isn't in use. A subscription that comes back
// after its payment method was removed comes back without one.
//
//nolint:gocyclo // One case for each kind of record.
func consistent(before, after rows) bool {
	starts := make(map[string]map[date.Date]bool)
	names := make(map[string]bool)

	for name, row := range after {
		switch row := row.(type) {
		case store.PaymentMethod:
			if names[normalizeName(row.Name)] {
				return false
			}

			names[normalizeName(row.Name)] = true
		case store.Subscription:
			if row.PaidWith == nil || after[key{store.PaymentMethods, *row.PaidWith}] != nil {
				continue
			}

			// Only a subscription that comes back does so without it.
			if before[name] != nil {
				return false
			}

			row.PaidWith = nil
			after[name] = row
		case store.Price:
			if starts[row.SubscriptionID] == nil {
				starts[row.SubscriptionID] = make(map[date.Date]bool)
			}

			if starts[row.SubscriptionID][row.FirstChargeOn] {
				return false
			}

			starts[row.SubscriptionID][row.FirstChargeOn] = true
		}
	}

	for _, row := range after {
		if id := subscriptionOf(row); id != "" &&
			(after[key{store.Subscriptions, id}] == nil || len(starts[id]) == 0) {
			return false
		}
	}

	return true
}

// HistoryInput is the input of list_history.
type HistoryInput struct {
	Limit          *int   `json:"limit,omitempty"`
	SubscriptionID string `json:"subscription_id,omitempty"`
	Cursor         string `json:"cursor,omitempty"`
}

// HistoryEntry is one change.
type HistoryEntry struct {
	ID              string   `json:"id"`
	At              string   `json:"at"`
	By              string   `json:"by"`
	Text            string   `json:"text"`
	SubscriptionIDs []string `json:"subscription_ids"`
	CanUndo         bool     `json:"can_undo"`
}

// HistoryOutput is a page of history, the newest first.
type HistoryOutput struct {
	NextCursor *string        `json:"next_cursor"`
	Changes    []HistoryEntry `json:"changes"`
}

var actorNames = map[string]string{
	ActorPWA: "PWA", ActorClaude: "Claude", ActorChatGPT: "ChatGPT", ActorAgent: "Agent",
}

// ListHistory returns changes, the newest first.
func (svc *Service) ListHistory(ctx context.Context, input *HistoryInput) (HistoryOutput, error) {
	return read(ctx, svc, func(current *state) (HistoryOutput, error) {
		return current.history(ctx, input)
	})
}

func (current *state) history(ctx context.Context, input *HistoryInput) (HistoryOutput, error) {
	const usual, most = 20, 100

	limit := usual
	if input.Limit != nil {
		limit = *input.Limit
	}

	if limit < 1 || limit > most {
		return HistoryOutput{}, invalid("limit", "must be between 1 and 100")
	}

	before := int64(math.MaxInt64)

	if input.Cursor != "" {
		change, err := current.tx.Change(ctx, input.Cursor)
		if err != nil {
			return HistoryOutput{}, fmt.Errorf("read history cursor: %w", err)
		}

		if change == nil {
			return HistoryOutput{}, invalid("cursor", "is unknown")
		}

		before = change.Seq
	}

	changes, err := current.tx.Changes(ctx, input.SubscriptionID, before, limit+1)
	if err != nil {
		return HistoryOutput{}, fmt.Errorf("read history: %w", err)
	}

	output := HistoryOutput{NextCursor: nil, Changes: make([]HistoryEntry, 0, len(changes))}

	if len(changes) > limit {
		changes = changes[:limit]
		output.NextCursor = &changes[limit-1].ID
	}

	for index := range changes {
		change := &changes[index]
		_, undoErr := current.revert(change)

		output.Changes = append(output.Changes, HistoryEntry{
			ID: change.ID, At: timestamp(change.CreatedAt), By: actorNames[change.Actor],
			Text: change.Text, SubscriptionIDs: change.SubscriptionIDs, CanUndo: undoErr == nil,
		})
	}

	return output, nil
}

func timestamp(micros int64) string {
	return time.UnixMicro(micros).UTC().Format(time.RFC3339)
}
