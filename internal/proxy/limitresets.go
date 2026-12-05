package proxy

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/store"
	"github.com/kacperkwapisz/mainspring/internal/sub"
)

// Resets (the ones an account holds to refill its limits early) are read
// separately from limits: Anthropic answers its resets read only a few times
// per account before refusing for a while, and they change rarely. Mainspring
// reads them every few hours, when the Codex usage read shows a different
// count, when you check an account, and after spending one.

// ResetsMaxAge is how old an account's resets may get before Mainspring reads
// them again.
const ResetsMaxAge = 6 * time.Hour

// ResetsFresh is how recent a read must be for Check now to skip reading
// resets again.
const ResetsFresh = 10 * time.Minute

// minResetsBackoff is how long a refused resets read waits at least. Anthropic
// keeps refusing for over ten minutes without saying how long.
const minResetsBackoff = 30 * time.Minute

var (
	// resetsBackoff holds, per account, when its resets may be read again
	// after the provider answered 429.
	resetsBackoff sync.Map // credential id -> unix ms
	// resetsReading holds a channel per account whose resets are being read,
	// closed when the read ends, so overlapping reads become one.
	resetsReading sync.Map // credential id -> chan struct{}
	// spending holds the accounts with a spend under way.
	spending sync.Map // credential id -> struct{}
)

// HasResets reports whether the provider's accounts can hold resets.
func HasResets(p domain.ProviderID) bool {
	_, ok := sub.ResetsFor(p)
	return ok
}

// CheckResets reads the resets an account holds and records them. While a
// read of the same account is under way it waits for that one instead.
func CheckResets(ctx context.Context, hub *Hub, cred domain.Credential) (domain.Resets, error) {
	api, ok := sub.ResetsFor(cred.Provider)
	if !ok {
		return domain.Resets{}, errors.New("this provider has no resets")
	}
	done := make(chan struct{})
	if running, busy := resetsReading.LoadOrStore(cred.ID, done); busy {
		select {
		case <-running.(chan struct{}):
		case <-ctx.Done():
			return domain.Resets{}, ctx.Err()
		}
		if st := hub.Router.Get(cred.ID); st.Resets != nil {
			return *st.Resets, nil
		}
		return domain.Resets{}, errors.New("the resets read failed")
	}
	defer func() {
		resetsReading.Delete(cred.ID)
		close(done)
	}()
	if until, ok := resetsBackoff.Load(cred.ID); ok && until.(int64) > time.Now().UnixMilli() {
		return domain.Resets{}, &sub.RateLimited{Provider: providerWho(cred.Provider), RetryAfter: time.Until(time.UnixMilli(until.(int64)))}
	}
	cred = freshCredential(ctx, hub, cred)
	r, err := api.Read(ctx, cred)
	if err != nil {
		var rl *sub.RateLimited
		if errors.As(err, &rl) {
			wait := rl.RetryAfter
			if wait < minResetsBackoff {
				wait = minResetsBackoff
			}
			resetsBackoff.Store(cred.ID, time.Now().Add(wait).UnixMilli())
		}
		return domain.Resets{}, err
	}
	resetsBackoff.Delete(cred.ID)
	if r.Grants == nil {
		r.Grants = []domain.Reset{}
	}
	r.CheckedAt = time.Now().UnixMilli()
	hub.Router.SetResets(cred.ID, r)
	return r, nil
}

// ResetsStale reports whether an account's resets were read longer ago than age.
func ResetsStale(hub *Hub, id string, age time.Duration) bool {
	st := hub.Router.Get(id)
	return st.Resets == nil || time.Now().UnixMilli()-st.Resets.CheckedAt > age.Milliseconds()
}

// PollResets reads resets for every account whose resets are older than maxAge.
func PollResets(ctx context.Context, hub *Hub, maxAge time.Duration) int {
	if hub == nil || hub.Vault == nil || hub.Router == nil {
		return 0
	}
	creds, err := hub.Vault.List()
	if err != nil {
		return 0
	}
	n := 0
	for _, cred := range creds {
		if !resetsDue(hub, cred, maxAge) {
			continue
		}
		if n > 0 {
			select {
			case <-ctx.Done():
				return n
			case <-time.After(usagePause):
			}
		}
		c, cancel := context.WithTimeout(ctx, sub.CredentialTimeout)
		_, _ = CheckResets(c, hub, cred)
		cancel()
		n++
	}
	return n
}

func resetsDue(hub *Hub, cred domain.Credential, maxAge time.Duration) bool {
	if !HasResets(cred.Provider) || nearExpiry(cred) {
		return false
	}
	if hub.Router.Get(cred.ID).NeedsSignIn {
		return false
	}
	if until, ok := resetsBackoff.Load(cred.ID); ok && until.(int64) > time.Now().UnixMilli() {
		return false
	}
	return ResetsStale(hub, cred.ID, maxAge)
}

// noteResetsCount acts on the count a usage read reported: none left needs no
// read, and a different count means the list changed.
func noteResetsCount(hub *Hub, cred domain.Credential, left *int) {
	if left == nil || !HasResets(cred.Provider) {
		return
	}
	st := hub.Router.Get(cred.ID)
	if st.Resets != nil && st.Resets.Left() == *left {
		return
	}
	if *left <= 0 {
		hub.Router.SetResets(cred.ID, domain.Resets{Grants: []domain.Reset{}, CheckedAt: time.Now().UnixMilli()})
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), sub.CredentialTimeout)
		defer cancel()
		_, _ = CheckResets(ctx, hub, cred)
	}()
}

// UseReset spends one of an account's resets. requestID identifies the
// attempt: the provider spends nothing more when it sees the same one again.
// It refuses while another spend on the account is under way.
func UseReset(ctx context.Context, hub *Hub, cred domain.Credential, resetID, requestID string) (sub.Used, error) {
	api, ok := sub.ResetsFor(cred.Provider)
	if !ok {
		return sub.Used{}, &sub.UseError{Code: "bad_request", Message: "This provider's accounts don't hold resets"}
	}
	if !sub.ValidRequestID(requestID) {
		return sub.Used{}, &sub.UseError{Code: "bad_request", Message: "The request id must be 8 to 64 letters, digits, - or _"}
	}
	if _, busy := spending.LoadOrStore(cred.ID, struct{}{}); busy {
		return sub.Used{}, &sub.UseError{Code: "busy", Message: "A reset is already being used on this account. Wait for it to finish"}
	}
	defer spending.Delete(cred.ID)
	label := resetLabel(hub, cred.ID, resetID)
	cred = freshCredential(ctx, hub, cred)
	used, err := api.Use(ctx, cred, resetID, requestID)
	settleSpend(ctx, hub, cred, label, used, err)
	return used, err
}

// NoteManagementSpend acts on a spend sent through the management API, given
// the provider's answer, as if it had been made from the panel.
func NoteManagementSpend(hub *Hub, cred domain.Credential, answer []byte) {
	api, ok := sub.ResetsFor(cred.Provider)
	if !ok || api.Verdict == nil {
		return
	}
	var v any
	_ = json.Unmarshal(answer, &v)
	used, err := api.Verdict(v)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*sub.CredentialTimeout)
		defer cancel()
		settleSpend(ctx, hub, cred, "reset", used, err)
	}()
}

// settleSpend records what a spend did. When the provider spent the reset,
// the account's refilled windows and cooldown follow, and its limits are read
// again. When it refused, the resets are read again, since they may have
// changed. Without an answer nothing changes until the next read.
func settleSpend(ctx context.Context, hub *Hub, cred domain.Credential, label string, used sub.Used, err error) {
	var refused *sub.UseError
	switch {
	case err == nil:
		hub.Router.Refill(cred.ID, used.Cleared)
		if _, recent := hub.Activity.LatestFor(store.ActivityResetUsed, cred.ID, 15*60_000); !used.Replayed || !recent {
			hub.Activity.Add(store.ActivityResetUsed, string(cred.Provider), cred.ID, map[string]any{"account": cred.Label, "reset": label, "cleared": used.Cleared})
		}
		c, cancel := context.WithTimeout(ctx, sub.CredentialTimeout)
		CheckUsage(c, hub, cred)
		cancel()
	case errors.As(err, &refused):
		if refused.Code == "bad_request" || refused.Code == "busy" {
			return
		}
		if refused.Code == "no_reset" {
			// "Already used" may be this attempt's own earlier request.
			c, cancel := context.WithTimeout(ctx, sub.CredentialTimeout)
			CheckUsage(c, hub, cred)
			cancel()
		}
	default:
		return
	}
	c, cancel := context.WithTimeout(ctx, sub.CredentialTimeout)
	_, _ = CheckResets(c, hub, cred)
	cancel()
}

func resetLabel(hub *Hub, credID, resetID string) string {
	if st := hub.Router.Get(credID); st.Resets != nil {
		for _, g := range st.Resets.Grants {
			if g.ID == resetID {
				return g.Label
			}
		}
	}
	return "reset"
}

// NewRequestID makes a request id for spending a reset: a random UUID.
func NewRequestID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func freshCredential(ctx context.Context, hub *Hub, cred domain.Credential) domain.Credential {
	if !nearExpiry(cred) {
		return cred
	}
	if ex := hub.Executors[cred.Provider]; ex != nil {
		if refreshed, err := hub.Vault.Refresh(ctx, cred, ex.Refresh); err == nil {
			return refreshed
		}
	}
	return cred
}

func providerWho(p domain.ProviderID) string {
	switch p {
	case domain.ProviderClaude:
		return "Anthropic"
	case domain.ProviderCodex:
		return "OpenAI"
	}
	return string(p)
}
