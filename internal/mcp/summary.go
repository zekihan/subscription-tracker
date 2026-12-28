package mcp

import (
	"fmt"
	"strings"

	"github.com/zekihan/subscription-tracker/internal/tracker"
)

// summary is the line of text beside a structured result.
func summary(tool string, output any) string {
	switch value := output.(type) {
	case tracker.Overview:
		return overviewSummary(&value)
	case tracker.ListOutput:
		return fmt.Sprintf("%d subscriptions, about %s a month",
			len(value.Subscriptions), value.EstimatedMonthly.Text)
	case tracker.GetOutput:
		return detailSummary(&value)
	case tracker.MonthsOutput:
		return fmt.Sprintf("%d months: %s charged, %s scheduled",
			len(value.Months), value.ActualTotal.Text, value.ScheduledTotal.Text)
	case tracker.UpcomingOutput:
		text := fmt.Sprintf("%d lines coming up", len(value.Upcoming))
		if value.Later != nil {
			text += fmt.Sprintf(
				"; %d more from %s on are left out",
				value.Later.Count,
				value.Later.From,
			)
		}

		return text
	case tracker.PriceOutput:
		return tool + " completed" + noteText(value.Note)
	case tracker.ResumeOutput:
		return tool + " completed" + noteText(value.Note)
	case tracker.AddOutput:
		return addSummary(&value)
	case tracker.RecordOutput:
		return recordSummary(&value)
	case tracker.EndOutput:
		return fmt.Sprintf(
			"Ends on %s; %d charges before that",
			value.EndsOn,
			len(value.StillCharged),
		) + noteText(value.Note)
	case tracker.MoveOutput:
		return fmt.Sprintf(
			"%d subscriptions moved to %s",
			len(value.Moved),
			value.PaymentMethod.Label,
		)
	case tracker.UndoOutput:
		return "Undid: " + value.Undone
	default:
		return tool + " completed"
	}
}

func overviewSummary(value *tracker.Overview) string {
	check := len(value.ToCheck)
	for _, more := range value.ToCheckMore {
		check += more.Count
	}

	return fmt.Sprintf(
		"%s so far in %s, %s still to come, about %s a month; %d to check",
		value.SoFar.Text, value.Month, value.ToCome.Text, value.EstimatedMonthly.Text, check,
	)
}

func detailSummary(value *tracker.GetOutput) string {
	if value.Subscription == nil {
		return fmt.Sprintf("%d subscriptions match: ask which one", len(value.Candidates))
	}

	text := value.Subscription.Name + ", " + value.Subscription.Status
	if older := value.OlderCharges; older != nil {
		text += fmt.Sprintf("; %d older charges since %s are left out", older.Count, older.From)
	}

	return text
}

func noteText(note *string) string {
	if note == nil {
		return ""
	}

	return ". " + *note + " Tell the owner."
}

func addSummary(value *tracker.AddOutput) string {
	switch value.Result {
	case tracker.Added:
		return "Added " + value.Subscription.Name
	case tracker.AlreadyThere:
		return value.Subscription.Name + " is there already; nothing was added"
	}

	names := make([]string, 0, len(value.Similar))
	for index := range value.Similar {
		names = append(names, value.Similar[index].Name)
	}

	return "Nothing was added. Similar: " + strings.Join(names, ", ") +
		". Ask whether it is the same one, one to resume, or a second one (allow_similar: true)."
}

func recordSummary(value *tracker.RecordOutput) string {
	counts := make(map[string]int)
	for _, result := range value.Results {
		counts[result.Result]++
	}

	parts := make([]string, 0, len(counts))

	for _, result := range []string{
		tracker.ResultCounted, tracker.ResultWaiting, tracker.ResultRepeat,
		tracker.ResultAlreadyRecorded, tracker.ResultRemovedBefore,
	} {
		if counts[result] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[result], result))
		}
	}

	text := strings.Join(parts, ", ")
	if waiting := counts[tracker.ResultWaiting] + len(value.NowWaiting); waiting > 0 {
		text += ". Ask the owner about what waits"
	}

	return text
}
