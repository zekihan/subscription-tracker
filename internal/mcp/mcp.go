// Package mcp exposes the app over the Model Context Protocol. The tools are
// the operations of internal/tracker; this package describes them.
//
//nolint:exhaustruct_v5 // SDK defaults are intentional.
package mcp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/zekihan/go-commons/oidcauth"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zekihan/subscription-tracker/internal/caught"
	"github.com/zekihan/subscription-tracker/internal/tracker"
)

// NewHandler returns a streamable HTTP handler, intended to be mounted behind
// bearer authentication, which says which connector a request comes from.
func NewHandler(svc *tracker.Service) http.Handler {
	servers := make(map[string]*sdk.Server)
	for _, actor := range []string{tracker.ActorClaude, tracker.ActorChatGPT, tracker.ActorAgent} {
		servers[actor] = NewServer(svc, actor)
	}

	return sdk.NewStreamableHTTPHandler(
		func(r *http.Request) *sdk.Server {
			info, _ := oidcauth.Identity[oidcauth.IdentityInfo](r.Context())

			return servers[actorOf(info.MCPClientID)]
		},
		&sdk.StreamableHTTPOptions{
			Stateless:                  true,
			JSONResponse:               true,
			DisableLocalhostProtection: true,
		},
	)
}

// failure is a result, so that the agent can read why a call was refused.
func failure(ctx context.Context, tool string, err error) *sdk.CallToolResult {
	message := err.Error()

	if _, refused := errors.AsType[*tracker.Error](err); !refused {
		slog.ErrorContext(
			ctx, "Tool failed",
			slog.String("tool", tool),
			slog.Any("error", err),
		)

		message = "The request could not be completed."
	}

	return &sdk.CallToolResult{
		IsError: true,
		Content: []sdk.Content{&sdk.TextContent{Text: message}},
	}
}

// actorOf names the connector of a client ID: subscription-tracker-mcp is
// Claude and subscription-tracker-chatgpt is ChatGPT.
func actorOf(clientID string) string {
	switch {
	case strings.HasSuffix(clientID, "-chatgpt"):
		return tracker.ActorChatGPT
	case strings.HasSuffix(clientID, "-mcp"):
		return tracker.ActorClaude
	default:
		return tracker.ActorAgent
	}
}

// NewServer returns a server whose changes are recorded as an actor's.
func NewServer(svc *tracker.Service, actor string) *sdk.Server {
	server := sdk.NewServer(
		&sdk.Implementation{Name: "subscription-tracker", Version: "1.0.0"},
		&sdk.ServerOptions{Instructions: instructions},
	)
	reads, writes := svc.Reads(), svc.Writes()

	for _, tool := range tools() {
		run, readOnly := reads[tool.name]
		if !readOnly {
			run = writes[tool.name]
		}

		destructive := strings.HasPrefix(tool.name, "remove_")

		server.AddTool(
			&sdk.Tool{
				Name: tool.name, Description: tool.description, InputSchema: tool.input,
				Annotations: &sdk.ToolAnnotations{
					ReadOnlyHint:    readOnly,
					DestructiveHint: &destructive,
					OpenWorldHint:   new(false),
				},
			},
			func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				var result *sdk.CallToolResult

				err := caught.Do(func() error {
					output, err := run(tracker.WithActor(ctx, actor), req.Params.Arguments)
					if err != nil {
						return err
					}

					result = &sdk.CallToolResult{
						Content: []sdk.Content{
							&sdk.TextContent{Text: summary(tool.name, output)},
						},
						StructuredContent: output,
					}

					return nil
				})
				if err != nil {
					return failure(ctx, tool.name, err), nil
				}

				return result, nil
			},
		)
	}

	return server
}
