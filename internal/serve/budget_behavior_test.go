package serve_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"tuili/internal/errs"
	"tuili/internal/model"
	"tuili/internal/quota"
	"tuili/internal/seed"
	"tuili/internal/serve"
	"tuili/internal/store"
)

// newServe builds a serving service on the demo data set.
//
// The tick is turned down so a run costs a known amount of metered time rather
// than any real waiting.
func newServe(t *testing.T) (*serve.Service, *store.Store) {
	t.Helper()
	st := store.New(seed.Now())
	if err := seed.Load(st); err != nil {
		t.Fatalf("load the demo data set: %v", err)
	}
	quotas := quota.New(st)
	quotas.LoadFromBooks()
	return serve.New(st, quotas).WithTick(time.Millisecond), st
}

// queued puts a fresh request on the books and hands back its identifier.
func queued(t *testing.T, st *store.Store, newTokens int) string {
	t.Helper()
	request := model.Request{
		ID:           st.NextRequestID(),
		TenantID:     seed.BigTenantID,
		VersionID:    "V-0001",
		SentAt:       st.Now(),
		PromptTokens: 100,
		NewTokens:    newTokens,
		State:        model.RequestQueued,
	}
	if err := st.PutRequest(request); err != nil {
		t.Fatalf("put a request: %v", err)
	}
	return request.ID
}

func TestRunBudgetStopsARunThatOutlastsIt(t *testing.T) {
	service, st := newServe(t)

	// Two hundred tokens at a metered millisecond each cannot fit in twenty
	// milliseconds, so the run has to stop of its own accord.
	id := queued(t, st, 200)
	result, err := service.Run(context.Background(), id, 20*time.Millisecond)
	if err != nil {
		t.Fatalf("run %s: %v", id, err)
	}

	if result.Complete {
		t.Fatalf("the run says it finished: %+v", result)
	}
	if result.Code != errs.CodeBudgetSpent {
		t.Errorf("the run stopped with %q, want %q", result.Code, errs.CodeBudgetSpent)
	}
	if result.Produced >= result.Asked {
		t.Errorf("the run produced %d of %d token(s): the budget has to bite",
			result.Produced, result.Asked)
	}
	if result.Produced <= 0 {
		t.Errorf("the run produced %d token(s), want some", result.Produced)
	}
	if result.NodeID == "" {
		t.Error("the run names no node")
	}
}

func TestRunBudgetStopsEveryBudgetThatIsTooSmall(t *testing.T) {
	service, st := newServe(t)

	for _, budget := range []time.Duration{
		time.Millisecond, 5 * time.Millisecond, 20 * time.Millisecond,
		50 * time.Millisecond, 100 * time.Millisecond,
	} {
		id := queued(t, st, 400)
		result, err := service.Run(context.Background(), id, budget)
		if err != nil {
			t.Fatalf("run %s on a budget of %s: %v", id, budget, err)
		}
		if result.Complete {
			t.Errorf("a budget of %s let a 400 token run finish", budget)
		}
		if result.Code != errs.CodeBudgetSpent {
			t.Errorf("a budget of %s stopped with %q, want %q",
				budget, result.Code, errs.CodeBudgetSpent)
		}
		if result.Produced >= 400 {
			t.Errorf("a budget of %s produced all %d token(s)", budget, result.Produced)
		}
	}
}

func TestRunBudgetLetsARunThatFitsFinish(t *testing.T) {
	service, st := newServe(t)

	// Ten tokens at a metered millisecond each fit inside two seconds with room to
	// spare, so this run has to go all the way through.
	id := queued(t, st, 10)
	result, err := service.Run(context.Background(), id, 2*time.Second)
	if err != nil {
		t.Fatalf("run %s: %v", id, err)
	}
	if !result.Complete {
		t.Fatalf("a run that fits its budget did not finish: %+v", result)
	}
	if result.Code != "" {
		t.Errorf("a run that fits its budget stopped with %q", result.Code)
	}
	if result.Produced != 10 {
		t.Errorf("the run produced %d of 10 token(s)", result.Produced)
	}
}

func TestRunBudgetGrowsWithTheBudget(t *testing.T) {
	service, st := newServe(t)

	// A bigger budget has to buy more tokens: this is what says the budget is
	// really being watched rather than ignored.
	small := queued(t, st, 400)
	smallResult, err := service.Run(context.Background(), small, 10*time.Millisecond)
	if err != nil {
		t.Fatalf("run on the small budget: %v", err)
	}
	big := queued(t, st, 400)
	bigResult, err := service.Run(context.Background(), big, 100*time.Millisecond)
	if err != nil {
		t.Fatalf("run on the big budget: %v", err)
	}

	if bigResult.Produced <= smallResult.Produced {
		t.Errorf("a ten times bigger budget bought %d token(s) against %d",
			bigResult.Produced, smallResult.Produced)
	}
	for _, result := range []serve.Result{smallResult, bigResult} {
		if result.Complete || result.Code != errs.CodeBudgetSpent {
			t.Errorf("the run = %+v, want stopped by its budget", result)
		}
	}
}

func TestRunBudgetStillObeysACallerThatGivesUp(t *testing.T) {
	service, st := newServe(t)

	id := queued(t, st, 200)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	result, err := service.Run(ctx, id, time.Hour)
	if err != nil {
		t.Fatalf("run %s: %v", id, err)
	}
	if result.Complete {
		t.Fatalf("a run whose caller gave up finished: %+v", result)
	}
	if result.Code != errs.CodeCancelled {
		t.Errorf("the run stopped with %q, want %q", result.Code, errs.CodeCancelled)
	}
	if result.Produced != 0 {
		t.Errorf("the run produced %d token(s) after the caller gave up", result.Produced)
	}
}

func TestRunBudgetKeepsTheCauseReachable(t *testing.T) {
	service, st := newServe(t)

	id := queued(t, st, 400)
	result, err := service.Run(context.Background(), id, 5*time.Millisecond)
	if err != nil {
		t.Fatalf("run %s: %v", id, err)
	}
	if result.Detail == "" {
		t.Error("the run stopped without saying why")
	}
	if result.Code != errs.CodeBudgetSpent {
		t.Fatalf("the run stopped with %q", result.Code)
	}
	// The clock that ran out is the cause underneath the code, and it has to stay
	// reachable through the wrapping the run put on it.
	if !result.FromDeadline {
		t.Error("a run stopped by its budget does not report a clock running out")
	}

	// A caller giving up is a different cause, and must not be read as a clock.
	gaveUp := queued(t, st, 400)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stopped, err := service.Run(ctx, gaveUp, time.Hour)
	if err != nil {
		t.Fatalf("run %s: %v", gaveUp, err)
	}
	if stopped.Code != errs.CodeCancelled {
		t.Fatalf("the run stopped with %q", stopped.Code)
	}
	if stopped.FromDeadline {
		t.Error("a run whose caller gave up reports a clock running out")
	}

	// And a run that went through reports neither.
	whole := queued(t, st, 5)
	fine, err := service.Run(context.Background(), whole, time.Hour)
	if err != nil {
		t.Fatalf("run %s: %v", whole, err)
	}
	if fine.FromDeadline || fine.Code != "" {
		t.Errorf("a run that went through = %+v", fine)
	}
}

func TestRunBudgetWritesTheProgressBack(t *testing.T) {
	service, st := newServe(t)

	id := queued(t, st, 300)
	result, err := service.Run(context.Background(), id, 20*time.Millisecond)
	if err != nil {
		t.Fatalf("run %s: %v", id, err)
	}

	request, err := st.Request(id)
	if err != nil {
		t.Fatalf("read %s: %v", id, err)
	}
	if request.ServedTokens != result.Produced {
		t.Errorf("the books say %d token(s) but the run says %d",
			request.ServedTokens, result.Produced)
	}
	if request.NodeID != result.NodeID {
		t.Errorf("the books say node %q but the run says %q", request.NodeID, result.NodeID)
	}
	if request.State != model.RequestServed {
		t.Errorf("a partly answered request is %s, want served", request.State)
	}
	if request.Complete() {
		t.Error("a partly answered request counts as complete")
	}
}

func TestRunBudgetOfTheSeededQueuedRequest(t *testing.T) {
	service, st := newServe(t)

	before, err := st.Request(seed.QueuedRequestID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.QueuedRequestID, err)
	}
	if before.State != model.RequestQueued {
		t.Fatalf("%s is %s, want queued", before.ID, before.State)
	}

	result, err := service.Run(context.Background(), seed.QueuedRequestID, 30*time.Millisecond)
	if err != nil {
		t.Fatalf("run %s: %v", seed.QueuedRequestID, err)
	}
	if result.Asked != before.NewTokens {
		t.Errorf("the run asked for %d token(s), want %d", result.Asked, before.NewTokens)
	}
	if result.Complete {
		t.Errorf("the seeded request finished inside 30ms: %+v", result)
	}
	if result.Code != errs.CodeBudgetSpent {
		t.Errorf("the seeded request stopped with %q", result.Code)
	}
}

func TestRunBudgetChargesOnlyWhatWasProduced(t *testing.T) {
	st := store.New(seed.Now())
	if err := seed.Load(st); err != nil {
		t.Fatalf("load the demo data set: %v", err)
	}
	quotas := quota.New(st)
	service := serve.New(st, quotas).WithTick(time.Millisecond)

	id := queued(t, st, 400)
	result, err := service.Run(context.Background(), id, 20*time.Millisecond)
	if err != nil {
		t.Fatalf("run %s: %v", id, err)
	}
	if spent := quotas.Spent(seed.BigTenantID); spent != 100+result.Produced {
		t.Errorf("the tenant was billed %d token(s), want %d",
			spent, 100+result.Produced)
	}
}

func TestRunBudgetRefusals(t *testing.T) {
	service, st := newServe(t)

	if _, err := service.Run(context.Background(), "Q-99999", time.Second); !errors.Is(err, errs.RequestNotFound) {
		t.Errorf("a request that was never filed reported %v", err)
	}
	if _, err := service.Run(context.Background(), seed.RefusedRequestID, time.Second); !errors.Is(err, errs.AlreadyServed) {
		t.Errorf("a request that was already turned away reported %v", err)
	}
	for _, budget := range []time.Duration{0, -time.Second} {
		if _, err := service.Run(context.Background(), seed.QueuedRequestID, budget); !errors.Is(err, errs.BadRequest) {
			t.Errorf("a budget of %s reported %v", budget, err)
		}
	}
	//lint:ignore SA1012 a nil context is exactly what this checks
	if _, err := service.Run(nil, seed.QueuedRequestID, time.Second); !errors.Is(err, errs.BadRequest) {
		t.Errorf("a nil context reported %v", err)
	}
	_ = st
}
