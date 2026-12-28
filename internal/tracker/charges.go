//nolint:tagliatelle,govet // Wire names are snake_case and fields stay in the order of docs/API.md.
package tracker

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
	"github.com/zekihan/subscription-tracker/internal/rules"
)

// Names of the operations on charges.
const (
	OpRecordCharges = "record_charges"
	OpDecideCharge  = "decide_charge"
	OpUpdateCharge  = "update_charge"
	OpRemoveCharges = "remove_charges"
)

const (
	maxCharges = 60
	maxCopies  = 20
)

// Results of record_charges.
const (
	ResultCounted         = "counted"
	ResultWaiting         = "waiting"
	ResultRepeat          = "repeat"
	ResultAlreadyRecorded = "already recorded"
	ResultRemovedBefore   = "removed before"
)

// ChargeInput is an entry of record_charges.
type ChargeInput struct {
	Source           string       `json:"source,omitempty"`
	Kind             string       `json:"kind,omitempty"`
	Date             *string      `json:"date,omitempty"`
	Amount           *AmountInput `json:"amount"`
	Currency         string       `json:"currency"`
	OriginalAmount   *AmountInput `json:"original_amount,omitempty"`
	OriginalCurrency *string      `json:"original_currency,omitempty"`
	BillingDate      *string      `json:"billing_date,omitempty"`
	Note             string       `json:"note,omitempty"`
	Copies           *int         `json:"copies,omitempty"`
}

// RecordInput is the input of record_charges.
type RecordInput struct {
	ID      string        `json:"id"`
	Charges []ChargeInput `json:"charges"`
	// Wrong has an error for each entry that couldn't be read as a whole.
	wrong []*Error
}

// RecordResult says what became of one entry.
type RecordResult struct {
	Result      string     `json:"result"`
	ChargeIDs   []string   `json:"charge_ids"`
	Date        date.Date  `json:"date"`
	BillingDate *date.Date `json:"billing_date"`
	Waiting     *Waiting   `json:"waiting"`
}

// RecordOutput has one result for each entry, and the earlier charges that
// wait because of them.
type RecordOutput struct {
	Changed

	Results      []RecordResult `json:"results"`
	NowWaiting   []Charge       `json:"now_waiting"`
	Subscription Subscription   `json:"subscription"`
}

// RecordCharges stores receipts and statement lines unless they are there
// already.
func (svc *Service) RecordCharges(ctx context.Context, input *RecordInput) (RecordOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (RecordOutput, error) {
		sub, err := current.find(input.ID)
		if err != nil {
			return RecordOutput{}, err
		}

		if len(input.Charges) < 1 || len(input.Charges) > maxCharges {
			return RecordOutput{}, invalid("charges", "must have 1 to 60 entries")
		}

		records, err := current.newRecords(sub, input)
		if err != nil {
			return RecordOutput{}, err
		}

		waited := waitingRecords(sub)

		var (
			added, filled []*rules.Record
			outcomes      = make([]rules.Recorded, 0, len(records))
		)

		for index, record := range records {
			copies := 1
			if given := input.Charges[index].Copies; given != nil {
				copies = *given
			}

			outcome := sub.Record(record, copies, newID)
			outcomes = append(outcomes, outcome)
			added = append(added, outcome.Added...)
			filled = append(filled, outcome.Filled...)
		}

		output := RecordOutput{
			Changed: noChange(), Results: make([]RecordResult, 0, len(outcomes)),
			NowWaiting: []Charge{}, Subscription: noView(),
		}
		for _, outcome := range outcomes {
			output.Results = append(output.Results, current.recordResult(sub, outcome))
		}

		output.NowWaiting = current.nowWaiting(sub, outcomes, output.Results, waited)

		output.Changed, err = current.commit(
			ctx, OpRecordCharges, sub.row.Name+": "+current.recordedText(added, filled), sub.row.ID,
		)
		output.Subscription = current.view(sub)

		return output, err
	})
}

// nowWaiting returns the charges that wait because of the new ones, and those
// of the entries themselves that no result has, as with copies.
func (current *state) nowWaiting(
	sub *subscription, outcomes []rules.Recorded, results []RecordResult,
	waited map[*rules.Record]bool,
) []Charge {
	charges := []Charge{}

	for _, waiting := range sub.Waiting() {
		view := current.waitingView(sub, waiting)

		if slices.ContainsFunc(results, func(result RecordResult) bool {
			return result.Waiting != nil && result.Waiting.ChargeID == view.Waiting.ChargeID
		}) {
			continue
		}

		if !slices.ContainsFunc(waiting.Records(), func(record *rules.Record) bool {
			return waited[record]
		}) || slices.ContainsFunc(outcomes, func(outcome rules.Recorded) bool {
			return slices.ContainsFunc(outcome.Matches, waiting.Has)
		}) {
			charges = append(charges, view)
		}
	}

	return charges
}

func waitingRecords(sub *subscription) map[*rules.Record]bool {
	records := make(map[*rules.Record]bool)

	for _, waiting := range sub.Waiting() {
		for _, record := range waiting.Records() {
			records[record] = true
		}
	}

	return records
}

func (current *state) recordedText(added, filled []*rules.Record) string {
	switch {
	case len(added) == 1:
		return current.recordOnText(added[0])
	case len(added) == 0 && len(filled) > 0:
		return "printed amount added to " + current.recordOnText(filled[0])
	case len(added) == 0:
		return ""
	}

	first, last := date.Max, date.Min
	for _, record := range added {
		first, last = min(first, record.On), max(last, record.On)
	}

	text := counted(len(added), "charge", "charges") + ", " + current.dayText(first)
	if first != last {
		text += " to " + current.dayText(last)
	}

	return text
}

func (current *state) recordResult(sub *subscription, outcome rules.Recorded) RecordResult {
	records := append(slices.Clone(outcome.Matches), outcome.Added...)
	result := RecordResult{
		Result: ResultAlreadyRecorded, ChargeIDs: make([]string, 0, len(records)),
		Date: records[0].On, BillingDate: nil, Waiting: nil,
	}

	for _, record := range records {
		result.ChargeIDs = append(result.ChargeIDs, record.ID)
	}

	if len(outcome.Added) == 0 && !slices.ContainsFunc(records, func(record *rules.Record) bool {
		return !record.Removed()
	}) {
		result.Result = ResultRemovedBefore

		return result
	}

	for _, waiting := range sub.Waiting() {
		if slices.ContainsFunc(records, waiting.Has) {
			result.Waiting = current.waitingFor(waiting)

			break
		}
	}

	for _, charge := range sub.Counted() {
		if slices.ContainsFunc(records, charge.Has) {
			result.BillingDate = sub.BillingDate(charge)
		}
	}

	switch {
	case len(outcome.Added) == 0:
	case result.Waiting != nil:
		result.Result = ResultWaiting
	case slices.ContainsFunc(outcome.Added, func(record *rules.Record) bool {
		return sub.RepeatOf(record) != nil
	}):
		result.Result = ResultRepeat
	default:
		result.Result = ResultCounted
	}

	return result
}

// newRecords checks every entry before the first one is recorded.
func (current *state) newRecords(
	sub *subscription, input *RecordInput,
) ([]*rules.Record, error) {
	var found problems

	records := make([]*rules.Record, 0, len(input.Charges))

	for index := range input.Charges {
		record, errs := current.newRecord(sub, &input.Charges[index])
		found.at("charges", index, input.problemsOf(index, errs)...)

		records = append(records, record)
	}

	return records, found.refusal()
}

func (current *state) newRecord(sub *subscription, input *ChargeInput) (*rules.Record, []error) {
	var errs []error

	if input.Copies != nil && (*input.Copies < 1 || *input.Copies > maxCopies) {
		errs = append(errs, invalid("copies", "must be between 1 and 20"))
	}

	record := &rules.Record{
		ID:          "",
		Source:      rules.Receipt,
		Kind:        rules.Regular,
		Currency:    "",
		Note:        "",
		Original:    nil,
		BillingDate: nil,
		PairWith:    "",
		ApartFrom:   nil,
		VersionOf:   "",
		Amount:      0,
		RecordedAt:  current.stamp,
		RemovedAt:   0,
		On:          0,
		Accepted:    false,
		KeepPrice:   false,
	}
	fields := &UpdateChargeInput{
		ChargeID: "", Source: nil, Kind: nil, Date: input.Date, Amount: input.Amount, Currency: nil,
		OriginalAmount: optional(input.OriginalAmount), KeepPrice: nil,
		OriginalCurrency: optional(input.OriginalCurrency),
		BillingDate:      optional(input.BillingDate), Note: &input.Note,
	}

	if input.Source != "" {
		fields.Source = &input.Source
	}

	if input.Kind != "" {
		fields.Kind = &input.Kind
	}

	if input.Amount == nil {
		errs = append(errs, invalid("amount", "is required"))
	}

	switch {
	case input.Currency != "":
		fields.Currency = &input.Currency
	case input.Source == rules.Statement:
		record.Currency = money.Home
	default:
		errs = append(errs, invalid("currency", "is required"))
	}

	if input.Date == nil {
		on, err := current.usualDate(sub, input)
		if err != nil {
			errs = append(errs, err)
		}

		record.On = on
	}

	return record, append(errs, current.applyCharge(record, fields)...)
}

func optional[T any](value *T) Optional[T] {
	if value == nil {
		return none[T]()
	}

	return some(*value)
}

// usualDate is the date of an entry without one: the latest billing date for a
// regular receipt, and today for an extra charge or a refund.
func (current *state) usualDate(sub *subscription, input *ChargeInput) (date.Date, error) {
	if input.Source == rules.Statement {
		return 0, invalid("date", "is required for a statement line")
	}

	if input.Kind == rules.Extra || input.Kind == rules.Refund {
		return current.today, nil
	}

	for _, billing := range slices.Backward(sub.Due(current.today)) {
		if !billing.Price.Free() {
			return billing.On, nil
		}
	}

	return 0, invalid("date", "is required, because there is no billing date up to today")
}

// UpdateChargeInput is the input of update_charge.
type UpdateChargeInput struct {
	ChargeID         string                `json:"charge_id"`
	Source           *string               `json:"source,omitempty"`
	Kind             *string               `json:"kind,omitempty"`
	Date             *string               `json:"date,omitempty"`
	Amount           *AmountInput          `json:"amount,omitempty"`
	Currency         *string               `json:"currency,omitempty"`
	OriginalAmount   Optional[AmountInput] `json:"original_amount,omitzero"`
	OriginalCurrency Optional[string]      `json:"original_currency,omitzero"`
	BillingDate      Optional[string]      `json:"billing_date,omitzero"`
	KeepPrice        *bool                 `json:"keep_price,omitempty"`
	Note             *string               `json:"note,omitempty"`
}

// applyCharge changes a record by the fields that were given, and returns
// everything that is wrong with them.
func (current *state) applyCharge(record *rules.Record, fields *UpdateChargeInput) []error {
	err := applySource(record, fields)
	if err != nil {
		// What the other fields may be depends on it.
		return []error{err}
	}

	return slices.DeleteFunc([]error{
		current.applyDate(record, fields), applyAmount(record, fields),
		applyOriginal(record, fields), applyBillingDate(record, fields),
		applyRemarks(record, fields),
	}, func(err error) bool { return err == nil })
}

func applySource(record *rules.Record, fields *UpdateChargeInput) error {
	if fields.Source != nil {
		record.Source = *fields.Source
	}

	if fields.Kind != nil {
		record.Kind = *fields.Kind
	}

	if record.Source != rules.Receipt && record.Source != rules.Statement {
		return invalid("source", "must be receipt or statement")
	}

	if !slices.Contains([]string{rules.Regular, rules.Extra, rules.Refund}, record.Kind) {
		return invalid("kind", "must be regular, extra or refund")
	}

	return nil
}

func (current *state) applyDate(record *rules.Record, fields *UpdateChargeInput) error {
	if fields.Date != nil {
		on, err := parseDate("date", *fields.Date)
		if err != nil {
			return err
		}

		record.On = on
	}

	if record.On > current.today {
		return invalid("date", "must not be in the future")
	}

	return nil
}

func applyAmount(record *rules.Record, fields *UpdateChargeInput) error {
	if record.Currency == "" && (fields.Amount == nil || fields.Currency == nil) {
		return nil // newRecord says what is missing.
	}

	if fields.Currency != nil {
		code, err := parseCurrency("currency", *fields.Currency)
		if err != nil {
			return err
		}

		if code != record.Currency && fields.Amount == nil {
			return invalid("amount", "is needed with another currency")
		}

		record.Currency = code
	}

	if record.Source == rules.Statement && record.Currency != money.Home {
		return invalid("currency",
			"must be TRY for a statement line; the foreign amount goes into original_amount")
	}

	if fields.Amount != nil {
		amount, err := fields.Amount.parse("amount", record.Currency)
		if err != nil {
			return err
		}

		record.Amount = amount
	}

	return nil
}

func applyOriginal(record *rules.Record, fields *UpdateChargeInput) error {
	if fields.OriginalAmount.Set || fields.OriginalCurrency.Set {
		original, err := parseOriginal(record.Original, fields)
		if err != nil {
			return err
		}

		record.Original = original
	}

	if record.Original != nil && record.Source != rules.Statement {
		return invalid("original_amount", "is only for a statement line")
	}

	return nil
}

func parseOriginal(before *money.Amount, fields *UpdateChargeInput) (*money.Amount, error) {
	amount, currency := fields.OriginalAmount.pointer(), fields.OriginalCurrency.pointer()

	if before != nil && !fields.OriginalCurrency.Set && amount != nil {
		currency = &before.Currency
	}

	if (amount == nil) != (currency == nil) {
		return nil, invalid("original_amount", "needs original_currency, and the other way round")
	}

	if amount == nil {
		return nil, nil //nolint:nilnil // The amount is cleared.
	}

	code, err := parseCurrency("original_currency", *currency)
	if err != nil {
		return nil, err
	}

	minor, err := amount.parse("original_amount", code)
	if err != nil {
		return nil, err
	}

	// A statement may print a lira charge in both columns.
	if code == money.Home {
		return nil, nil //nolint:nilnil // There is no foreign amount.
	}

	return &money.Amount{Minor: minor, Currency: code}, nil
}

func applyBillingDate(record *rules.Record, fields *UpdateChargeInput) error {
	if fields.BillingDate.Set {
		on, err := parseOptionalDate("billing_date", fields.BillingDate.pointer())
		if err != nil {
			return err
		}

		record.BillingDate = on
	}

	if record.BillingDate != nil && record.Kind != rules.Regular {
		return invalid("billing_date", "is only for a regular charge")
	}

	return nil
}

func applyRemarks(record *rules.Record, fields *UpdateChargeInput) error {
	if fields.KeepPrice != nil {
		record.KeepPrice = *fields.KeepPrice
	}

	if fields.Note != nil {
		record.Note = strings.TrimSpace(*fields.Note)
		if utf8.RuneCountInString(record.Note) > maxNote {
			return invalid("note", "must have at most 200 characters")
		}
	}

	return nil
}

// ChargeOutput is a charge after a change, or null once it is removed.
type ChargeOutput struct {
	Changed

	Charge       *Charge      `json:"charge"`
	Subscription Subscription `json:"subscription"`
}

// UpdateCharge corrects a receipt or statement line, or keeps the price
// although it differs.
func (svc *Service) UpdateCharge(
	ctx context.Context, input *UpdateChargeInput,
) (ChargeOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (ChargeOutput, error) {
		sub, record, err := current.findCharge(input.ChargeID)
		if err != nil {
			return ChargeOutput{}, err
		}

		if record.Removed() {
			return ChargeOutput{}, conflict(
				"the charge was removed; decide_charge with add brings it back",
			)
		}

		before := *record

		sub.Correct(record, current.stamp, newID, func(record *rules.Record) {
			if errs := current.applyCharge(record, input); len(errs) > 0 {
				err = errs[0]
			}
		})

		if err != nil {
			return ChargeOutput{}, err
		}

		return current.saveCharge(
			ctx, OpUpdateCharge, sub, record, current.correctedText(&before, record),
		)
	})
}

func (current *state) correctedText(before, after *rules.Record) string {
	text := current.recordOnText(after)

	switch {
	case after.KeepPrice && !before.KeepPrice:
		return "price kept, although it differs from " + text
	case text != current.recordOnText(before):
		return "corrected to " + text
	default:
		return text + " corrected"
	}
}

func (current *state) saveCharge(
	ctx context.Context, op string, sub *subscription, record *rules.Record, text string,
) (ChargeOutput, error) {
	result, err := current.commit(ctx, op, sub.row.Name+": "+text, sub.row.ID)

	return ChargeOutput{
		Changed: result, Charge: current.chargeWith(sub, record), Subscription: current.view(sub),
	}, err
}

// chargeWith returns the charge that a record belongs to, or nil when it is
// removed.
func (current *state) chargeWith(sub *subscription, record *rules.Record) *Charge {
	if first := sub.RepeatOf(record); first != nil {
		record = first
	}

	for _, charge := range sub.Counted() {
		if charge.Has(record) {
			view := current.chargeView(sub, charge)

			return &view
		}
	}

	for _, waiting := range sub.Waiting() {
		if waiting.Has(record) {
			view := current.waitingView(sub, waiting)

			return &view
		}
	}

	return nil
}

// DecideInput is the input of decide_charge.
type DecideInput struct {
	ChargeID string `json:"charge_id"`
	Answer   string `json:"answer"`
	OtherID  string `json:"other_id,omitempty"`
}

// DecideCharge gives the owner's answer about a waiting charge.
func (svc *Service) DecideCharge(ctx context.Context, input *DecideInput) (ChargeOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (ChargeOutput, error) {
		sub, record, err := current.findCharge(input.ChargeID)
		if err != nil {
			return ChargeOutput{}, err
		}

		var other *rules.Record

		needsOther := input.Answer == rules.AnswerPair || input.Answer == rules.AnswerReplace
		if needsOther != (input.OtherID != "") {
			return ChargeOutput{}, invalid(
				"other_id",
				"is needed for pair and replace, and only for them",
			)
		}

		if needsOther {
			other = sub.Find(input.OtherID)
			if other == nil || other == record {
				return ChargeOutput{}, notFound("the other charge")
			}
		}

		text := current.recordOnText(record)

		switch input.Answer {
		case rules.AnswerPair:
			text += " is the same charge as " + current.recordOnText(other)
			err = sub.Pair(record, other)
		case rules.AnswerAdd:
			text += " is another charge"
			err = sub.Add(record)
		case rules.AnswerReplace:
			text += " replaces " + current.recordOnText(other)
			err = sub.Replace(record, other, current.stamp)
		case rules.AnswerDismiss:
			text += " dismissed"
			err = sub.Dismiss(record, current.stamp)
		default:
			return ChargeOutput{}, invalid("answer", "must be pair, add, replace or dismiss")
		}

		if err != nil &&
			(!errors.Is(err, rules.ErrNotWaiting) || !answered(input.Answer, record, other)) {
			return ChargeOutput{}, refused(err)
		}

		return current.saveCharge(ctx, OpDecideCharge, sub, record, text)
	})
}

// answered reports that a charge already has this answer.
func answered(answer string, record, other *rules.Record) bool {
	if record.Removed() || !record.Accepted && answer != rules.AnswerPair {
		return false
	}

	switch answer {
	case rules.AnswerPair:
		return record.PairWith == other.ID || other.PairWith == record.ID
	case rules.AnswerReplace:
		return other.Removed()
	case rules.AnswerAdd:
		return record.PairWith == ""
	default:
		return false
	}
}

// RemoveChargesInput is the input of remove_charges.
type RemoveChargesInput struct {
	ChargeIDs []string `json:"charge_ids"`
}

// RemoveChargesOutput names what was removed.
type RemoveChargesOutput struct {
	Changed

	RemovedIDs    []string       `json:"removed_ids"`
	Subscriptions []Subscription `json:"subscriptions"`
}

// RemoveCharges removes receipts, each with its repeats, and statement lines.
func (svc *Service) RemoveCharges(
	ctx context.Context, input *RemoveChargesInput,
) (RemoveChargesOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (RemoveChargesOutput, error) {
		if len(input.ChargeIDs) < 1 || len(input.ChargeIDs) > maxCharges {
			return RemoveChargesOutput{}, invalid("charge_ids", "must have 1 to 60 entries")
		}

		var (
			subs  []*subscription
			names []string
			texts []string
		)

		records := make(map[*subscription][]*rules.Record)

		var found problems

		for index, id := range input.ChargeIDs {
			sub, record, err := current.findCharge(id)
			if err != nil {
				found.at("charge_ids", index, err)

				continue
			}

			if !slices.Contains(subs, sub) {
				subs = append(subs, sub)
				names = append(names, sub.row.Name)
			}

			records[sub] = append(records[sub], record)
			texts = append(texts, current.recordOnText(record))
		}

		err := found.refusal()
		if err != nil {
			return RemoveChargesOutput{}, err
		}

		output := RemoveChargesOutput{
			Changed: noChange(), RemovedIDs: []string{},
			Subscriptions: make([]Subscription, 0, len(subs)),
		}
		ids := make([]string, 0, len(subs))

		for _, sub := range subs {
			sub.RemoveCharges(current.stamp, records[sub]...)
			ids = append(ids, sub.row.ID)
			output.Subscriptions = append(output.Subscriptions, current.view(sub))

			for _, record := range sub.Charges {
				if record.RemovedAt == current.stamp {
					output.RemovedIDs = append(output.RemovedIDs, record.ID)
				}
			}
		}

		text := joined(texts)
		if len(texts) > 2 { //nolint:mnd // More would be a long line.
			text = counted(len(texts), "charge", "charges")
		}

		output.Changed, err = current.commit(
			ctx, OpRemoveCharges, joined(names)+": "+text+" removed", ids...,
		)

		return output, err
	})
}
