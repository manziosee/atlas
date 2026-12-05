package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/manziosee/atlas/internal/membership"
	"github.com/manziosee/atlas/internal/storage"
)

func decodeDrain(t *testing.T, r response) nodeDrainResult {
	t.Helper()
	var result nodeDrainResult
	r.json(t, &result)
	return result
}

func TestDrainNodeDrainsAndRestoresEveryService(t *testing.T) {
	h := newHarness(t, nil)
	h.register(`{"id":"a","name":"api","address":"10.0.0.1:80"}`)
	h.register(`{"id":"b","name":"api","address":"10.0.0.2:80"}`)
	h.register(`{"id":"c","name":"web","address":"10.0.0.3:80","draining":true}`)

	if denied := h.do(http.MethodPost, "/v1/nodes/n1/drain", readToken, ""); denied.Code != http.StatusForbidden {
		t.Fatalf("read token drained a node: %d", denied.Code)
	}
	drained := h.do(http.MethodPost, "/v1/nodes/n1/drain", writeToken, "")
	result := decodeDrain(t, drained)
	if drained.Code != http.StatusOK || !result.Draining || result.Services != 3 || result.Changed != 2 || len(result.Failed) != 0 {
		t.Fatalf("drain = %d %+v", drained.Code, result)
	}
	for _, id := range []string{"a", "b", "c"} {
		if service, err := h.store.Get(context.Background(), id); err != nil || !service.Draining {
			t.Fatalf("service %s after drain = %+v %v", id, service, err)
		}
	}
	if lookup := h.do(http.MethodGet, "/v1/lookup/api", readToken, ""); lookup.Code != http.StatusServiceUnavailable {
		t.Fatalf("lookup on a drained node = %d, want 503", lookup.Code)
	}
	if again := decodeDrain(t, h.do(http.MethodPost, "/v1/nodes/n1/drain", writeToken, "")); again.Changed != 0 {
		t.Fatalf("second drain changed %d services, want 0", again.Changed)
	}

	restored := decodeDrain(t, h.do(http.MethodPost, "/v1/nodes/n1/undrain", writeToken, ""))
	if restored.Draining || restored.Changed != 3 {
		t.Fatalf("undrain = %+v", restored)
	}
	if lookup := h.do(http.MethodGet, "/v1/lookup/api", readToken, ""); lookup.Code != http.StatusOK {
		t.Fatalf("lookup after undrain = %d", lookup.Code)
	}
}

func TestDrainNodeReportsUnreachableOwnersAndUnknownNodes(t *testing.T) {
	h := newHarness(t, nil)
	h.cluster.peers = []membership.Member{{ID: "n2", Addr: "10.0.0.2:7946", State: membership.StateDead}}
	// A record owned by n2, learned through gossip; n2 can't be reached.
	if err := h.store.Merge(context.Background(), storage.Service{
		ID: "remote", Name: "api", NodeID: "n2", Address: "10.0.0.9:80", Region: "eu",
		Health: storage.HealthHealthy, Revision: 1, TrafficWeight: 1, UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	failed := decodeDrain(t, h.do(http.MethodPost, "/v1/nodes/n2/drain", writeToken, ""))
	if failed.Services != 1 || failed.Changed != 0 || len(failed.Failed) != 1 || failed.Failed[0].ServiceID != "remote" || failed.Failed[0].Error == "" {
		t.Fatalf("drain of an unreachable owner = %+v", failed)
	}

	// A known member with no services is fine; an unknown node is not.
	empty := h.do(http.MethodPost, "/v1/nodes/n1/drain", writeToken, "")
	if result := decodeDrain(t, empty); empty.Code != http.StatusOK || result.Services != 0 {
		t.Fatalf("drain of an empty node = %d %+v", empty.Code, result)
	}
	if missing := h.do(http.MethodPost, "/v1/nodes/ghost/drain", writeToken, ""); missing.Code != http.StatusNotFound {
		t.Fatalf("drain of an unknown node = %d, want 404", missing.Code)
	}
}
