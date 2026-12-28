package tracker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/rates"
	"github.com/zekihan/subscription-tracker/internal/store"
)

// Who can make a change.
const (
	ActorPWA     = "pwa"
	ActorClaude  = "claude"
	ActorChatGPT = "chatgpt"
	ActorAgent   = "agent"
)

// A write waits this long for the rates of a new currency or an earlier date.
const rateWait = 4 * time.Second

var errNeedsRates = errors.New("rates are missing")

// RateSource fetches exchange rates.
type RateSource interface {
	Missing(needs rates.Needs, ranges map[string]store.RateRange) rates.Needs
	Update(ctx context.Context, needs rates.Needs) error
	Wake()
}

// Service answers the API and the MCP tools.
type Service struct {
	store    *store.Store
	rates    RateSource
	clock    func() time.Time
	location *time.Location
}

// NewService returns the service. Source may be nil in tests that need no
// exchange rates.
func NewService(
	st *store.Store, location *time.Location, clock func() time.Time, source RateSource,
) *Service {
	return &Service{store: st, rates: source, clock: clock, location: location}
}

// Caller is who makes a request, and the ID it can be repeated with.
type Caller struct {
	// Seen has the revs of the records that the change is based on.
	Seen  map[string]string
	Actor string
	OpID  string
	// Request identifies what an op ID was used for.
	Request string
	// Input identifies the operation's input, however it was written.
	Input string
}

type callerKey struct{}

// WithActor names who makes the requests of a context.
func WithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, callerKey{}, Caller{
		Actor: actor, OpID: "", Request: "", Input: "", Seen: nil,
	})
}

// WithOp is WithActor for a request that can be repeated: with the same ID and
// input it is applied once. It is refused when one of the records in seen isn't
// as it was any more.
func WithOp(
	ctx context.Context, actor, opID, op string, input []byte, seen map[string]string,
) context.Context {
	return context.WithValue(ctx, callerKey{}, Caller{
		Actor: actor, OpID: opID, Request: digest(append([]byte(op+"\n"), input...)), Input: "",
		Seen: seen,
	})
}

func withInput(ctx context.Context, input any) (context.Context, error) {
	encoded, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("encode input: %w", err)
	}

	caller := callerOf(ctx)
	caller.Input = digest(encoded)

	return context.WithValue(ctx, callerKey{}, caller), nil
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

func callerOf(ctx context.Context) Caller {
	caller, ok := ctx.Value(callerKey{}).(Caller)
	if !ok {
		return Caller{Actor: ActorAgent, OpID: "", Request: "", Input: "", Seen: nil}
	}

	return caller
}

// Prune removes history and repeated requests outside their retention.
func (svc *Service) Prune(ctx context.Context) error {
	err := svc.store.Write(ctx, func(ctx context.Context, tx *store.Tx) error {
		return tx.Prune(ctx, svc.clock())
	})
	if err != nil {
		return fmt.Errorf("prune history: %w", err)
	}

	return nil
}

// Needs returns the exchange rates that the records need.
func (svc *Service) Needs(ctx context.Context) (rates.Needs, error) {
	return read(ctx, svc, func(current *state) (rates.Needs, error) { return current.needs(), nil })
}

func read[Out any](
	ctx context.Context, svc *Service, run func(*state) (Out, error),
) (Out, error) {
	var output Out

	err := svc.store.Read(ctx, func(ctx context.Context, tx *store.Tx) error {
		current, err := svc.load(ctx, tx)
		if err != nil {
			return err
		}

		output, err = run(current)

		return err
	})
	if err != nil {
		return output, unwrapped(err)
	}

	return output, nil
}

// write runs a change in one transaction. Run changes the loaded records and
// calls commit. A request that was applied before returns its first result.
func write[Out any](
	ctx context.Context, svc *Service, run func(context.Context, *state) (Out, error),
) (Out, error) {
	output, needs, err := attempt(ctx, svc, run, true)
	if !errors.Is(err, errNeedsRates) {
		return output, unwrapped(err)
	}

	waiting, cancel := context.WithTimeout(ctx, rateWait)
	defer cancel()

	// Without the rates the change is saved as well, and what it can't convert
	// is named. The fetcher remembers the failure and tries again later.
	late := svc.rates.Update(waiting, needs) != nil

	output, _, err = attempt(ctx, svc, run, false)

	if late {
		// Only now are the needs of the change there to be seen.
		svc.rates.Wake()
	}

	return output, unwrapped(err)
}

func attempt[Out any](
	ctx context.Context, svc *Service, run func(context.Context, *state) (Out, error), first bool,
) (Out, rates.Needs, error) {
	var (
		output  Out
		missing rates.Needs
	)

	caller := callerOf(ctx)

	err := svc.store.Write(ctx, func(ctx context.Context, tx *store.Tx) error {
		done, err := applied(ctx, tx, caller, &output)
		if err != nil || done {
			return err
		}

		current, err := svc.load(ctx, tx)
		if err != nil {
			return err
		}

		err = current.unchangedSince(caller.Seen)
		if err != nil {
			return err
		}

		output, err = run(ctx, current)
		if err != nil {
			return err
		}

		if first && svc.rates != nil {
			ranges, rangeErr := tx.RateRanges(ctx)
			if rangeErr != nil {
				return fmt.Errorf("read rate ranges: %w", rangeErr)
			}

			missing = svc.rates.Missing(current.needs(), ranges)
			if len(missing) > 0 {
				return errNeedsRates
			}
		}

		return remember(ctx, tx, caller, output, current.now)
	})

	return output, missing, err //nolint:wrapcheck // unwrapped adds the context.
}

func applied(ctx context.Context, tx *store.Tx, caller Caller, output any) (bool, error) {
	if caller.OpID == "" {
		return false, nil
	}

	if !validID(caller.OpID) {
		return false, invalid("op_id", "must be an uppercase ULID")
	}

	before, err := tx.AppliedOp(ctx, caller.OpID)
	if err != nil || before == nil {
		return false, err //nolint:wrapcheck // unwrapped adds the context.
	}

	if before.Request != caller.Request {
		return false, conflict("op_id was used for another change")
	}

	err = json.Unmarshal([]byte(before.Result), output)
	if err != nil {
		return false, fmt.Errorf("decode applied result: %w", err)
	}

	return true, nil
}

func remember(
	ctx context.Context, tx *store.Tx, caller Caller, output any, now time.Time,
) error {
	if caller.OpID == "" {
		return nil
	}

	encoded, err := json.Marshal(output)
	if err != nil {
		return fmt.Errorf("encode applied result: %w", err)
	}

	//nolint:wrapcheck // unwrapped adds the context.
	return tx.SaveAppliedOp(ctx, caller.OpID, store.AppliedOp{
		Request: caller.Request, Result: string(encoded),
	}, now)
}

// unwrapped returns a refusal as it is and gives any other error its context.
func unwrapped(err error) error {
	if err == nil {
		return nil
	}

	if refusal, ok := errors.AsType[*Error](err); ok {
		return refusal
	}

	return fmt.Errorf("subscription records: %w", err)
}

func (svc *Service) today() date.Date { return date.In(svc.clock(), svc.location) }
