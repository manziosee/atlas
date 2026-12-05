package api

import (
	"errors"
	"net/http"

	"github.com/manziosee/atlas/internal/httperr"
	"github.com/manziosee/atlas/internal/storage"
)

// nodeDrainResult reports a node-wide drain or undrain.
type nodeDrainResult struct {
	NodeID   string `json:"node_id"`
	Draining bool   `json:"draining"`
	// Services counts the node's instances when the request ran.
	Services int `json:"services"`
	// Changed were switched; the rest already had the requested state.
	Changed int                `json:"changed"`
	Failed  []nodeDrainFailure `json:"failed"`
}

type nodeDrainFailure struct {
	ServiceID string `json:"service_id"`
	Error     string `json:"error"`
}

// drainNode puts every service owned by a node into (or out of) draining,
// for maintenance such as an upgrade. It applies the same update as
// PATCH /v1/services/{id} {"draining": ...} to each instance, so the owner
// makes the change, forwarded from any node. It is a one-time action, not a
// node setting: instances registered afterwards are not drained.
func (d Deps) drainNode(draining bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if d.Registry == nil {
			d.writeError(w, r, errRegistryUnavailable)
			return
		}
		id := r.PathValue("id")
		services, err := d.Registry.List(r.Context(), storage.Filter{NodeID: id})
		if err != nil {
			d.writeError(w, r, err)
			return
		}
		if len(services) == 0 && !d.knownNode(id) {
			httperr.Write(w, http.StatusNotFound, httperr.CodeNotFound, "node "+id+" is not a cluster member and owns no services")
			return
		}
		result := nodeDrainResult{NodeID: id, Draining: draining, Services: len(services), Failed: []nodeDrainFailure{}}
		for _, service := range services {
			if service.Draining == draining {
				continue
			}
			value := draining
			if _, err := d.update(r.Context(), service.ID, 0, servicePatch{Draining: &value}); err != nil {
				if errors.Is(err, storage.ErrNotFound) {
					continue // deregistered while this ran
				}
				result.Failed = append(result.Failed, nodeDrainFailure{ServiceID: service.ID, Error: drainFailure(err)})
				continue
			}
			result.Changed++
		}
		writeJSON(w, http.StatusOK, result)
	}
}

// knownNode reports whether id is this node or appears in its member list.
func (d Deps) knownNode(id string) bool {
	if id == d.Cluster.LocalNode().ID {
		return true
	}
	for _, member := range d.Cluster.Members() {
		if member.ID == id {
			return true
		}
	}
	return false
}

func drainFailure(err error) string {
	if owner, ok := ownerOf(err); ok {
		return "the owning node " + owner + " did not accept the change; it may be down or unreachable"
	}
	var validation validationError
	if errors.As(err, &validation) {
		return validation.Error()
	}
	return "update failed"
}
