package routing

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/manziosee/atlas/internal/storage"
)

// MaxFailoverRegions bounds the regions one lookup may name.
const MaxFailoverRegions = 8

// Reserved words in a failover list.
const (
	failoverNone = "none"
	failoverAny  = "any"
)

// Failover is where a lookup may go when its preferred region has no usable
// instance. The zero value allows every region, with no order among them.
type Failover struct {
	// Regions are tried in order after the preferred region.
	Regions []string
	// Strict limits the lookup to the preferred region and Regions.
	Strict bool
}

// ParseFailover reads a comma-separated region list: "us,ap" tries those
// regions in order and no others, a final "any" then allows every region, and
// "none" alone keeps the lookup in its preferred region.
func ParseFailover(region, value string) (Failover, error) {
	if value == "" {
		return Failover{}, nil
	}
	if region == "" {
		return Failover{}, errors.New("routing: failover needs a region")
	}
	if value == failoverNone {
		return Failover{Strict: true}, nil
	}
	failover := Failover{Strict: true}
	parts := strings.Split(value, ",")
	for i, part := range parts {
		part = strings.TrimSpace(part)
		switch {
		case part == failoverAny:
			if i != len(parts)-1 {
				return Failover{}, errors.New("routing: any must be the last failover region")
			}
			failover.Strict = false
			continue
		case part == failoverNone:
			return Failover{}, errors.New("routing: none cannot be combined with other failover regions")
		case part == "" || len(part) > 64:
			return Failover{}, errors.New("routing: failover regions must be 1-64 characters")
		case part == region || slices.Contains(failover.Regions, part):
			return Failover{}, fmt.Errorf("routing: failover lists region %q more than once", part)
		}
		failover.Regions = append(failover.Regions, part)
	}
	if len(failover.Regions) > MaxFailoverRegions {
		return Failover{}, fmt.Errorf("routing: at most %d failover regions are allowed", MaxFailoverRegions)
	}
	return failover, nil
}

// allowed drops instances outside the permitted regions.
func (f Failover) allowed(services []storage.Service, region string) []storage.Service {
	if !f.Strict || region == "" {
		return services
	}
	kept := make([]storage.Service, 0, len(services))
	for _, service := range services {
		if service.Region == region || slices.Contains(f.Regions, service.Region) {
			kept = append(kept, service)
		}
	}
	return kept
}

// prefer returns the instances of the first region, in failover order, that
// has any, or all of them when none of those regions does.
func (f Failover) prefer(services []storage.Service, region string) []storage.Service {
	if region == "" {
		return services
	}
	for _, candidate := range append([]string{region}, f.Regions...) {
		local := make([]storage.Service, 0, len(services))
		for _, service := range services {
			if service.Region == candidate {
				local = append(local, service)
			}
		}
		if len(local) > 0 {
			return local
		}
	}
	return services
}
