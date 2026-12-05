package sub

import (
	"context"
	"regexp"

	"github.com/kacperkwapisz/mainspring/internal/domain"
)

// Used is the provider's answer to spending a reset.
type Used struct {
	Cleared []string // labels of the limits it refilled, when the provider says
	// Replayed is set when the provider says this request already spent the
	// reset: a retry of an attempt whose answer was lost.
	Replayed bool
}

// UseError is the provider refusing to spend a reset, or Mainspring refusing
// to ask, worded for the panel. Nothing was spent.
type UseError struct {
	Code    string // bad_request, busy, no_reset, nothing_to_reset, not_now, ineligible, unavailable
	Message string
}

func (e *UseError) Error() string { return e.Message }

// NotSentError is a spend that failed before anything reached the provider.
type NotSentError struct{ Err error }

func (e *NotSentError) Error() string { return e.Err.Error() }
func (e *NotSentError) Unwrap() error { return e.Err }

// Any other error from Use means Mainspring doesn't know whether the reset
// was spent: the request may have landed and its answer been lost.

// ResetAPI reads and spends one provider's resets.
type ResetAPI struct {
	Read func(ctx context.Context, cred domain.Credential) (domain.Resets, error)
	// Use spends one reset. requestID makes a retry of the same attempt spend
	// nothing more.
	Use func(ctx context.Context, cred domain.Credential, resetID, requestID string) (Used, error)
	// Verdict reads the provider's answer to a spend sent some other way
	// (the management API), so Mainspring can act on it.
	Verdict func(answer any) (Used, error)
}

var resetAPIs = map[domain.ProviderID]ResetAPI{}

// RegisterResets is called from init functions, before any request.
func RegisterResets(id domain.ProviderID, api ResetAPI) { resetAPIs[id] = api }

// ResetsFor returns the provider's reset API, if it has one.
func ResetsFor(id domain.ProviderID) (ResetAPI, bool) {
	api, ok := resetAPIs[id]
	return api, ok
}

var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// ValidRequestID reports whether id is safe to send as a spend's request id.
func ValidRequestID(id string) bool { return requestIDPattern.MatchString(id) }
