package atlas

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/manziosee/atlas/internal/api"
	"github.com/manziosee/atlas/internal/events"
	"github.com/manziosee/atlas/internal/membership"
	"github.com/manziosee/atlas/internal/security"
	"github.com/manziosee/atlas/internal/storage"
	"github.com/manziosee/atlas/internal/webhooks"
)

type singleNode struct{}

func (singleNode) LocalNode() membership.Member {
	return membership.Member{ID: "node-1", Addr: "10.0.0.1:7946", Region: "eu", State: membership.StateAlive}
}
func (n singleNode) Members() []membership.Member { return []membership.Member{n.LocalNode()} }
func (singleNode) Evict(string) (membership.Member, error) {
	return membership.Member{}, membership.ErrUnknownMember
}

// newLiveClient serves the real API handler over a SQLite store.
func newLiveClient(t *testing.T) *Client {
	t.Helper()
	return newLiveClientWith(t, nil)
}

// newLiveClientWith lets a test adjust the node's dependencies.
func newLiveClientWith(t *testing.T, configure func(*api.Deps)) *Client {
	t.Helper()
	store, err := storage.Open(context.Background(), filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	broker := events.NewBroker(256)
	store.OnChange(func(change storage.Change) {
		if event, ok := events.FromServiceChange(change); ok {
			broker.Publish(event)
		}
	})
	token := "integration-token-integration-token"
	deps := api.Deps{
		Cluster: singleNode{}, Registry: store, Events: broker,
		Auth:        security.NewTokenAuthenticator([]string{token}),
		RateLimiter: security.NewRateLimiter(1000, 1000),
		Log:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if configure != nil {
		configure(&deps)
	}
	server := httptest.NewServer(api.NewHandler(deps))
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL, token, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestClientAgainstLiveAPI(t *testing.T) {
	client := newLiveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	first, err := client.RegisterIdempotent(ctx, "deploy-1", RegisterRequest{Name: "orders", Address: "10.1.0.1:80", TTLSeconds: 30})
	if err != nil {
		t.Fatal(err)
	}
	retry, err := client.RegisterIdempotent(ctx, "deploy-1", RegisterRequest{Name: "orders", Address: "10.1.0.1:80", TTLSeconds: 30})
	if err != nil || retry.ID != first.ID || retry.Revision != 1 {
		t.Fatalf("idempotent retry = %+v %v", retry, err)
	}
	beat, err := client.Heartbeat(ctx, first.ID)
	if err != nil || beat.Health != HealthHealthy {
		t.Fatalf("Heartbeat = %+v %v", beat, err)
	}
	version := "v2"
	updated, err := client.Update(ctx, first.ID, ServicePatch{Version: &version}, beat.Revision)
	if err != nil || updated.Version != "v2" {
		t.Fatalf("Update = %+v %v", updated, err)
	}
	_, err = client.Update(ctx, first.ID, ServicePatch{Version: &version}, 1)
	if !IsCode(err, "precondition_failed") {
		t.Fatalf("stale Update err = %v", err)
	}
	if _, err := client.Replace(ctx, "orders-fixed", RegisterRequest{Name: "orders", Address: "10.1.0.2:80", Tags: []string{"blue"}}, 0); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if _, err := client.Register(ctx, RegisterRequest{Name: "orders", Address: "10.1.0." + string(rune('3'+i)) + ":80"}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := client.ListPage(ctx, Filter{Name: "orders"}, "", 2)
	if err != nil || len(page.Services) != 2 || page.NextCursor == "" {
		t.Fatalf("ListPage = %d %q %v", len(page.Services), page.NextCursor, err)
	}
	all, err := client.List(ctx, Filter{Name: "orders"})
	if err != nil || len(all) != 5 {
		t.Fatalf("List followed %d services, err %v; want 5", len(all), err)
	}
	blue, err := client.List(ctx, Filter{Tags: []string{"blue"}})
	if err != nil || len(blue) != 1 || blue[0].ID != "orders-fixed" {
		t.Fatalf("tag filter = %+v %v", blue, err)
	}

	node, err := client.Node(ctx)
	if err != nil || node.Node.ID != "node-1" {
		t.Fatalf("Node = %+v %v", node, err)
	}
	if members, err := client.Members(ctx); err != nil || len(members) != 1 {
		t.Fatalf("Members = %+v %v", members, err)
	}
	creds, err := client.Credentials(ctx)
	if err != nil || len(creds) != 1 || !creds[0].Current || creds[0].Source != "static" {
		t.Fatalf("Credentials = %+v %v", creds, err)
	}
	var snapshot bytes.Buffer
	if n, err := client.Backup(ctx, &snapshot); err != nil || n == 0 || !bytes.HasPrefix(snapshot.Bytes(), []byte("SQLite format 3")) {
		t.Fatalf("Backup = %d bytes, %v", n, err)
	}
	if _, err := client.EvictNode(ctx, "ghost"); !IsCode(err, "not_found") {
		t.Fatalf("EvictNode(ghost) err = %v", err)
	}
	if err := client.Delete(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	_, err = client.Get(ctx, first.ID)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "not_found" || apiErr.RequestID == "" {
		t.Fatalf("Get after delete err = %#v", err)
	}
}

func TestWatchResumesAfterDisconnect(t *testing.T) {
	client := newLiveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	got := make(chan Event, 8)
	done := make(chan error, 1)
	go func() {
		done <- client.WatchWithOptions(ctx, WatchOptions{Kinds: []string{"service"}, Reconnect: true}, func(event Event) error {
			got <- event
			return nil
		})
	}()
	register := func(address string) {
		// Retry until the watcher is attached and sees the registration.
		deadline := time.After(3 * time.Second)
		for {
			if _, err := client.Register(ctx, RegisterRequest{Name: "watched", Address: address}); err != nil {
				t.Fatal(err)
			}
			select {
			case event := <-got:
				if event.Type != "service.registered" || event.Service == nil || event.ID == "" {
					t.Fatalf("event = %+v", event)
				}
				return
			case <-time.After(100 * time.Millisecond):
			case <-deadline:
				t.Fatal("watcher never received a registration")
			}
		}
	}
	register("10.2.0.1:80")
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("WatchWithOptions returned %v, want context.Canceled", err)
	}

	stop := errors.New("stop")
	err := client.WatchWithOptions(context.Background(), WatchOptions{LastEventID: "bogus.1"}, func(event Event) error {
		if event.Type != "reset" {
			t.Errorf("first event after unknown ID = %s, want reset", event.Type)
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatalf("callback error = %v, want it returned unchanged", err)
	}
}

func TestHistoryAndLookupOptions(t *testing.T) {
	client := newLiveClient(t)
	ctx := context.Background()
	if _, err := client.Register(ctx, RegisterRequest{ID: "h-go", Name: "history-go", Address: "10.4.0.1:80", Tags: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	version := "2"
	if _, err := client.Update(ctx, "h-go", ServicePatch{Version: &version}, 0); err != nil {
		t.Fatal(err)
	}
	page, err := client.History(ctx, "h-go", 0, 1)
	if err != nil || len(page.Entries) != 1 || page.Entries[0].Change != "updated" || page.NextBefore == 0 {
		t.Fatalf("History first page = %+v %v", page, err)
	}
	rest, err := client.History(ctx, "h-go", page.NextBefore, 0)
	if err != nil || len(rest.Entries) != 1 || rest.Entries[0].Change != "registered" || rest.NextBefore != 0 {
		t.Fatalf("History second page = %+v %v", rest, err)
	}
	recent, err := client.RecentHistory(ctx, "history-go", 0, 10)
	if err != nil || len(recent.Entries) != 2 {
		t.Fatalf("RecentHistory = %+v %v", recent, err)
	}

	picked, err := client.LookupWithOptions(ctx, "history-go", LookupOptions{Tags: []string{"a"}, Stale: "exclude", Latency: "off", Tolerance: 5 * time.Millisecond})
	if err != nil || picked.ID != "h-go" {
		t.Fatalf("LookupWithOptions = %+v %v", picked, err)
	}
	if _, err := client.LookupWithOptions(ctx, "history-go", LookupOptions{Stale: "sometimes"}); !IsCode(err, "validation_failed") {
		t.Fatalf("invalid stale policy err = %v", err)
	}
}

func TestMetadataRoundTripsAndFilters(t *testing.T) {
	client := newLiveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	grpc, err := client.Register(ctx, RegisterRequest{Name: "pay", Address: "10.4.0.1:80", Metadata: map[string]string{"team": "payments", "protocol": "grpc"}})
	if err != nil || grpc.Metadata["protocol"] != "grpc" {
		t.Fatalf("Register with metadata = %+v %v", grpc, err)
	}
	if _, err := client.Register(ctx, RegisterRequest{Name: "pay", Address: "10.4.0.2:80", Metadata: map[string]string{"team": "payments", "protocol": "http"}}); err != nil {
		t.Fatal(err)
	}
	listed, err := client.List(ctx, Filter{Name: "pay", Metadata: map[string]string{"team": "payments", "protocol": "grpc"}})
	if err != nil || len(listed) != 1 || listed[0].ID != grpc.ID {
		t.Fatalf("List by metadata = %+v %v", listed, err)
	}
	picked, err := client.LookupWithOptions(ctx, "pay", LookupOptions{Metadata: map[string]string{"protocol": "grpc"}})
	if err != nil || picked.ID != grpc.ID {
		t.Fatalf("Lookup by metadata = %+v %v", picked, err)
	}
	replacement := map[string]string{"team": "billing"}
	updated, err := client.Update(ctx, grpc.ID, ServicePatch{Metadata: &replacement}, 0)
	if err != nil || len(updated.Metadata) != 1 || updated.Metadata["team"] != "billing" {
		t.Fatalf("Update metadata = %+v %v", updated, err)
	}
}

func TestWebhooksAndVerification(t *testing.T) {
	type delivery struct {
		header http.Header
		body   []byte
	}
	received := make(chan delivery, 4)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- delivery{header: r.Header.Clone(), body: body}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(receiver.Close)
	client := newLiveClientWith(t, func(d *api.Deps) {
		dispatcher := webhooks.New(d.Registry.(webhooks.Store), d.Events, slog.New(slog.NewTextHandler(io.Discard, nil)), webhooks.Options{Client: &http.Client{}})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { dispatcher.Run(ctx); close(done) }()
		t.Cleanup(func() { cancel(); <-done })
		for d.Events.Subscribers() == 0 {
			time.Sleep(time.Millisecond)
		}
		d.Webhooks = dispatcher
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	hook, secret, err := client.CreateWebhook(ctx, WebhookRequest{URL: receiver.URL, Kinds: []string{"service"}})
	if err != nil || hook.ID == "" || secret == "" {
		t.Fatalf("CreateWebhook = %+v %q %v", hook, secret, err)
	}
	if _, err := client.Register(ctx, RegisterRequest{Name: "hooked", Address: "10.5.0.1:80"}); err != nil {
		t.Fatal(err)
	}
	var got delivery
	select {
	case got = <-received:
	case <-ctx.Done():
		t.Fatal("no delivery")
	}
	if err := VerifyWebhook(secret, got.header, got.body, 0); err != nil {
		t.Fatalf("VerifyWebhook rejected a genuine delivery: %v", err)
	}
	if err := VerifyWebhook("wrong-secret", got.header, got.body, 0); !errors.Is(err, ErrWebhookSignature) {
		t.Fatalf("wrong secret = %v", err)
	}
	if err := VerifyWebhook(secret, got.header, append([]byte(nil), append(got.body, ' ')...), 0); !errors.Is(err, ErrWebhookSignature) {
		t.Fatalf("tampered body = %v", err)
	}
	stale := got.header.Clone()
	stale.Set("X-Atlas-Timestamp", strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10))
	if err := VerifyWebhook(secret, stale, got.body, 0); !errors.Is(err, ErrWebhookStale) {
		t.Fatalf("stale timestamp = %v", err)
	}

	// The node counts a delivery once it has read the response, which is just
	// after the receiver sees the request.
	for {
		listed, err := client.Webhooks(ctx)
		if err != nil || len(listed) != 1 {
			t.Fatalf("Webhooks = %+v %v", listed, err)
		}
		if listed[0].Status.Delivered >= 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if result, err := client.TestWebhook(ctx, hook.ID); err != nil || !result.Delivered {
		t.Fatalf("TestWebhook = %+v %v", result, err)
	}
	if err := client.DeleteWebhook(ctx, hook.ID); err != nil {
		t.Fatal(err)
	}
	var apiErr *APIError
	if err := client.DeleteWebhook(ctx, hook.ID); !errors.As(err, &apiErr) || apiErr.Code != "not_found" {
		t.Fatalf("second delete = %v", err)
	}
}

func TestLookupFailover(t *testing.T) {
	client := newLiveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	service, err := client.Register(ctx, RegisterRequest{Name: "geo", Address: "10.7.0.1:80"})
	if err != nil {
		t.Fatal(err)
	}
	picked, err := client.LookupWithOptions(ctx, "geo", LookupOptions{Region: "us", Failover: service.Region})
	if err != nil || picked.ID != service.ID {
		t.Fatalf("failover lookup = %+v %v", picked, err)
	}
	var apiErr *APIError
	if _, err := client.LookupWithOptions(ctx, "geo", LookupOptions{Region: "us", Failover: "none"}); !errors.As(err, &apiErr) || apiErr.Code != "no_healthy_instance" {
		t.Fatalf("failover=none = %v", err)
	}
}

func TestDrainNode(t *testing.T) {
	client := newLiveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, addr := range []string{"10.6.0.1:80", "10.6.0.2:80"} {
		if _, err := client.Register(ctx, RegisterRequest{Name: "maint", Address: addr}); err != nil {
			t.Fatal(err)
		}
	}
	drained, err := client.DrainNode(ctx, "node-1")
	if err != nil || !drained.Draining || drained.Changed != 2 || len(drained.Failed) != 0 {
		t.Fatalf("DrainNode = %+v %v", drained, err)
	}
	listed, err := client.List(ctx, Filter{Name: "maint"})
	if err != nil || len(listed) != 2 || !listed[0].Draining || !listed[1].Draining {
		t.Fatalf("services after DrainNode = %+v %v", listed, err)
	}
	restored, err := client.UndrainNode(ctx, "node-1")
	if err != nil || restored.Changed != 2 {
		t.Fatalf("UndrainNode = %+v %v", restored, err)
	}
	var apiErr *APIError
	if _, err := client.DrainNode(ctx, "ghost"); !errors.As(err, &apiErr) || apiErr.Code != "not_found" {
		t.Fatalf("DrainNode(unknown) = %v", err)
	}
}
