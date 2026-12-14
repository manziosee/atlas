package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/manziosee/atlas/internal/httperr"
	"github.com/manziosee/atlas/internal/storage"
)

func TestLookupFailover(t *testing.T) {
	h := newHarness(t, nil)
	for _, region := range []string{"us", "ap"} {
		if err := h.store.Merge(context.Background(), storage.Service{
			ID: "api-" + region, Name: "api", NodeID: "node-" + region, Address: "10.0.0.1:80", Region: region,
			Health: storage.HealthHealthy, Revision: 1, TrafficWeight: 1, UpdatedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	for query, want := range map[string]string{
		"region=eu&failover=ap,us":  "api-ap",
		"region=eu&failover=us,ap":  "api-us",
		"region=eu&failover=sa,any": "any",
		"region=eu":                 "any",
	} {
		got := h.do(http.MethodGet, "/v1/lookup/api?"+query, readToken, "")
		var service storage.Service
		got.json(t, &service)
		if got.Code != http.StatusOK || want != "any" && service.ID != want {
			t.Errorf("lookup?%s = %d %q, want %s", query, got.Code, service.ID, want)
		}
	}
	for _, query := range []string{"region=eu&failover=none", "region=eu&failover=sa"} {
		if got := h.do(http.MethodGet, "/v1/lookup/api?"+query, readToken, ""); got.Code != http.StatusServiceUnavailable || got.errorCode(t) != httperr.CodeNoHealthyInstance {
			t.Errorf("lookup?%s = %d, want 503", query, got.Code)
		}
	}
	for _, query := range []string{"failover=us", "region=eu&failover=any,us", "region=eu&failover=us,us"} {
		if got := h.do(http.MethodGet, "/v1/lookup/api?"+query, readToken, ""); got.Code != http.StatusBadRequest || got.errorCode(t) != httperr.CodeValidation {
			t.Errorf("lookup?%s = %d, want 400", query, got.Code)
		}
	}
}
