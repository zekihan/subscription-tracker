package store

import (
	"context"
	"time"
)

const (
	// Retention is how long history entries are kept.
	Retention = 365 * 24 * time.Hour
	// OpRetention is how long a request can be repeated with the same result.
	OpRetention = 30 * 24 * time.Hour
)

// Change is a history entry.
type Change struct {
	// Undoes is the ID of the entry that this one reverted.
	Undoes *string `db:"undoes"`
	ID     string  `db:"id"`
	Actor  string  `db:"actor"`
	Op     string  `db:"op"`
	Text   string  `db:"text"`
	Body   Body    `db:"body"`
	// Request identifies the input, to recognize it when it is repeated.
	Request         string       `db:"request"`
	SubscriptionIDs List[string] `db:"subscription_ids"`
	Seq             int64        `db:"seq"`
	CreatedAt       int64        `db:"created_at"`
}

const changeColumns = "seq, id, actor, op, text, subscription_ids, undoes, body, request, created_at"

// AddChange appends a history entry.
func (tx *Tx) AddChange(ctx context.Context, change *Change) error {
	return tx.exec(ctx, `
		INSERT INTO changes (id, actor, op, text, subscription_ids, undoes, body,
			request, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		change.ID, change.Actor, change.Op, change.Text, change.SubscriptionIDs, change.Undoes,
		change.Body, change.Request, change.CreatedAt)
}

// Change returns an entry by its ID, or nil.
func (tx *Tx) Change(ctx context.Context, id string) (*Change, error) {
	return find[Change](ctx, tx, "SELECT "+changeColumns+" FROM changes WHERE id = ?", id)
}

// LatestUndo returns the newest entry that reverted another one, or nil.
func (tx *Tx) LatestUndo(ctx context.Context, id string) (*Change, error) {
	return find[Change](ctx, tx,
		"SELECT "+changeColumns+" FROM changes WHERE undoes = ? ORDER BY seq DESC LIMIT 1", id)
}

// LatestChange returns the newest entry of an actor, or nil.
func (tx *Tx) LatestChange(ctx context.Context, actor string) (*Change, error) {
	return find[Change](ctx, tx,
		"SELECT "+changeColumns+" FROM changes WHERE actor = ? ORDER BY seq DESC LIMIT 1", actor)
}

// Changes returns entries older than a sequence number, the newest first, for
// one subscription or for all.
func (tx *Tx) Changes(
	ctx context.Context, subscriptionID string, before int64, limit int,
) ([]Change, error) {
	return list[Change](ctx, tx, "SELECT "+changeColumns+` FROM changes
		WHERE seq < ? AND (? = '' OR EXISTS (
			SELECT 1 FROM json_each(changes.subscription_ids) WHERE value = ?
		)) ORDER BY seq DESC LIMIT ?`, before, subscriptionID, subscriptionID, limit)
}

// LatestTime returns the time of the newest entry in microseconds, or 0.
func (tx *Tx) LatestTime(ctx context.Context) (int64, error) {
	latest, err := find[int64](ctx, tx, "SELECT created_at FROM changes ORDER BY seq DESC LIMIT 1")
	if latest == nil {
		return 0, err
	}

	return *latest, nil
}

// AppliedOp is a request that was applied, and what it returned.
type AppliedOp struct {
	Request string `db:"request"`
	Result  string `db:"result"`
}

// AppliedOp returns an applied request, or nil.
func (tx *Tx) AppliedOp(ctx context.Context, id string) (*AppliedOp, error) {
	return find[AppliedOp](ctx, tx, "SELECT request, result FROM applied_ops WHERE op_id = ?", id)
}

// SaveAppliedOp remembers an applied request.
func (tx *Tx) SaveAppliedOp(ctx context.Context, id string, op AppliedOp, now time.Time) error {
	return tx.exec(ctx,
		"INSERT INTO applied_ops (op_id, request, result, created_at) VALUES (?, ?, ?, ?)",
		id, op.Request, op.Result, now.UnixMicro())
}

// Prune removes entries and applied requests outside their retention.
func (tx *Tx) Prune(ctx context.Context, now time.Time) error {
	err := tx.exec(ctx,
		"DELETE FROM changes WHERE created_at < ?", now.Add(-Retention).UnixMicro())
	if err != nil {
		return err
	}

	return tx.exec(ctx,
		"DELETE FROM applied_ops WHERE created_at < ?", now.Add(-OpRetention).UnixMicro())
}
