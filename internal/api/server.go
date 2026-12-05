// Package api exposes the node's HTTP control plane. api/v1/openapi.yaml is
// the full reference; /v1 routes require a bearer token except for the
// opt-in, privacy-limited telemetry ingestion endpoint.
//
//	GET    /healthz, /readyz                 liveness and readiness (public)
//	GET    /v1/node, /v1/members             this node and its cluster view
//	POST   /v1/nodes/{id}/drain, /undrain    drain or restore every service on a node
//	GET    /v1/topology[?scope=cluster]      peer latency, per node or cluster-wide
//	POST   /v1/services                      register (idempotent with id or Idempotency-Key)
//	GET    /v1/services                      paged, filtered listing
//	GET    /v1/services/{id}                 one instance
//	PUT    /v1/services/{id}                 create or replace
//	PATCH  /v1/services/{id}                 partial update
//	DELETE /v1/services/{id}                 deregister
//	POST   /v1/services/{id}/heartbeat       TTL heartbeat
//	GET    /v1/services/{id}/history         recorded changes to one service
//	GET    /v1/history                       recent changes across services
//	GET    /v1/lookup/{name}                 routed instance selection
//	GET    /v1/events                        membership and registry event stream
//	POST   /v1/telemetry/event               anonymous hosted-console usage event
//	*      /v1/admin/...                     admin operations (admin scope)
package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/manziosee/atlas/internal/events"
	"github.com/manziosee/atlas/internal/httperr"
	"github.com/manziosee/atlas/internal/membership"
	"github.com/manziosee/atlas/internal/metrics"
	"github.com/manziosee/atlas/internal/routing"
	"github.com/manziosee/atlas/internal/security"
	"github.com/manziosee/atlas/internal/version"
)

// maxBodyBytes caps request bodies accepted by the control API.
const maxBodyBytes = 1 << 20

// Cluster is the subset of membership.Memberlist the API needs.
type Cluster interface {
	LocalNode() membership.Member
	Members() []membership.Member
}

// Deps wires the handler to the rest of the node.
type Deps struct {
	Cluster          Cluster
	Registry         ServiceRegistry
	AnalyticsEnabled bool
	// TelemetryKey, when set, must accompany telemetry events in the
	// X-Atlas-Telemetry-Key header. Only then are client-supplied countries
	// trusted, because they come from the site's own edge function.
	TelemetryKey string
	Selector     *routing.Selector
	Auth         *security.TokenAuthenticator
	RateLimiter  *security.RateLimiter
	Log          *slog.Logger
	Ready        func() bool
	// Events feeds GET /v1/events and the gRPC Watch stream.
	Events *events.Broker
	// Replay returns a Fly-Replay header value that routes a request to the
	// node that owns a service, or "" when replay is unavailable.
	Replay func(ownerNodeID string) string
	// Forwarder sends owner-only writes and authenticated cluster reads to
	// peer HTTP APIs. Nil disables forwarding.
	Forwarder *http.Client
	// Routing is the default lookup policy; requests may override it.
	Routing routing.Policy
	// CORSOrigins are browser origins allowed to call the API ("*" for any).
	CORSOrigins []string
	// ConsoleURL is where the Atlas Console is hosted. When set, / and
	// /dashboard redirect there.
	ConsoleURL string
	// Location places this node on maps (ATLAS_LOCATION); nil when unset.
	Location *Location
	// Webhooks delivers this node's webhooks; nil disables the webhook API.
	Webhooks WebhookDispatcher
}

// NewHandler builds the full middleware chain and routes.
func NewHandler(d Deps) http.Handler {
	if d.Selector == nil {
		d.Selector = routing.NewSelector()
	}
	mux := http.NewServeMux()
	// The UI is the separate Atlas Console (atlas-console/), which connects
	// to any node from the browser. The node itself only points to it.
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if d.ConsoleURL != "" {
			http.Redirect(w, r, d.ConsoleURL+"/connect", http.StatusFound)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"name": "atlas", "version": version.Version,
			"api":     "/v1 (bearer token required)",
			"console": "open the Atlas Console and connect to this node's URL",
		})
	})
	for _, path := range []string{"GET /dashboard", "GET /dashboard/"} {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if d.ConsoleURL == "" {
				httperr.Write(w, http.StatusNotFound, httperr.CodeRouteNotFound, "the dashboard moved to the Atlas Console; set ATLAS_CONSOLE_URL to redirect here")
				return
			}
			http.Redirect(w, r, d.ConsoleURL+"/connect", http.StatusFound)
		})
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if d.Ready != nil && !d.Ready() {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not ready"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})

	v1 := http.NewServeMux()
	v1.HandleFunc("GET /v1/node", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"node":    d.Cluster.LocalNode(),
			"version": version.Version,
			"commit":  version.Commit,
		})
	})
	v1.HandleFunc("GET /v1/topology", d.topology)
	v1.HandleFunc("GET /v1/members", func(w http.ResponseWriter, _ *http.Request) {
		members := d.Cluster.Members()
		writeJSON(w, http.StatusOK, map[string]any{"count": len(members), "members": members})
	})
	v1.HandleFunc("POST /v1/services", d.registerService)
	v1.HandleFunc("GET /v1/services", d.listServices)
	v1.HandleFunc("GET /v1/lookup/{name}", d.lookupService)
	v1.HandleFunc("GET /v1/services/{id}", d.getService)
	v1.HandleFunc("PUT /v1/services/{id}", d.replaceService)
	v1.HandleFunc("PATCH /v1/services/{id}", d.patchService)
	v1.HandleFunc("DELETE /v1/services/{id}", d.deleteService)
	v1.HandleFunc("POST /v1/services/{id}/heartbeat", d.heartbeat)
	v1.HandleFunc("GET /v1/services/{id}/history", d.serviceHistory)
	v1.HandleFunc("GET /v1/history", d.recentHistory)
	v1.HandleFunc("GET /v1/events", d.streamEvents)
	v1.HandleFunc("GET /v1/admin/credentials", d.listCredentials)
	v1.HandleFunc("POST /v1/admin/credentials", d.createCredential)
	v1.HandleFunc("DELETE /v1/admin/credentials/{id}", d.revokeCredential)
	v1.HandleFunc("GET /v1/admin/audit", d.listAudit)
	v1.HandleFunc("GET /v1/admin/webhooks", d.listWebhooks)
	v1.HandleFunc("POST /v1/admin/webhooks", d.createWebhook)
	v1.HandleFunc("DELETE /v1/admin/webhooks/{id}", d.deleteWebhook)
	v1.HandleFunc("POST /v1/admin/webhooks/{id}/test", d.testWebhook)
	v1.HandleFunc("GET /v1/admin/analytics", d.adminAnalytics)
	v1.HandleFunc("POST /v1/admin/backup", d.backup)
	v1.HandleFunc("DELETE /v1/admin/nodes/{id}", d.evictNode)
	v1.HandleFunc("POST /v1/nodes/{id}/drain", d.drainNode(true))
	v1.HandleFunc("POST /v1/nodes/{id}/undrain", d.drainNode(false))
	mux.HandleFunc("POST "+telemetryPath, d.recordTelemetry)
	mux.Handle("/v1/", d.Auth.Middleware(originMiddleware(jsonFallback(v1))))

	h := corsMiddleware(d.CORSOrigins, jsonFallback(mux))
	h = security.MaxBody(maxBodyBytes)(h)
	h = d.RateLimiter.Middleware(h)
	h = security.SecureHeaders(h)
	h = observe(d.Log, h)
	h = recoverer(d.Log, h)
	return h
}

// NewServer returns an http.Server with conservative timeouts that defeat
// slowloris-style resource exhaustion.
func NewServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
}

// jsonFallback answers unmatched routes and wrong methods with the JSON error
// body instead of ServeMux's plain-text defaults.
func jsonFallback(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		probe := &statusProbe{header: http.Header{}}
		mux.ServeHTTP(probe, r)
		if allow := probe.header.Get("Allow"); allow != "" {
			w.Header().Set("Allow", allow)
		}
		switch probe.code {
		case http.StatusMethodNotAllowed:
			httperr.Write(w, http.StatusMethodNotAllowed, httperr.CodeMethodNotAllowed, "method not allowed for this route")
		case http.StatusNotFound, 0:
			httperr.Write(w, http.StatusNotFound, httperr.CodeRouteNotFound, "no route matches "+r.URL.Path)
		default:
			// A redirect (for example a missing trailing slash) is not an error.
			for key, values := range probe.header {
				w.Header()[key] = values
			}
			w.WriteHeader(probe.code)
		}
	})
}

// statusProbe records what ServeMux would answer for an unmatched request.
type statusProbe struct {
	header http.Header
	code   int
}

func (p *statusProbe) Header() http.Header         { return p.header }
func (p *statusProbe) Write(b []byte) (int, error) { return len(b), nil }
func (p *statusProbe) WriteHeader(code int)        { p.code = code }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *statusRecorder) WriteHeader(code int) {
	r.code = code
	r.ResponseWriter.WriteHeader(code)
}

// observe adds a request ID, structured access logs and metrics.
func observe(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := newRequestID()
		w.Header().Set("X-Request-Id", id)
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}

		next.ServeHTTP(rec, r)

		// r.Pattern is set by ServeMux after routing; it keeps label
		// cardinality bounded (raw paths would let clients mint series).
		route := r.Pattern
		if route == "" {
			route = "unmatched"
		}
		elapsed := time.Since(start)
		metrics.HTTPRequests.WithLabelValues(route, r.Method, strconv.Itoa(rec.code)).Inc()
		metrics.HTTPDuration.WithLabelValues(route).Observe(elapsed.Seconds())
		if r.URL.Path == telemetryPath {
			// Anonymous analytics: never log the client's address. The
			// request is finished, so clearing it affects nothing else.
			r.RemoteAddr = ""
		}
		log.Info("http request",
			"request_id", id, "method", r.Method, "path", r.URL.Path,
			"status", rec.code, "duration_ms", elapsed.Milliseconds(), "remote", r.RemoteAddr,
			"token_id", security.AuthenticatedTokenID(r.Context()))
	})
}

func recoverer(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler { //nolint:errorlint // sentinel compared by identity per net/http docs
					panic(v)
				}
				log.Error("panic in handler", "panic", v, "path", r.URL.Path)
				httperr.Write(w, http.StatusInternalServerError, httperr.CodeInternal, "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func newRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
