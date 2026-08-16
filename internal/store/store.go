// Package store keeps the inference service's books in memory.
//
// Everything is handed out sorted by identifier and handed out as a copy, so a
// caller can never reach in and change the books behind the service's back.
package store

import (
	"sort"
	"sync"
	"time"

	"tuili/internal/errs"
	"tuili/internal/model"
)

// Store is the inference service's books.
type Store struct {
	mu       sync.RWMutex
	models   map[string]model.Model
	versions map[string]model.Version
	nodes    map[string]model.Node
	tenants  map[string]model.Tenant
	requests map[string]model.Request
	nextReq  int
	now      time.Time
}

// New builds an empty set of books standing on an instant.
func New(now time.Time) *Store {
	return &Store{
		models:   map[string]model.Model{},
		versions: map[string]model.Version{},
		nodes:    map[string]model.Node{},
		tenants:  map[string]model.Tenant{},
		requests: map[string]model.Request{},
		now:      now,
	}
}

// Now returns the instant the books stand on.
func (s *Store) Now() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.now
}

// SetNow moves the books on to an instant.
func (s *Store) SetNow(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

// PutModel puts one model in the registry.
func (s *Store) PutModel(one model.Model) error {
	if one.ID == "" {
		return errs.New(errs.CodeBadRequest, "a model needs an identifier")
	}
	if one.ParamsB <= 0 {
		return errs.New(errs.CodeBadRequest, "model %s: %d billion parameters", one.ID, one.ParamsB)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.models[one.ID] = one
	return nil
}

// Model returns one model off the registry.
func (s *Store) Model(id string) (model.Model, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	one, ok := s.models[id]
	if !ok {
		return model.Model{}, errs.New(errs.CodeModelNotFound, "model %s is not in the registry", id)
	}
	return one, nil
}

// ListModels returns every model, by identifier.
func (s *Store) ListModels() []model.Model {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Model, 0, len(s.models))
	for _, one := range s.models {
		out = append(out, one)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// PutVersion publishes one version of a model.
func (s *Store) PutVersion(version model.Version) error {
	if version.ID == "" {
		return errs.New(errs.CodeBadRequest, "a version needs an identifier")
	}
	if !model.KnownPrecision(version.Precision) {
		return errs.New(errs.CodeBadRequest, "version %s: unknown precision %q",
			version.ID, version.Precision)
	}
	if !model.KnownVersionState(version.State) {
		return errs.New(errs.CodeBadRequest, "version %s: unknown state %q",
			version.ID, version.State)
	}
	if version.ContextTokens <= 0 {
		return errs.New(errs.CodeBadRequest, "version %s: a context of %d tokens",
			version.ID, version.ContextTokens)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.models[version.ModelID]; !ok {
		return errs.New(errs.CodeModelNotFound,
			"version %s belongs to model %s, which is not in the registry",
			version.ID, version.ModelID)
	}
	s.versions[version.ID] = version
	return nil
}

// Version returns one published version.
func (s *Store) Version(id string) (model.Version, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	version, ok := s.versions[id]
	if !ok {
		return model.Version{}, errs.New(errs.CodeVersionNotFound, "version %s was never published", id)
	}
	return version, nil
}

// VersionFilter narrows a version listing.
type VersionFilter struct {
	ModelID string
	State   model.VersionState
	// Precision keeps only the versions whose weights are stored that way.
	Precision model.Precision
	// Serving keeps only the versions that take requests.
	Serving bool
}

// ListVersions returns the published versions, by identifier.
func (s *Store) ListVersions(filter VersionFilter) []model.Version {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Version, 0, len(s.versions))
	for _, version := range s.versions {
		if filter.ModelID != "" && version.ModelID != filter.ModelID {
			continue
		}
		if filter.State != "" && version.State != filter.State {
			continue
		}
		if filter.Precision != "" && version.Precision != filter.Precision {
			continue
		}
		if filter.Serving && !version.Serving() {
			continue
		}
		out = append(out, version)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// SetVersionState moves a version to a state.
func (s *Store) SetVersionState(id string, state model.VersionState) error {
	if !model.KnownVersionState(state) {
		return errs.New(errs.CodeBadRequest, "unknown version state %q", state)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	version, ok := s.versions[id]
	if !ok {
		return errs.New(errs.CodeVersionNotFound, "version %s was never published", id)
	}
	version.State = state
	s.versions[id] = version
	return nil
}

// PutNode joins one serving node to the fleet.
func (s *Store) PutNode(node model.Node) error {
	if node.ID == "" {
		return errs.New(errs.CodeBadRequest, "a node needs an identifier")
	}
	if !model.KnownNodeState(node.State) {
		return errs.New(errs.CodeBadRequest, "node %s: unknown state %q", node.ID, node.State)
	}
	if node.MemoryGiB <= 0 {
		return errs.New(errs.CodeBadRequest, "node %s: %d GiB of memory", node.ID, node.MemoryGiB)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nodes[node.ID] = node
	return nil
}

// Node returns one serving node.
func (s *Store) Node(id string) (model.Node, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	node, ok := s.nodes[id]
	if !ok {
		return model.Node{}, errs.New(errs.CodeNodeNotFound, "node %s never joined the fleet", id)
	}
	return node, nil
}

// NodeFilter narrows a node listing.
type NodeFilter struct {
	Zone  string
	State model.NodeState
	// Ready keeps only the nodes that take slots.
	Ready bool
}

// ListNodes returns the serving nodes, by identifier.
func (s *Store) ListNodes(filter NodeFilter) []model.Node {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Node, 0, len(s.nodes))
	for _, node := range s.nodes {
		if filter.Zone != "" && node.Zone != filter.Zone {
			continue
		}
		if filter.State != "" && node.State != filter.State {
			continue
		}
		if filter.Ready && !node.Ready() {
			continue
		}
		out = append(out, node)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// SetNodeState moves a node to a state.
func (s *Store) SetNodeState(id string, state model.NodeState) error {
	if !model.KnownNodeState(state) {
		return errs.New(errs.CodeBadRequest, "unknown node state %q", state)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	node, ok := s.nodes[id]
	if !ok {
		return errs.New(errs.CodeNodeNotFound, "node %s never joined the fleet", id)
	}
	node.State = state
	s.nodes[id] = node
	return nil
}

// TakeMemory books GiB of a node's memory to a slot.
func (s *Store) TakeMemory(id string, gib int) error {
	if gib <= 0 {
		return errs.New(errs.CodeBadRequest, "take memory: %d GiB", gib)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	node, ok := s.nodes[id]
	if !ok {
		return errs.New(errs.CodeNodeNotFound, "node %s never joined the fleet", id)
	}
	if node.FreeGiB() < gib {
		return errs.New(errs.CodeNoRoom, "node %s has %d GiB free but %d GiB was asked for",
			node.ID, node.FreeGiB(), gib)
	}
	node.UsedGiB += gib
	s.nodes[id] = node
	return nil
}

// FreeMemory hands GiB of a node's memory back.
func (s *Store) FreeMemory(id string, gib int) error {
	if gib <= 0 {
		return errs.New(errs.CodeBadRequest, "free memory: %d GiB", gib)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	node, ok := s.nodes[id]
	if !ok {
		return errs.New(errs.CodeNodeNotFound, "node %s never joined the fleet", id)
	}
	node.UsedGiB -= gib
	if node.UsedGiB < 0 {
		node.UsedGiB = 0
	}
	s.nodes[id] = node
	return nil
}

// PutTenant signs one tenant up.
func (s *Store) PutTenant(tenant model.Tenant) error {
	if tenant.ID == "" {
		return errs.New(errs.CodeBadRequest, "a tenant needs an identifier")
	}
	if tenant.TokenAllowance < 0 {
		return errs.New(errs.CodeBadRequest, "tenant %s: an allowance of %d tokens",
			tenant.ID, tenant.TokenAllowance)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tenants[tenant.ID] = tenant
	return nil
}

// Tenant returns one tenant.
func (s *Store) Tenant(id string) (model.Tenant, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tenant, ok := s.tenants[id]
	if !ok {
		return model.Tenant{}, errs.New(errs.CodeTenantNotFound, "tenant %s never signed up", id)
	}
	return tenant, nil
}

// ListTenants returns every tenant, by identifier.
func (s *Store) ListTenants() []model.Tenant {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Tenant, 0, len(s.tenants))
	for _, tenant := range s.tenants {
		out = append(out, tenant)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// NextRequestID hands out the next request identifier.
func (s *Store) NextRequestID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextReq++
	return sequence("Q", s.nextReq, 5)
}

// PutRequest puts one request on the books.
func (s *Store) PutRequest(request model.Request) error {
	if request.ID == "" {
		return errs.New(errs.CodeBadRequest, "a request needs an identifier")
	}
	if !model.KnownRequestState(request.State) {
		return errs.New(errs.CodeBadRequest, "request %s: unknown state %q",
			request.ID, request.State)
	}
	if request.PromptTokens < 0 || request.NewTokens < 0 || request.ServedTokens < 0 {
		return errs.New(errs.CodeBadRequest, "request %s: a negative token count", request.ID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tenants[request.TenantID]; !ok {
		return errs.New(errs.CodeTenantNotFound,
			"request %s came from tenant %s, which never signed up",
			request.ID, request.TenantID)
	}
	if _, ok := s.versions[request.VersionID]; !ok {
		return errs.New(errs.CodeVersionNotFound,
			"request %s was sent against version %s, which was never published",
			request.ID, request.VersionID)
	}
	if request.NodeID != "" {
		if _, ok := s.nodes[request.NodeID]; !ok {
			return errs.New(errs.CodeNodeNotFound,
				"request %s was answered by node %s, which never joined the fleet",
				request.ID, request.NodeID)
		}
	}
	s.requests[request.ID] = request
	return nil
}

// Request returns one request.
func (s *Store) Request(id string) (model.Request, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	request, ok := s.requests[id]
	if !ok {
		return model.Request{}, errs.New(errs.CodeRequestNotFound, "request %s was never filed", id)
	}
	return request, nil
}

// RequestFilter narrows a request listing.
type RequestFilter struct {
	TenantID  string
	VersionID string
	NodeID    string
	State     model.RequestState
	// Open keeps only the requests that are still waiting on something.
	Open bool
}

// ListRequests returns the requests on the books, by identifier.
func (s *Store) ListRequests(filter RequestFilter) []model.Request {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Request, 0, len(s.requests))
	for _, request := range s.requests {
		if filter.TenantID != "" && request.TenantID != filter.TenantID {
			continue
		}
		if filter.VersionID != "" && request.VersionID != filter.VersionID {
			continue
		}
		if filter.NodeID != "" && request.NodeID != filter.NodeID {
			continue
		}
		if filter.State != "" && request.State != filter.State {
			continue
		}
		if filter.Open && !request.Open() {
			continue
		}
		out = append(out, request)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// sequence renders a running number the way the books print it.
func sequence(prefix string, n, width int) string {
	digits := make([]byte, 0, width)
	for value := n; value > 0; value /= 10 {
		digits = append(digits, byte('0'+value%10))
	}
	for len(digits) < width {
		digits = append(digits, '0')
	}
	out := make([]byte, 0, len(prefix)+1+len(digits))
	out = append(out, prefix...)
	out = append(out, '-')
	for i := len(digits) - 1; i >= 0; i-- {
		out = append(out, digits[i])
	}
	return string(out)
}
