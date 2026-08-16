package errs_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"tuili/internal/errs"
)

func TestChainCauseKeepsBothBranchesReachable(t *testing.T) {
	inner := errs.New(errs.CodeNoRoom, "no ready node has 36 GiB free")
	outer := errs.Wrap(errs.CodeServiceBusy, inner, "picking a node for V-0003")

	// The branch that names the code.
	if !errors.Is(outer, errs.ServiceBusy) {
		t.Error("the failure does not stand for its own code")
	}
	// The branch that carries the cause.
	if !errors.Is(outer, errs.NoRoom) {
		t.Error("the failure lost the cause underneath it")
	}
	if got := errs.Deepest(outer); got != errs.CodeNoRoom {
		t.Errorf("the innermost code is %q, want %q", got, errs.CodeNoRoom)
	}
	if got := errs.CodeOf(outer); got != errs.CodeServiceBusy {
		t.Errorf("the outermost code is %q, want %q", got, errs.CodeServiceBusy)
	}
	if got := errs.Depth(outer); got != 2 {
		t.Errorf("the chain is %d failure(s) deep, want 2", got)
	}
}

func TestChainCauseOfEveryPairOfCodes(t *testing.T) {
	// Whatever the two codes are, both have to stay reachable.
	codes := errs.Codes()
	for _, outerCode := range codes[:6] {
		for _, innerCode := range codes[6:12] {
			err := errs.Wrap(outerCode, errs.New(innerCode, "underneath"), "on top")

			outerSentinel := errs.SentinelFor(outerCode)
			innerSentinel := errs.SentinelFor(innerCode)
			if !errors.Is(err, outerSentinel) {
				t.Errorf("%s over %s: the outer code is unreachable", outerCode, innerCode)
			}
			if !errors.Is(err, innerSentinel) {
				t.Errorf("%s over %s: the inner code is unreachable", outerCode, innerCode)
			}
			if got := errs.Deepest(err); got != innerCode {
				t.Errorf("%s over %s: the innermost code is %q", outerCode, innerCode, got)
			}
		}
	}
}

func TestChainCauseThroughManyLayers(t *testing.T) {
	err := errs.New(errs.CodeContextTooLong, "the prompt is 70000 token(s)")
	for i := 0; i < 5; i++ {
		err = errs.Wrap(errs.CodeBadRequest, err, "layer %d", i)
	}

	if !errors.Is(err, errs.ContextTooLong) {
		t.Error("five layers of wrapping lost the innermost cause")
	}
	if !errors.Is(err, errs.BadRequest) {
		t.Error("five layers of wrapping lost the outermost code")
	}
	if got := errs.Deepest(err); got != errs.CodeContextTooLong {
		t.Errorf("the innermost code is %q, want %q", got, errs.CodeContextTooLong)
	}
	if got := errs.Depth(err); got != 6 {
		t.Errorf("the chain is %d failure(s) deep, want 6", got)
	}
}

func TestChainCauseReachesAFailureFromAnotherPackage(t *testing.T) {
	// The cause is often not one of ours at all: a context deadline is the usual
	// one. It has to stay reachable through the wrapping just the same.
	err := errs.Wrap(errs.CodeBudgetSpent, context.DeadlineExceeded, "the run outlasted its budget")

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("the wrapped failure lost the context deadline")
	}
	if !errors.Is(err, errs.BudgetSpent) {
		t.Error("the wrapped failure lost its own code")
	}
	if errors.Is(err, context.Canceled) {
		t.Error("a deadline was matched against a cancellation")
	}

	gaveUp := errs.Wrap(errs.CodeCancelled, context.Canceled, "the caller gave up")
	if !errors.Is(gaveUp, context.Canceled) {
		t.Error("the wrapped failure lost the cancellation")
	}
	if errors.Is(gaveUp, context.DeadlineExceeded) {
		t.Error("a cancellation was matched against a deadline")
	}
}

func TestChainCauseReachesAFailureUnderFmtErrorf(t *testing.T) {
	inner := errs.New(errs.CodeQuotaSpent, "T-004 has spent its allowance")
	middle := fmt.Errorf("billing the tenant: %w", inner)
	outer := errs.Wrap(errs.CodeBadRequest, middle, "accepting the order")

	if !errors.Is(outer, errs.QuotaSpent) {
		t.Error("the chain through fmt.Errorf lost the innermost code")
	}
	if !errors.Is(outer, errs.BadRequest) {
		t.Error("the chain through fmt.Errorf lost the outermost code")
	}
}

func TestChainCauseUnwrapHandsBackBothBranches(t *testing.T) {
	inner := errs.New(errs.CodeNoRoom, "nothing free")
	outer := errs.Wrap(errs.CodeServiceBusy, inner, "on top")

	fault, ok := outer.(*errs.Fault)
	if !ok {
		t.Fatalf("Wrap gave back a %T", outer)
	}
	branches := fault.Unwrap()
	if len(branches) != 2 {
		t.Fatalf("Unwrap handed back %d branch(es), want 2: %v", len(branches), branches)
	}

	sawSentinel := false
	sawCause := false
	for _, branch := range branches {
		if branch == errs.ServiceBusy {
			sawSentinel = true
		}
		if branch == inner {
			sawCause = true
		}
	}
	if !sawSentinel {
		t.Error("Unwrap did not hand back the sentinel that names the code")
	}
	if !sawCause {
		t.Error("Unwrap did not hand back the failure underneath")
	}
	if fault.Cause() != inner {
		t.Error("Cause did not hand back the failure underneath")
	}
}

func TestChainCauseOfAFreshFailure(t *testing.T) {
	// A failure with nothing underneath it has one branch: its own code.
	err := errs.New(errs.CodeNodeDraining, "N-03 is being emptied out")

	fault, ok := err.(*errs.Fault)
	if !ok {
		t.Fatalf("New gave back a %T", err)
	}
	branches := fault.Unwrap()
	if len(branches) != 1 {
		t.Fatalf("Unwrap handed back %d branch(es), want 1: %v", len(branches), branches)
	}
	if branches[0] != errs.NodeDraining {
		t.Errorf("the only branch is %v, want the NODE_DRAINING sentinel", branches[0])
	}
	if fault.Cause() != nil {
		t.Error("a fresh failure carries something underneath it")
	}
	if got := errs.Depth(err); got != 1 {
		t.Errorf("a fresh failure is %d deep, want 1", got)
	}
}

func TestChainCauseErrorsAsReachesEveryLayer(t *testing.T) {
	inner := errs.New(errs.CodeNoRoom, "nothing free")
	outer := errs.Wrap(errs.CodeServiceBusy, inner, "on top")

	var fault *errs.Fault
	if !errors.As(outer, &fault) {
		t.Fatal("errors.As could not reach the outermost failure")
	}
	if fault.Code != errs.CodeServiceBusy {
		t.Errorf("errors.As reached the %q layer, want the outermost %q",
			fault.Code, errs.CodeServiceBusy)
	}

	var next *errs.Fault
	if !errors.As(fault.Cause(), &next) {
		t.Fatal("errors.As could not reach the layer underneath")
	}
	if next.Code != errs.CodeNoRoom {
		t.Errorf("the layer underneath is %q, want %q", next.Code, errs.CodeNoRoom)
	}
}

func TestChainCauseHelpersWalkTheWholeChain(t *testing.T) {
	// Missing and Retryable both ask about the whole chain, so a cause buried under
	// a wrapping still has to answer for it.
	missing := errs.Wrap(errs.CodeBadRequest,
		errs.New(errs.CodeVersionNotFound, "V-9999"), "accepting the order")
	if !errs.Missing(missing) {
		t.Error("a version that was never published is not counted as missing")
	}

	retryable := errs.Wrap(errs.CodeBadRequest,
		errs.New(errs.CodeNoRoom, "nothing free"), "picking a node")
	if !errs.Retryable(retryable) {
		t.Error("a node with no room is not counted as worth another go")
	}

	neither := errs.Wrap(errs.CodeBadRequest,
		errs.New(errs.CodeContextTooLong, "too long"), "accepting the order")
	if errs.Missing(neither) {
		t.Error("a prompt that is too long was counted as missing")
	}
	if errs.Retryable(neither) {
		t.Error("a prompt that is too long was counted as worth another go")
	}
}

func TestChainCauseMessageCarriesBothEnds(t *testing.T) {
	inner := errs.New(errs.CodeNoRoom, "no ready node has 36 GiB free")
	outer := errs.Wrap(errs.CodeServiceBusy, inner, "picking a node for V-0003")

	want := "SERVICE_BUSY: picking a node for V-0003: NO_ROOM: no ready node has 36 GiB free"
	if got := outer.Error(); got != want {
		t.Errorf("Error = %q, want %q", got, want)
	}
	if got := errs.DetailOf(outer); got != "picking a node for V-0003" {
		t.Errorf("DetailOf = %q", got)
	}
}

func TestChainCauseOfSomethingElseEntirely(t *testing.T) {
	plain := errors.New("something the service knows nothing about")
	if got := errs.CodeOf(plain); got != "" {
		t.Errorf("CodeOf of a plain failure = %q", got)
	}
	if got := errs.Deepest(plain); got != "" {
		t.Errorf("Deepest of a plain failure = %q", got)
	}
	if got := errs.Depth(plain); got != 0 {
		t.Errorf("Depth of a plain failure = %d", got)
	}
	if errs.Missing(plain) || errs.Retryable(plain) {
		t.Error("a plain failure was classified")
	}
	if got := errs.CodeOf(nil); got != "" {
		t.Errorf("CodeOf(nil) = %q", got)
	}

	var none *errs.Fault
	if got := none.Error(); got != "<nil fault>" {
		t.Errorf("a nil fault prints as %q", got)
	}
	if none.Unwrap() != nil {
		t.Error("a nil fault has branches")
	}
	if none.Cause() != nil {
		t.Error("a nil fault has a cause")
	}
}

func TestChainCauseWrapOfNothing(t *testing.T) {
	err := errs.Wrap(errs.CodeBadRequest, nil, "nothing underneath")
	if !errors.Is(err, errs.BadRequest) {
		t.Error("wrapping nothing lost the code")
	}
	fault, ok := err.(*errs.Fault)
	if !ok {
		t.Fatalf("Wrap gave back a %T", err)
	}
	if fault.Cause() != nil {
		t.Error("wrapping nothing put something underneath")
	}
	if got := errs.Depth(err); got != 1 {
		t.Errorf("the chain is %d deep, want 1", got)
	}
}

func TestChainCauseSentinelsAndCodes(t *testing.T) {
	codes := errs.Codes()
	if len(codes) != 16 {
		t.Fatalf("%d code(s), want 16", len(codes))
	}
	seen := map[errs.Code]bool{}
	for _, code := range codes {
		if seen[code] {
			t.Errorf("%s is listed twice", code)
		}
		seen[code] = true

		sentinel := errs.SentinelFor(code)
		if sentinel == nil {
			t.Errorf("%s has no sentinel", code)
			continue
		}
		if sentinel.Error() != string(code) {
			t.Errorf("the %s sentinel prints as %q", code, sentinel.Error())
		}
		if !errors.Is(errs.New(code, "raised"), sentinel) {
			t.Errorf("a fresh %s does not stand for its sentinel", code)
		}
	}
	if got := errs.SentinelFor("NOT_A_CODE"); got != nil {
		t.Errorf("SentinelFor of a code nobody knows = %v", got)
	}
}

func TestChainCauseDoesNotMatchTheWrongCode(t *testing.T) {
	err := errs.Wrap(errs.CodeServiceBusy,
		errs.New(errs.CodeNoRoom, "nothing free"), "on top")

	for _, other := range []error{
		errs.QuotaSpent, errs.BudgetSpent, errs.NodeNotFound,
		errs.ContextTooLong, errs.AlreadyServed,
	} {
		if errors.Is(err, other) {
			t.Errorf("the failure was matched against %v", other)
		}
	}
}
