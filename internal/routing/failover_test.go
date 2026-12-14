package routing

import (
	"errors"
	"slices"
	"testing"

	"github.com/manziosee/atlas/internal/storage"
)

func TestParseFailover(t *testing.T) {
	for _, tc := range []struct {
		region, value string
		regions       []string
		strict, ok    bool
	}{
		{"eu", "", nil, false, true},
		{"", "", nil, false, true},
		{"eu", "none", nil, true, true},
		{"eu", "any", nil, false, true},
		{"eu", "us, ap", []string{"us", "ap"}, true, true},
		{"eu", "us,any", []string{"us"}, false, true},
		{"", "us", nil, false, false},
		{"eu", "any,us", nil, false, false},
		{"eu", "us,none", nil, false, false},
		{"eu", "us,,ap", nil, false, false},
		{"eu", "eu", nil, false, false},
		{"eu", "us,us", nil, false, false},
		{"eu", "a,b,c,d,e,f,g,h,i", nil, false, false},
	} {
		got, err := ParseFailover(tc.region, tc.value)
		if (err == nil) != tc.ok {
			t.Errorf("ParseFailover(%q, %q) error = %v, want ok=%v", tc.region, tc.value, err, tc.ok)
			continue
		}
		if tc.ok && (got.Strict != tc.strict || !slices.Equal(got.Regions, tc.regions)) {
			t.Errorf("ParseFailover(%q, %q) = %+v", tc.region, tc.value, got)
		}
	}
}

func TestChooseFollowsFailoverOrder(t *testing.T) {
	instance := func(region string, health storage.Health) storage.Service {
		return storage.Service{ID: region, Name: "api", NodeID: region, Region: region, Health: health}
	}
	healthy, unhealthy, unknown := storage.HealthHealthy, storage.HealthUnhealthy, storage.HealthUnknown
	for name, tc := range map[string]struct {
		failover string
		services []storage.Service
		want     string // "" means no instance
	}{
		"preferred region wins":        {"us,ap", []storage.Service{instance("ap", healthy), instance("us", healthy), instance("eu", healthy)}, "eu"},
		"first failover region":        {"us,ap", []storage.Service{instance("ap", healthy), instance("us", healthy), instance("eu", unhealthy)}, "us"},
		"order is the caller's":        {"ap,us", []storage.Service{instance("ap", healthy), instance("us", healthy)}, "ap"},
		"second failover region":       {"us,ap", []storage.Service{instance("ap", healthy), instance("us", unhealthy)}, "ap"},
		"unlisted region is refused":   {"us", []storage.Service{instance("sa", healthy)}, ""},
		"any allows unlisted regions":  {"us,any", []storage.Service{instance("sa", healthy)}, "sa"},
		"none stays in the region":     {"none", []storage.Service{instance("us", healthy)}, ""},
		"default falls back anywhere":  {"", []storage.Service{instance("us", healthy)}, "us"},
		"refused healthy hides nobody": {"none", []storage.Service{instance("eu", unknown), instance("us", healthy)}, "eu"},
	} {
		t.Run(name, func(t *testing.T) {
			failover, err := ParseFailover("eu", tc.failover)
			if err != nil {
				t.Fatal(err)
			}
			got, err := NewSelector().Choose(tc.services, Options{Region: "eu", Failover: failover})
			if tc.want == "" {
				if !errors.Is(err, ErrNoInstance) {
					t.Fatalf("got %q, %v; want ErrNoInstance", got.ID, err)
				}
				return
			}
			if err != nil || got.ID != tc.want {
				t.Fatalf("got %q, %v; want %q", got.ID, err, tc.want)
			}
		})
	}
}

// A live instance in a refused region must not cause the only permitted,
// stale-owned one to be dropped by prefer-live.
func TestFailoverRestrictsBeforeStalePolicy(t *testing.T) {
	services := []storage.Service{
		{ID: "eu", NodeID: "down", Region: "eu", Health: storage.HealthHealthy},
		{ID: "us", NodeID: "up", Region: "us", Health: storage.HealthHealthy},
	}
	got, err := NewSelector().Choose(services, Options{
		Region: "eu", Failover: Failover{Strict: true}, OwnerAlive: func(id string) bool { return id == "up" },
	})
	if err != nil || got.ID != "eu" {
		t.Fatalf("got %q, %v; want eu", got.ID, err)
	}
}
