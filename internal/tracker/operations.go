package tracker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
)

// Operation runs a request with its JSON input.
type Operation func(ctx context.Context, input json.RawMessage) (any, error)

// Reads returns the operations that change nothing, by the name of their tool.
func (svc *Service) Reads() map[string]Operation {
	return map[string]Operation{
		"get_overview":         operation(svc.GetOverview),
		"list_subscriptions":   operation(svc.ListSubscriptions),
		"get_subscription":     operation(svc.GetSubscription),
		"monthly_costs":        operation(svc.MonthlyCosts),
		"upcoming_charges":     operation(svc.UpcomingCharges),
		"list_payment_methods": operation(svc.ListPaymentMethods),
		"list_history":         operation(svc.ListHistory),
	}
}

// Writes returns the operations that change something, by the name of their
// tool. The API and the MCP tools share them.
func (svc *Service) Writes() map[string]Operation {
	return map[string]Operation{
		OpAddSubscription:     operation(svc.AddSubscription),
		OpUpdateSubscription:  operation(svc.UpdateSubscription),
		OpChangePrice:         operation(svc.ChangePrice),
		OpUpdatePrice:         operation(svc.UpdatePrice),
		OpRemovePrice:         operation(svc.RemovePrice),
		OpRecordCharges:       operation(svc.RecordCharges),
		OpDecideCharge:        operation(svc.DecideCharge),
		OpUpdateCharge:        operation(svc.UpdateCharge),
		OpRemoveCharges:       operation(svc.RemoveCharges),
		OpEndSubscription:     operation(svc.EndSubscription),
		OpResumeSubscription:  operation(svc.ResumeSubscription),
		OpRemoveSubscription:  operation(svc.RemoveSubscription),
		OpSavePaymentMethod:   operation(svc.SavePaymentMethod),
		OpMoveSubscriptions:   operation(svc.MoveSubscriptions),
		OpRemovePaymentMethod: operation(svc.RemovePaymentMethod),
		opUndo:                operation(svc.Undo),
	}
}

func operation[Input, Output any](
	run func(context.Context, *Input) (Output, error),
) Operation {
	return func(ctx context.Context, raw json.RawMessage) (any, error) {
		var input Input

		err := decodeInput(raw, &input)
		if err != nil {
			return nil, err
		}

		ctx, err = withInput(ctx, &input)
		if err != nil {
			return nil, err
		}

		return run(ctx, &input)
	}
}

// decodeInput refuses unknown fields, so that a misspelled one isn't ignored.
func decodeInput(raw json.RawMessage, into any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("{}")
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()

	err := decoder.Decode(into)
	if err != nil {
		return invalid("the input", "is not valid: "+strings.TrimPrefix(err.Error(), "json: "))
	}

	_, err = decoder.Token()
	if err != io.EOF {
		return invalid("the input", "must be one JSON object")
	}

	return nil
}
