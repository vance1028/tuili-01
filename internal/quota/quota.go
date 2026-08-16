// Package quota keeps track of the tokens each tenant has spent.
package quota

import (
	"sort"
	"sync"

	"tuili/internal/errs"
	"tuili/internal/model"
	"tuili/internal/store"
)

// Service keeps the tallies.
type Service struct {
	store *store.Store

	mu sync.Mutex
	// spent is how many tokens each tenant has moved in the current window.
	spent map[string]int
	// refused is how many requests each tenant has had turned away.
	refused map[string]int
}

// New builds a quota service.
func New(st *store.Store) *Service {
	return &Service{store: st, spent: map[string]int{}, refused: map[string]int{}}
}

// Spent returns how many tokens a tenant has moved.
func (s *Service) Spent(tenantID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.spent[tenantID]
}

// Refused returns how many of a tenant's requests were turned away.
func (s *Service) Refused(tenantID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refused[tenantID]
}

// Reset clears every tally.
func (s *Service) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spent = map[string]int{}
	s.refused = map[string]int{}
}

// Check reports whether a tenant may still move that many tokens.
func (s *Service) Check(tenantID string, tokens int) error {
	if tokens < 0 {
		return errs.New(errs.CodeBadRequest, "check quota: %d tokens", tokens)
	}
	tenant, err := s.store.Tenant(tenantID)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.spent[tenantID]+tokens > tenant.TokenAllowance {
		return errs.New(errs.CodeQuotaSpent,
			"tenant %s has moved %d of %d token(s) and asked for %d more",
			tenant.ID, s.spent[tenantID], tenant.TokenAllowance, tokens)
	}
	return nil
}

// Charge books tokens against a tenant, refusing the ones that go over.
func (s *Service) Charge(tenantID string, tokens int) error {
	if err := s.Check(tenantID, tokens); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spent[tenantID] += tokens
	return nil
}

// NoteRefusal books one request that was turned away.
func (s *Service) NoteRefusal(tenantID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refused[tenantID]++
}

// Row is what one tenant has used.
type Row struct {
	TenantID string `json:"tenant_id"`
	// Name is what the books call the tenant.
	Name string `json:"name"`
	// Tier is what it pays for.
	Tier string `json:"tier"`
	// Allowance is how many tokens it may move.
	Allowance int `json:"allowance"`
	// Spent is how many it has moved.
	Spent int `json:"spent"`
	// Left is how many it has left.
	Left int `json:"left"`
	// UsedPercent is how much of the allowance is gone, in whole percent.
	UsedPercent int `json:"used_percent"`
	// Refused is how many of its requests were turned away.
	Refused int `json:"refused"`
	// Exhausted reports whether it has nothing left.
	Exhausted bool `json:"exhausted"`
}

// Rows returns what every tenant has used, by identifier.
func (s *Service) Rows() []Row {
	tenants := s.store.ListTenants()

	s.mu.Lock()
	spent := make(map[string]int, len(s.spent))
	for id, tokens := range s.spent {
		spent[id] = tokens
	}
	refused := make(map[string]int, len(s.refused))
	for id, count := range s.refused {
		refused[id] = count
	}
	s.mu.Unlock()

	out := make([]Row, 0, len(tenants))
	for _, tenant := range tenants {
		used := spent[tenant.ID]
		left := tenant.TokenAllowance - used
		if left < 0 {
			left = 0
		}
		row := Row{
			TenantID:  tenant.ID,
			Name:      tenant.Name,
			Tier:      tenant.Tier,
			Allowance: tenant.TokenAllowance,
			Spent:     used,
			Left:      left,
			Refused:   refused[tenant.ID],
			Exhausted: left == 0,
		}
		if tenant.TokenAllowance > 0 {
			row.UsedPercent = used * 100 / tenant.TokenAllowance
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TenantID < out[j].TenantID })
	return out
}

// LoadFromBooks tallies up what the requests already on the books have moved.
func (s *Service) LoadFromBooks() {
	tallies := map[string]int{}
	refusals := map[string]int{}
	for _, request := range s.store.ListRequests(store.RequestFilter{}) {
		tallies[request.TenantID] += request.TotalTokens()
		if request.State == model.RequestRefused {
			refusals[request.TenantID]++
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.spent = tallies
	s.refused = refusals
}

// Totals is what every tenant has used together.
type Totals struct {
	// Tenants is how many tenants are signed up.
	Tenants int `json:"tenants"`
	// Allowance is how many tokens they may move between them.
	Allowance int `json:"allowance"`
	// Spent is how many they have moved.
	Spent int `json:"spent"`
	// Refused is how many requests were turned away.
	Refused int `json:"refused"`
	// Exhausted is how many tenants have nothing left.
	Exhausted int `json:"exhausted"`
}

// UsedPercent returns how much of the whole allowance is gone.
func (t Totals) UsedPercent() int {
	if t.Allowance <= 0 {
		return 0
	}
	return t.Spent * 100 / t.Allowance
}

// Totals adds every tenant up.
func (s *Service) Totals() Totals {
	totals := Totals{}
	for _, row := range s.Rows() {
		totals.Tenants++
		totals.Allowance += row.Allowance
		totals.Spent += row.Spent
		totals.Refused += row.Refused
		if row.Exhausted {
			totals.Exhausted++
		}
	}
	return totals
}
