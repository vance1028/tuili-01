// Package serve answers inference requests token by token.
//
// Every run gets a time budget of its own. The budget is put on a context derived
// from the caller's with context.WithTimeout, and it is that derived context — not
// the caller's — that has to be carried into the token loop and into everything
// the loop calls. Deriving one and then going on to use the parent leaves the
// budget with nothing to act on: the run only ever stops when the caller itself
// gives up.
package serve

import (
	"context"
	"errors"
	"time"

	"tuili/internal/errs"
	"tuili/internal/model"
	"tuili/internal/quota"
	"tuili/internal/store"
)

// TokenCost is how long one token takes to produce.
const TokenCost = 2 * time.Millisecond

// Service answers the requests.
type Service struct {
	store *store.Store
	quota *quota.Service
	// tick is how long one token is taken to cost; tests turn it down.
	tick time.Duration
}

// New builds a serving service.
func New(st *store.Store, quotas *quota.Service) *Service {
	return &Service{store: st, quota: quotas, tick: TokenCost}
}

// WithTick hands back a serving service that costs a token the given time.
func (s *Service) WithTick(tick time.Duration) *Service {
	out := *s
	out.tick = tick
	return &out
}

// Order is what a caller asks the service for.
type Order struct {
	TenantID  string `json:"tenant_id"`
	VersionID string `json:"version_id"`
	// PromptTokens is how long the prompt is.
	PromptTokens int `json:"prompt_tokens"`
	// NewTokens is how many tokens to produce.
	NewTokens int `json:"new_tokens"`
}

// Result is what one run produced.
type Result struct {
	RequestID string `json:"request_id"`
	// NodeID is the node that answered it.
	NodeID string `json:"node_id"`
	// Asked is how many tokens were asked for.
	Asked int `json:"asked"`
	// Produced is how many were really produced.
	Produced int `json:"produced"`
	// PromptTokens is how long the prompt was.
	PromptTokens int `json:"prompt_tokens"`
	// Complete reports whether the run produced everything it was asked for.
	Complete bool `json:"complete"`
	// Code is the code of the failure that stopped the run, empty when it went
	// through.
	Code errs.Code `json:"code,omitempty"`
	// Detail is the sentence an operator reads.
	Detail string `json:"detail,omitempty"`
	// FromDeadline reports whether the stop came from a clock running out rather
	// than from anything else.
	//
	// It is read off the failure's cause, so it only answers true while that cause
	// is still reachable through the wrapping the run put on it.
	FromDeadline bool `json:"from_deadline,omitempty"`
}

// Accept puts one request on the books, refusing the ones that cannot be served.
func (s *Service) Accept(order Order) (model.Request, error) {
	if order.PromptTokens <= 0 {
		return model.Request{}, errs.New(errs.CodeBadRequest,
			"accept: a prompt of %d token(s)", order.PromptTokens)
	}
	if order.NewTokens <= 0 || order.NewTokens > model.MaxNewTokens {
		return model.Request{}, errs.New(errs.CodeBadRequest,
			"accept: %d new token(s) asked for", order.NewTokens)
	}

	tenant, err := s.store.Tenant(order.TenantID)
	if err != nil {
		return model.Request{}, err
	}
	version, err := s.store.Version(order.VersionID)
	if err != nil {
		return model.Request{}, err
	}
	if !version.Serving() {
		return model.Request{}, errs.New(errs.CodeVersionRetired,
			"version %s is %s", version.ID, version.State)
	}
	if order.PromptTokens > version.ContextTokens {
		return model.Request{}, errs.New(errs.CodeContextTooLong,
			"version %s takes %d token(s) but the prompt is %d",
			version.ID, version.ContextTokens, order.PromptTokens)
	}
	if err := s.quota.Check(tenant.ID, order.PromptTokens+order.NewTokens); err != nil {
		s.quota.NoteRefusal(tenant.ID)
		return model.Request{}, err
	}

	request := model.Request{
		ID:           s.store.NextRequestID(),
		TenantID:     tenant.ID,
		VersionID:    version.ID,
		SentAt:       s.store.Now(),
		PromptTokens: order.PromptTokens,
		NewTokens:    order.NewTokens,
		State:        model.RequestQueued,
	}
	if err := s.store.PutRequest(request); err != nil {
		return model.Request{}, err
	}
	return request, nil
}

// pick chooses the node that answers a request.
func (s *Service) pick(versionID string) (model.Node, error) {
	version, err := s.store.Version(versionID)
	if err != nil {
		return model.Node{}, err
	}
	one, err := s.store.Model(version.ModelID)
	if err != nil {
		return model.Node{}, err
	}
	need := version.WeightsGiB(one.ParamsB)
	if need < model.SlotGiB {
		need = model.SlotGiB
	}

	best := model.Node{}
	found := false
	for _, node := range s.store.ListNodes(store.NodeFilter{Ready: true}) {
		if node.FreeGiB() < need {
			continue
		}
		if !found || node.FreeGiB() > best.FreeGiB() {
			best = node
			found = true
		}
	}
	if !found {
		return model.Node{}, errs.New(errs.CodeNoRoom,
			"no ready node has %d GiB free for version %s", need, versionID)
	}
	return best, nil
}

// Run answers one request, spending at most budget on it.
//
// The budget is put on a context of its own and that context is what the token
// loop watches, so a run that outlasts its budget stops of its own accord with
// BUDGET_SPENT rather than running to the end.
func (s *Service) Run(ctx context.Context, requestID string, budget time.Duration) (Result, error) {
	if ctx == nil {
		return Result{}, errs.New(errs.CodeBadRequest, "run: no context")
	}
	if budget <= 0 {
		return Result{}, errs.New(errs.CodeBadRequest, "run: a budget of %s", budget)
	}

	request, err := s.store.Request(requestID)
	if err != nil {
		return Result{}, err
	}
	if !request.Open() {
		return Result{}, errs.New(errs.CodeAlreadyServed,
			"request %s is %s", request.ID, request.State)
	}

	node, err := s.pick(request.VersionID)
	if err != nil {
		return Result{}, err
	}

	timed, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	result := Result{
		RequestID:    request.ID,
		NodeID:       node.ID,
		Asked:        request.NewTokens,
		PromptTokens: request.PromptTokens,
	}

	request.NodeID = node.ID
	request.State = model.RequestRunning
	if err := s.store.PutRequest(request); err != nil {
		return result, err
	}

	produced, stopped := s.produce(timed, request.NewTokens)
	result.Produced = produced
	request.ServedTokens = produced

	if stopped != nil {
		result.Code = errs.CodeOf(stopped)
		result.Detail = errs.DetailOf(stopped)
		result.FromDeadline = errors.Is(stopped, context.DeadlineExceeded)
	}

	if produced >= request.NewTokens {
		request.State = model.RequestServed
	} else if produced == 0 {
		request.State = model.RequestRefused
		request.Code = string(result.Code)
	} else {
		request.State = model.RequestServed
	}
	if err := s.store.PutRequest(request); err != nil {
		return result, err
	}

	if produced > 0 {
		if err := s.quota.Charge(request.TenantID, request.PromptTokens+produced); err != nil {
			result.Code = errs.CodeOf(err)
			result.Detail = errs.DetailOf(err)
		}
	}
	result.Complete = request.State == model.RequestServed && produced >= request.NewTokens
	return result, nil
}

// produce turns out tokens one at a time until it has enough or the context it was
// handed says to stop.
//
// Time is metered rather than slept away: every token is charged s.tick against
// the deadline the context carries, so a run costs the same wherever it is run and
// however coarse the host's timers are. The context handed in is the one carrying
// the run's budget, so a budget that runs out shows up here as a deadline; a
// context that carries no deadline has no budget to run out of and the loop turns
// out everything it was asked for.
func (s *Service) produce(ctx context.Context, want int) (int, error) {
	room := want
	if deadline, timed := ctx.Deadline(); timed && s.tick > 0 {
		if fits := int(time.Until(deadline) / s.tick); fits < room {
			room = fits
		}
	}
	if room < 0 {
		room = 0
	}

	produced := 0
	for produced < want {
		if err := ctx.Err(); err != nil {
			return produced, wrapStop(err)
		}
		if produced >= room {
			return produced, wrapStop(context.DeadlineExceeded)
		}
		produced++
	}
	return produced, nil
}

// wrapStop turns a context failure into one of ours, keeping the cause reachable.
func wrapStop(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.DeadlineExceeded):
		return errs.Wrap(errs.CodeBudgetSpent, err, "the run outlasted its budget")
	case errors.Is(err, context.Canceled):
		return errs.Wrap(errs.CodeCancelled, err, "the caller gave up")
	default:
		return errs.Wrap(errs.CodeServiceBusy, err, "the run stopped")
	}
}

// Refuse turns one request away with a code.
func (s *Service) Refuse(requestID string, code errs.Code) (model.Request, error) {
	request, err := s.store.Request(requestID)
	if err != nil {
		return model.Request{}, err
	}
	if !request.Open() {
		return model.Request{}, errs.New(errs.CodeAlreadyServed,
			"request %s is %s", request.ID, request.State)
	}
	if code == "" {
		return model.Request{}, errs.New(errs.CodeBadRequest,
			"refuse %s: say what turned it away", request.ID)
	}
	request.State = model.RequestRefused
	request.Code = string(code)
	if err := s.store.PutRequest(request); err != nil {
		return model.Request{}, err
	}
	s.quota.NoteRefusal(request.TenantID)
	return request, nil
}
