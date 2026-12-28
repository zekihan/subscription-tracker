package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"github.com/zekihan/go-commons/metrics"

	"github.com/zekihan/subscription-tracker/internal/caught"
	"github.com/zekihan/subscription-tracker/internal/tracker"
)

const (
	maxRequestBody = 1 << 20

	routeSnapshot = "/api/snapshot"
	routeOps      = "/api/ops"
	routeSimilar  = "/api/similar"
	routeHistory  = "/api/history"
	routeExport   = "/api/export"
)

func apiRoute(path string) string {
	switch path {
	case routeSnapshot, routeOps, routeSimilar, routeHistory, routeExport:
		return path
	default:
		return "/api/*"
	}
}

func (srv *Server) api(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	route := apiRoute(r.URL.Path)
	if route != r.URL.Path {
		writeError(w, http.StatusNotFound, "not_found", "API route not found.")

		return
	}

	method := http.MethodGet
	if route == routeOps {
		method = http.MethodPost
	}

	if r.Method != method {
		w.Header().Set("Allow", method)
		writeError(w, http.StatusMethodNotAllowed, tracker.CodeInvalid, "Method not allowed.")

		return
	}

	if !validMutationRequest(r) {
		writeError(
			w, http.StatusForbidden, "forbidden", "JSON and the request header are required.",
		)

		return
	}

	r = metrics.WithRoute(r, route)

	err := caught.Do(func() error {
		srv.answer(w, r, route)

		return nil
	})
	if err != nil {
		writeResult(w, r, nil, err)
	}
}

func (srv *Server) answer(w http.ResponseWriter, r *http.Request, route string) {
	switch route {
	case routeSnapshot:
		value, err := srv.deps.Service.Snapshot(r.Context())
		writeResult(w, r, value, err)
	case routeSimilar:
		value, err := srv.deps.Service.Similar(
			r.Context(), &tracker.SimilarInput{Name: r.URL.Query().Get("name")},
		)
		writeResult(w, r, value, err)
	case routeHistory:
		srv.history(w, r)
	case routeExport:
		srv.export(w, r)
	case routeOps:
		srv.ops(w, r)
	}
}

func validMutationRequest(r *http.Request) bool {
	if r.Method == http.MethodGet {
		return true
	}

	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))

	return err == nil && mediaType == "application/json" &&
		r.Header.Get("X-Subscription-Tracker-Request") == "1"
}

func (srv *Server) history(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	input := tracker.HistoryInput{
		SubscriptionID: query.Get("subscription_id"), Cursor: query.Get("cursor"), Limit: nil,
	}

	if text := query.Get("limit"); text != "" {
		limit, err := strconv.Atoi(text)
		if err != nil {
			writeError(w, http.StatusBadRequest, tracker.CodeInvalid, "limit must be a number")

			return
		}

		input.Limit = &limit
	}

	value, err := srv.deps.Service.ListHistory(r.Context(), &input)
	writeResult(w, r, value, err)
}

func (srv *Server) export(w http.ResponseWriter, r *http.Request) {
	value, today, err := srv.deps.Service.Export(r.Context())
	if err == nil {
		w.Header().Set("Content-Disposition",
			fmt.Sprintf("attachment; filename=\"subscription-tracker-%s.json\"", today))
	}

	writeResult(w, r, value, err)
}

// opRequest is one change. Its type is the name of the MCP tool that does the
// same, with the same input.
type opRequest struct {
	// Seen has the revs of the records that the change is based on.
	Seen  map[string]string `json:"seen"`
	OpID  string            `json:"op_id"` //nolint:tagliatelle // Wire names are snake_case.
	Type  string            `json:"type"`
	Input json.RawMessage   `json:"input"`
}

type opResponse struct {
	Result   any               `json:"result"`
	Error    *tracker.Error    `json:"error"`
	Snapshot *tracker.Snapshot `json:"snapshot"`
	OK       bool              `json:"ok"`
}

func (srv *Server) ops(w http.ResponseWriter, r *http.Request) {
	var request opRequest

	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody))
	decoder.DisallowUnknownFields()

	err := decoder.Decode(&request)
	if err == nil {
		_, err = decoder.Token()
	}

	if !errors.Is(err, io.EOF) || request.OpID == "" {
		writeError(
			w,
			http.StatusBadRequest,
			tracker.CodeInvalid,
			"Expected one change with an op_id.",
		)

		return
	}

	run, ok := srv.writes[request.Type]
	if !ok {
		writeError(w, http.StatusBadRequest, tracker.CodeInvalid, "type is not a known change")

		return
	}

	ctx := tracker.WithOp(
		r.Context(), tracker.ActorPWA, request.OpID, request.Type, request.Input, request.Seen,
	)

	response := opResponse{Result: nil, Error: nil, Snapshot: nil, OK: true}

	response.Result, err = run(ctx, request.Input)
	if err != nil {
		refusal, refused := errors.AsType[*tracker.Error](err)
		if !refused {
			writeResult(w, r, nil, err)

			return
		}

		response.Result, response.Error, response.OK = nil, refusal, false
	}

	snapshot, err := srv.deps.Service.Snapshot(r.Context())
	response.Snapshot = &snapshot
	writeResult(w, r, response, err)
}

func writeResult(w http.ResponseWriter, r *http.Request, value any, err error) {
	if err == nil {
		writeJSON(w, http.StatusOK, value)

		return
	}

	if refusal, ok := errors.AsType[*tracker.Error](err); ok {
		status := map[string]int{
			tracker.CodeNotFound: http.StatusNotFound, tracker.CodeConflict: http.StatusConflict,
		}[refusal.Code]
		if status == 0 {
			status = http.StatusBadRequest
		}

		writeError(w, status, refusal.Code, refusal.Message)

		return
	}

	slog.ErrorContext(r.Context(), "API request failed", slog.Any("error", err))
	writeError(w, http.StatusInternalServerError, "internal", "The request could not be completed.")
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	err := json.NewEncoder(w).Encode(value)
	if err != nil {
		slog.Error("Encode response", slog.Any("error", err))
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(
		w,
		status,
		map[string]any{"error": map[string]string{"code": code, "message": message}},
	)
}
