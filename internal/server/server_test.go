//nolint:exhaustruct_v5 // Omitted fields are defaults.
package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/zekihan/go-commons/mockidp"
	"github.com/zekihan/go-commons/oidcauth"

	"github.com/zekihan/subscription-tracker/internal/mcp"
	"github.com/zekihan/subscription-tracker/internal/store"
	"github.com/zekihan/subscription-tracker/internal/tracker"
)

const (
	publicURL = "https://subscriptions.example.com"
	opID      = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	addition  = `{"op_id":"` + opID + `","type":"add_subscription","input":{"name":"Spotify",
		"amount":"99.90","interval_unit":"month","first_charge_on":"2026-12-05"}}`
)

type fixture struct {
	t       *testing.T
	idp     *mockidp.Server
	handler http.Handler
	// Broken makes the service panic.
	broken *atomic.Bool
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "tracker.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = st.Close() })

	idp, err := mockidp.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = idp.Close() })

	auth, err := oidcauth.New(t.Context(), &oidcauth.Config[oidcauth.IdentityInfo]{
		Authorize: oidcauth.IdentityInfoAuthorize, SessionCookie: "session", PublicURL: publicURL,
		Issuer: idp.Config.Issuer, ClientID: idp.Config.ClientID, OwnerSubject: "owner",
		MCPClientIDs: []string{"subscription-tracker-mcp", "subscription-tracker-chatgpt"},
		MCPAudience:  publicURL + "/mcp",
	}, st.DB())
	if err != nil {
		t.Fatal(err)
	}

	const layout = "2006-01-02T15:04:05.000000000Z"

	hash := sha256.Sum256([]byte("test"))
	now := time.Now().UTC()

	_, err = st.DB().ExecContext(t.Context(), `
		INSERT INTO sessions (token_hash, issuer, subject, created_at, renewed_at, expires_at)
		VALUES (?, ?, 'owner', ?, ?, ?)`, hex.EncodeToString(hash[:]), idp.Config.Issuer,
		now.Format(layout), now.Format(layout), now.Add(time.Hour).Format(layout))
	if err != nil {
		t.Fatal(err)
	}

	broken := new(atomic.Bool)
	svc := tracker.NewService(st, time.UTC, func() time.Time {
		if broken.Load() {
			panic("private")
		}

		return time.Date(2026, time.December, 28, 9, 0, 0, 0, time.UTC)
	}, nil)
	srv := New(Options{
		Auth: auth, Service: svc, MCP: mcp.NewHandler(svc),
		Web: fstest.MapFS{
			"index.html":  {Data: []byte("app")},
			"sw.js":       {Data: []byte("sw")},
			"assets/a.js": {Data: []byte("asset")},
		},
		Ping: func(r *http.Request) error { return st.DB().PingContext(r.Context()) },
	})

	return &fixture{
		t: t, idp: idp, handler: srv.MetricsRegistry().Middleware(srv.Handler()), broken: broken,
	}
}

func (fix *fixture) request(
	method, path, body string,
	headers map[string]string,
) *httptest.ResponseRecorder {
	fix.t.Helper()

	request := httptest.NewRequestWithContext(
		fix.t.Context(),
		method,
		path,
		strings.NewReader(body),
	)
	for name, value := range headers {
		request.Header.Set(name, value)
	}

	recorder := httptest.NewRecorder()
	fix.handler.ServeHTTP(recorder, request)

	return recorder
}

func signedIn() map[string]string {
	return map[string]string{
		"Cookie": "session=test", "Content-Type": "application/json",
		"X-Subscription-Tracker-Request": "1",
	}
}

func (fix *fixture) expect(recorder *httptest.ResponseRecorder, status int, parts ...string) {
	fix.t.Helper()

	if recorder.Code != status {
		fix.t.Fatalf("status %d, want %d: %s", recorder.Code, status, recorder.Body)
	}

	for _, part := range parts {
		if !strings.Contains(recorder.Body.String(), part) {
			fix.t.Errorf("%q is missing in %s", part, recorder.Body)
		}
	}
}

func TestAPI(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	fix.expect(fix.request(http.MethodGet, "/api/snapshot", "", nil), http.StatusUnauthorized)
	fix.expect(fix.request(http.MethodGet, "/api/snapshot", "", signedIn()), http.StatusOK,
		`"subscriptions":[]`, `"to_check":[]`, `"today":"2026-12-28"`, `"TRY":2`)

	for _, header := range []string{"Content-Type", "X-Subscription-Tracker-Request"} {
		headers := signedIn()
		delete(headers, header)
		fix.expect(
			fix.request(http.MethodPost, "/api/ops", addition, headers),
			http.StatusForbidden,
		)
	}

	for range 2 {
		fix.expect(fix.request(http.MethodPost, "/api/ops", addition, signedIn()), http.StatusOK,
			`"ok":true`, `"result":"added"`, `"error":null`, `"name":"Spotify"`, `"by":"PWA"`)
	}

	snapshot := fix.request(http.MethodGet, "/api/snapshot", "", signedIn())
	if count := strings.Count(snapshot.Body.String(), `"notes"`); count != 1 {
		t.Errorf("%d subscriptions after a repeated request", count)
	}

	fix.expect(fix.request(http.MethodPost, "/api/ops",
		`{"op_id":"01ARZ3NDEKTSV4RRFFQ69G5FAW","type":"add_subscription","input":{"name":""}}`,
		signedIn()), http.StatusOK, `"ok":false`, `"code":"invalid"`, `"snapshot":{`)

	fix.expect(fix.request(
		http.MethodPost,
		"/api/ops",
		`{"op_id":"01ARZ3NDEKTSV4RRFFQ69G5FAX","type":"add_subscription","input":{},`+
			`"seen":{"01ARZ3NDEKTSV4RRFFQ69G5FAX":"y"}}`,
		signedIn(),
	), http.StatusOK, `"ok":false`, `"code":"changed"`, `"revs":{"`)

	for _, body := range []string{
		"{", `{}`, `{"op_id":"x","type":"get_overview","input":{}}`, addition + addition,
		`{"op_id":"x","type":"undo","input":{},"more":1}`,
	} {
		fix.expect(
			fix.request(http.MethodPost, "/api/ops", body, signedIn()),
			http.StatusBadRequest,
		)
	}

	fix.expect(fix.request(http.MethodGet, "/api/similar?name=spotify", "", signedIn()),
		http.StatusOK, `"name":"Spotify"`)
	fix.expect(fix.request(http.MethodGet, "/api/history?limit=1", "", signedIn()),
		http.StatusOK, `"text":"Spotify: added"`, `"can_undo":true`)
	fix.expect(
		fix.request(http.MethodGet, "/api/history?limit=x", "", signedIn()),
		http.StatusBadRequest,
	)
	fix.expect(
		fix.request(http.MethodGet, "/api/history?cursor=x", "", signedIn()),
		http.StatusBadRequest,
	)
	fix.expect(fix.request(http.MethodGet, "/api/missing", "", signedIn()), http.StatusNotFound)
	fix.expect(fix.request(http.MethodGet, "/api/ops", "", signedIn()), http.StatusMethodNotAllowed)

	export := fix.request(http.MethodGet, "/api/export", "", signedIn())
	fix.expect(export, http.StatusOK, `"prices":[{`, `"amount":9990`)

	if name := export.Header().Get("Content-Disposition"); !strings.Contains(name,
		`filename="subscription-tracker-2026-12-28.json"`) {
		t.Errorf("export is named %q", name)
	}
}

func TestWeb(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	for path, cache := range map[string]string{
		"/": "no-cache", "/subscriptions/x": "no-cache", "/sw.js": "no-cache",
		"/assets/a.js": "public, max-age=31536000, immutable",
	} {
		page := fix.request(http.MethodGet, path, "", nil)
		fix.expect(page, http.StatusOK)

		if got := page.Header().Get("Cache-Control"); got != cache {
			t.Errorf("%s is cached as %q", path, got)
		}
	}

	fix.expect(fix.request(http.MethodGet, "/assets/b.js", "", nil), http.StatusNotFound)
	fix.expect(fix.request(http.MethodGet, "/healthz", "", nil), http.StatusOK, "ok")

	if strings.Contains(
		fix.request(http.MethodGet, "/metrics", "", nil).Body.String(),
		"requests_total",
	) {
		t.Error("the metrics are public")
	}
}

func (fix *fixture) token(client string) string {
	fix.t.Helper()

	now := time.Now()

	keys := fix.idp.Provider().Keypair

	keyID, err := keys.KeyID()
	if err != nil {
		fix.t.Fatal(err)
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss":       fix.idp.Config.Issuer,
		"sub":       "owner",
		"aud":       publicURL + "/mcp",
		"client_id": client,
		"iat":       now.Unix(),
		"exp":       now.Add(time.Hour).Unix(),
	})
	token.Header["typ"], token.Header["kid"] = "at+jwt", keyID

	signed, err := token.SignedString(keys.PrivateKey)
	if err != nil {
		fix.t.Fatal(err)
	}

	return signed
}

func TestConnectorsAreNamed(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)

	refused := fix.request(http.MethodPost, "/mcp", "", nil)
	fix.expect(refused, http.StatusUnauthorized)

	if refused.Header().Get("WWW-Authenticate") == "" {
		t.Error("no challenge")
	}

	call := func(client, name string) *httptest.ResponseRecorder {
		body, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
				"name": "save_payment_method", "arguments": map[string]any{"name": name},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		return fix.request(http.MethodPost, "/mcp", string(body), map[string]string{
			"Authorization": "Bearer " + fix.token(client), "Content-Type": "application/json",
			"Accept": "application/json, text/event-stream",
		})
	}

	fix.expect(call("someone-else", "PayPal"), http.StatusUnauthorized)
	fix.expect(call("subscription-tracker-mcp", "PayPal"), http.StatusOK, `"change_id"`)
	fix.expect(call("subscription-tracker-chatgpt", "Bank"), http.StatusOK, `"change_id"`)

	var history tracker.HistoryOutput

	err := json.Unmarshal(
		fix.request(http.MethodGet, "/api/history", "", signedIn()).Body.Bytes(), &history,
	)
	if err != nil {
		t.Fatal(err)
	}

	if len(history.Changes) != 2 || history.Changes[0].By != "ChatGPT" ||
		history.Changes[1].By != "Claude" {
		t.Errorf("history = %+v", history.Changes)
	}
}

func TestAPanicIsAnInternalError(t *testing.T) {
	t.Parallel()

	fix := newFixture(t)
	fix.broken.Store(true)

	for range 2 {
		fix.expect(fix.request(http.MethodGet, "/api/snapshot", "", signedIn()),
			http.StatusInternalServerError, `"code":"internal"`)
		fix.expect(fix.request(http.MethodPost, "/api/ops", addition, signedIn()),
			http.StatusInternalServerError, `"code":"internal"`)
	}

	fix.broken.Store(false)
	fix.expect(fix.request(http.MethodGet, "/api/snapshot", "", signedIn()), http.StatusOK,
		`"subscriptions":[]`)
	fix.expect(fix.request(http.MethodPost, "/api/ops", addition, signedIn()), http.StatusOK,
		`"ok":true`)
}
