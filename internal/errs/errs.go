// Package errs carries the failures of the inference service.
//
// A failure has two things hanging off it: the sentinel that names its code, so
// the rest of the program can classify it, and the failure it was built on top of,
// so the original cause stays reachable. Both are handed out by Unwrap, which is
// why it returns a slice: dropping either branch would leave one of the two
// unreachable while the other still looks fine.
package errs

import (
	"errors"
	"fmt"
)

// Code names what went wrong.
type Code string

// The codes the service raises.
const (
	// CodeBadRequest is asked-for nonsense.
	CodeBadRequest Code = "BAD_REQUEST"
	// CodeModelNotFound is a model nobody registered.
	CodeModelNotFound Code = "MODEL_NOT_FOUND"
	// CodeVersionNotFound is a model version nobody published.
	CodeVersionNotFound Code = "VERSION_NOT_FOUND"
	// CodeNodeNotFound is a serving node nobody joined.
	CodeNodeNotFound Code = "NODE_NOT_FOUND"
	// CodeTenantNotFound is a tenant nobody signed up.
	CodeTenantNotFound Code = "TENANT_NOT_FOUND"
	// CodeRequestNotFound is a request nobody filed.
	CodeRequestNotFound Code = "REQUEST_NOT_FOUND"
	// CodeVersionRetired is a version that was taken out of service.
	CodeVersionRetired Code = "VERSION_RETIRED"
	// CodeNodeDraining is a node that is being emptied out.
	CodeNodeDraining Code = "NODE_DRAINING"
	// CodeNoRoom is a node with no memory left for another slot.
	CodeNoRoom Code = "NO_ROOM"
	// CodeContextTooLong is a prompt longer than the window allows.
	CodeContextTooLong Code = "CONTEXT_TOO_LONG"
	// CodeQuotaSpent is a tenant that has used up its allowance.
	CodeQuotaSpent Code = "QUOTA_SPENT"
	// CodeBudgetSpent is work that ran out of its time budget.
	CodeBudgetSpent Code = "BUDGET_SPENT"
	// CodeCancelled is work the caller gave up on.
	CodeCancelled Code = "CANCELLED"
	// CodeAlreadyServed is a request that has already been answered.
	CodeAlreadyServed Code = "ALREADY_SERVED"
	// CodeQueueFull is a queue that cannot take another request.
	CodeQueueFull Code = "QUEUE_FULL"
	// CodeServiceBusy is a service that cannot take more work at all.
	CodeServiceBusy Code = "SERVICE_BUSY"
)

// The sentinels the rest of the program matches on.
//
// Each one is a bare value that stands for its code and nothing else.
var (
	BadRequest      = errors.New(string(CodeBadRequest))
	ModelNotFound   = errors.New(string(CodeModelNotFound))
	VersionNotFound = errors.New(string(CodeVersionNotFound))
	NodeNotFound    = errors.New(string(CodeNodeNotFound))
	TenantNotFound  = errors.New(string(CodeTenantNotFound))
	RequestNotFound = errors.New(string(CodeRequestNotFound))
	VersionRetired  = errors.New(string(CodeVersionRetired))
	NodeDraining    = errors.New(string(CodeNodeDraining))
	NoRoom          = errors.New(string(CodeNoRoom))
	ContextTooLong  = errors.New(string(CodeContextTooLong))
	QuotaSpent      = errors.New(string(CodeQuotaSpent))
	BudgetSpent     = errors.New(string(CodeBudgetSpent))
	Cancelled       = errors.New(string(CodeCancelled))
	AlreadyServed   = errors.New(string(CodeAlreadyServed))
	QueueFull       = errors.New(string(CodeQueueFull))
	ServiceBusy     = errors.New(string(CodeServiceBusy))
)

// sentinels maps every code onto the sentinel that names it.
var sentinels = map[Code]error{
	CodeBadRequest:      BadRequest,
	CodeModelNotFound:   ModelNotFound,
	CodeVersionNotFound: VersionNotFound,
	CodeNodeNotFound:    NodeNotFound,
	CodeTenantNotFound:  TenantNotFound,
	CodeRequestNotFound: RequestNotFound,
	CodeVersionRetired:  VersionRetired,
	CodeNodeDraining:    NodeDraining,
	CodeNoRoom:          NoRoom,
	CodeContextTooLong:  ContextTooLong,
	CodeQuotaSpent:      QuotaSpent,
	CodeBudgetSpent:     BudgetSpent,
	CodeCancelled:       Cancelled,
	CodeAlreadyServed:   AlreadyServed,
	CodeQueueFull:       QueueFull,
	CodeServiceBusy:     ServiceBusy,
}

// SentinelFor returns the sentinel that names a code, or nil for a code nobody
// knows.
func SentinelFor(code Code) error {
	return sentinels[code]
}

// Codes returns every code the service raises, in a fixed order.
func Codes() []Code {
	return []Code{
		CodeBadRequest, CodeModelNotFound, CodeVersionNotFound, CodeNodeNotFound,
		CodeTenantNotFound, CodeRequestNotFound, CodeVersionRetired, CodeNodeDraining,
		CodeNoRoom, CodeContextTooLong, CodeQuotaSpent, CodeBudgetSpent,
		CodeCancelled, CodeAlreadyServed, CodeQueueFull, CodeServiceBusy,
	}
}

// Fault is one failure of the inference service.
type Fault struct {
	// Code names what went wrong.
	Code Code
	// Detail is the sentence an operator reads.
	Detail string
	// cause is the failure this one was built on top of, if any.
	cause error
}

// Error implements error.
func (f *Fault) Error() string {
	if f == nil {
		return "<nil fault>"
	}
	if f.cause != nil {
		return fmt.Sprintf("%s: %s: %v", f.Code, f.Detail, f.cause)
	}
	return fmt.Sprintf("%s: %s", f.Code, f.Detail)
}

// Unwrap hands back both of the failure's branches: the sentinel that names its
// code and the failure underneath it.
//
// errors.Is and errors.As walk every branch, so returning both is what keeps the
// code classifiable and the original cause reachable at the same time. Handing
// back only one of them leaves the other unreachable.
func (f *Fault) Unwrap() []error {
	if f == nil {
		return nil
	}
	out := make([]error, 0, 2)
	if kind := sentinels[f.Code]; kind != nil {
		out = append(out, kind)
	}
	if f.cause != nil {
		out = append(out, f.cause)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Cause returns the failure this one was built on top of, or nil.
func (f *Fault) Cause() error {
	if f == nil {
		return nil
	}
	return f.cause
}

// New builds a failure of one code.
func New(code Code, format string, args ...any) error {
	return &Fault{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// Wrap builds a failure of one code on top of another failure, keeping the cause
// reachable.
func Wrap(code Code, cause error, format string, args ...any) error {
	if cause == nil {
		return New(code, format, args...)
	}
	return &Fault{Code: code, Detail: fmt.Sprintf(format, args...), cause: cause}
}

// CodeOf returns the code of the outermost failure of ours, or an empty code when
// err is nil or is not one of ours.
func CodeOf(err error) Code {
	var fault *Fault
	if errors.As(err, &fault) {
		return fault.Code
	}
	return ""
}

// DetailOf returns the sentence of the outermost failure of ours.
func DetailOf(err error) string {
	var fault *Fault
	if errors.As(err, &fault) {
		return fault.Detail
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

// Deepest returns the code of the innermost failure of ours in the chain.
func Deepest(err error) Code {
	code := Code("")
	for {
		fault, ok := err.(*Fault)
		if !ok {
			return code
		}
		code = fault.Code
		if fault.Cause() == nil {
			return code
		}
		err = fault.Cause()
	}
}

// Depth returns how many failures of ours are stacked in the chain.
func Depth(err error) int {
	depth := 0
	for {
		fault, ok := err.(*Fault)
		if !ok {
			return depth
		}
		depth++
		if fault.Cause() == nil {
			return depth
		}
		err = fault.Cause()
	}
}

// Missing reports whether err says something was not there.
func Missing(err error) bool {
	return errors.Is(err, ModelNotFound) ||
		errors.Is(err, VersionNotFound) ||
		errors.Is(err, NodeNotFound) ||
		errors.Is(err, TenantNotFound) ||
		errors.Is(err, RequestNotFound)
}

// Retryable reports whether err is worth another go later on.
func Retryable(err error) bool {
	return errors.Is(err, ServiceBusy) ||
		errors.Is(err, QueueFull) ||
		errors.Is(err, NoRoom) ||
		errors.Is(err, BudgetSpent)
}
