// Package mcp exposes the app over the Model Context Protocol.
package mcp

import (
	"net/http"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// NewHandler returns a streamable HTTP handler, intended to be mounted behind
// bearer authentication.
func NewHandler() http.Handler {
	implementation := new(sdk.Implementation)
	implementation.Name = "subscription-tracker"
	implementation.Version = "1.0.0"

	server := sdk.NewServer(implementation, nil)

	options := new(sdk.StreamableHTTPOptions)
	options.Stateless = true
	options.JSONResponse = true
	options.DisableLocalhostProtection = true

	return sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, options)
}
