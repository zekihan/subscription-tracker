//nolint:exhaustruct_v5,forcetypeassert,prealloc // A wrong shape fails the test.
package mcp

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zekihan/subscription-tracker/internal/store"
	"github.com/zekihan/subscription-tracker/internal/tracker"
)

func connect(t *testing.T) (*sdk.ClientSession, *tracker.Service) {
	t.Helper()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "tracker.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = st.Close() })

	svc := tracker.NewService(st, time.UTC, func() time.Time {
		return time.Date(2026, time.December, 28, 9, 0, 0, 0, time.UTC)
	}, nil)
	server := httptest.NewServer(NewHandler(svc))
	t.Cleanup(server.Close)

	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)

	session, err := client.Connect(
		t.Context(),
		&sdk.StreamableClientTransport{Endpoint: server.URL, DisableStandaloneSSE: true},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = session.Close() })

	return session, svc
}

func TestToolsAreDescribed(t *testing.T) {
	t.Parallel()

	session, svc := connect(t)

	list, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(list.Tools) != 23 {
		t.Fatalf("got %d tools", len(list.Tools))
	}

	reads, writes := svc.Reads(), svc.Writes()
	destructive := []string{
		"remove_subscription", "remove_price", "remove_charges", "remove_payment_method",
	}

	for _, tool := range list.Tools {
		_, isRead := reads[tool.Name]
		_, isWrite := writes[tool.Name]

		if isRead == isWrite {
			t.Errorf("%s has no operation", tool.Name)
		}

		if tool.Description == "" || tool.Annotations == nil ||
			tool.Annotations.ReadOnlyHint != isRead || tool.Annotations.DestructiveHint == nil ||
			*tool.Annotations.DestructiveHint != slices.Contains(destructive, tool.Name) {
			t.Errorf("%s: %+v", tool.Name, tool.Annotations)
		}
	}
}

// TestSchemasMatchInputs checks that each tool describes exactly the fields
// that its operation reads.
func TestSchemasMatchInputs(t *testing.T) {
	t.Parallel()

	inputs := map[string]any{
		"get_overview":          tracker.OverviewInput{},
		"list_subscriptions":    tracker.ListInput{},
		"get_subscription":      tracker.GetInput{},
		"monthly_costs":         tracker.MonthsInput{},
		"upcoming_charges":      tracker.UpcomingInput{},
		"list_payment_methods":  struct{}{},
		"list_history":          tracker.HistoryInput{},
		"add_subscription":      tracker.AddInput{},
		"update_subscription":   tracker.UpdateInput{},
		"change_price":          tracker.ChangePriceInput{},
		"update_price":          tracker.UpdatePriceInput{},
		"remove_price":          tracker.PriceIDInput{},
		"record_charges":        tracker.RecordInput{},
		"decide_charge":         tracker.DecideInput{},
		"update_charge":         tracker.UpdateChargeInput{},
		"remove_charges":        tracker.RemoveChargesInput{},
		"end_subscription":      tracker.EndInput{},
		"resume_subscription":   tracker.ResumeInput{},
		"remove_subscription":   tracker.IDInput{},
		"save_payment_method":   tracker.SaveMethodInput{},
		"move_subscriptions":    tracker.MoveInput{},
		"remove_payment_method": tracker.IDInput{},
		"undo":                  tracker.UndoInput{},
	}

	for _, tool := range tools() {
		compareFields(t, tool.name, tool.input, reflect.TypeOf(inputs[tool.name]))

		if tool.name == "record_charges" {
			items := tool.input["properties"].(map[string]any)["charges"].(map[string]any)["items"]
			compareFields(
				t,
				"charges[]",
				items.(map[string]any),
				reflect.TypeFor[tracker.ChargeInput](),
			)
		}
	}
}

func compareFields(t *testing.T, name string, schema map[string]any, input reflect.Type) {
	t.Helper()

	described := []string{}
	for field := range schema["properties"].(map[string]any) {
		described = append(described, field)
	}

	read := []string{}

	for _, field := range reflect.VisibleFields(input) {
		tag, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if tag != "" {
			read = append(read, tag)
		}
	}

	slices.Sort(described)
	slices.Sort(read)

	if !slices.Equal(described, read) {
		t.Errorf("%s describes %v and reads %v", name, described, read)
	}
}

func TestCalls(t *testing.T) {
	t.Parallel()

	session, _ := connect(t)
	call := func(name, input string) *sdk.CallToolResult {
		t.Helper()

		result, err := session.CallTool(
			t.Context(), &sdk.CallToolParams{Name: name, Arguments: json.RawMessage(input)},
		)
		if err != nil {
			t.Fatal(err)
		}

		return result
	}
	say := func(result *sdk.CallToolResult) string {
		return result.Content[0].(*sdk.TextContent).Text
	}

	added := call("add_subscription", `{"name":"AWS","kind":"variable","interval_unit":"month",
		"first_charge_on":"2026-10-03"}`)
	if added.IsError || say(added) != "Added AWS" {
		t.Fatalf("add: %+v", added)
	}

	id := added.StructuredContent.(map[string]any)["subscription"].(map[string]any)["id"].(string)

	for _, test := range [][3]string{
		{
			"add_subscription", `{"name":"AWS EMEA","amount":"1","interval_unit":"month","first_charge_on":"2026-10-04"}`,
			"Nothing was added. Similar: AWS.",
		},
		{"record_charges", `{"id":"` + id + `","charges":[{"amount":"4.10","currency":"TRY"},
			{"amount":"5.10","currency":"TRY"}]}`, "1 counted, 1 waiting. Ask the owner"},
		{"get_overview", `{}`, "4,10 TRY so far in 2026-12, 0,00 TRY still to come, about 4,10 TRY a month; 2 to check"},
		{"list_subscriptions", `{}`, "1 subscriptions, about 4,10 TRY a month"},
		{"get_subscription", `{"query":"aws"}`, "AWS, active"},
		{"monthly_costs", `{}`, "1 months: 4,10 TRY charged, 0,00 TRY scheduled"},
		{"upcoming_charges", `{}`, "1 lines coming up"},
		{"list_payment_methods", `{}`, "list_payment_methods completed"},
		{"end_subscription", `{"id":"` + id + `"}`, "Ends on 2027-01-03; 0 charges before that"},
	} {
		result := call(test[0], test[1])
		if result.IsError || !strings.HasPrefix(say(result), test[2]) {
			t.Errorf("%s: %q, want %q", test[0], say(result), test[2])
		}
	}

	if bad := call("add_subscription", `{"name":"X"}`); !bad.IsError || say(bad) == "" {
		t.Errorf("a refusal is an error the agent can read: %+v", bad)
	}
}

func TestConnectors(t *testing.T) {
	t.Parallel()

	for id, want := range map[string]string{
		"subscription-tracker-mcp": tracker.ActorClaude, "subscription-tracker-chatgpt": tracker.ActorChatGPT,
		"": tracker.ActorAgent, "other": tracker.ActorAgent,
	} {
		if got := actorOf(id); got != want {
			t.Errorf("actorOf(%q) = %s", id, got)
		}
	}
}

func TestAPanicIsAnswered(t *testing.T) {
	t.Parallel()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "tracker.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = st.Close() })

	var broken atomic.Bool

	clock := func() time.Time {
		if broken.Load() {
			panic("private")
		}

		return time.Date(2026, time.December, 28, 9, 0, 0, 0, time.UTC)
	}

	// Without a service the panic comes before the transaction.
	for name, svc := range map[string]*tracker.Service{
		"in a transaction": tracker.NewService(st, time.UTC, clock, nil), "outside": nil,
	} {
		server := httptest.NewServer(NewHandler(svc))
		t.Cleanup(server.Close)

		session, connectErr := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil).
			Connect(t.Context(), &sdk.StreamableClientTransport{
				Endpoint: server.URL, DisableStandaloneSSE: true,
			}, nil)
		if connectErr != nil {
			t.Fatal(connectErr)
		}

		t.Cleanup(func() { _ = session.Close() })

		call := func(tool, input string) *sdk.CallToolResult {
			result, callErr := session.CallTool(t.Context(), &sdk.CallToolParams{
				Name: tool, Arguments: json.RawMessage(input),
			})
			if callErr != nil {
				t.Fatalf("%s: %v", name, callErr)
			}

			return result
		}

		broken.Store(true)

		for _, tool := range []string{"get_overview", "save_payment_method"} {
			result := call(tool, map[string]string{
				"get_overview": `{}`, "save_payment_method": `{"name":"Card"}`,
			}[tool])
			if text := result.Content[0].(*sdk.TextContent).Text; !result.IsError ||
				text != "The request could not be completed." {
				t.Errorf("%s, %s: %q", name, tool, text)
			}
		}

		broken.Store(false)

		if svc == nil {
			continue
		}

		if result := call("list_payment_methods", `{}`); result.IsError ||
			len(result.StructuredContent.(map[string]any)["payment_methods"].([]any)) != 0 {
			t.Errorf("after the panic: %+v", result.StructuredContent)
		}
	}
}
