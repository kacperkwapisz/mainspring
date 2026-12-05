package app

import (
	"context"
	"sync"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/route"
	"github.com/kacperkwapisz/mainspring/internal/sub"
)

// demoResets stands in for the providers' reset endpoints in `mainspring demo`,
// whose credentials don't work upstream, so resets can be read and spent.
type demoResets struct {
	mu   sync.Mutex
	held map[string][]domain.Reset // credential id -> what it holds
}

func seedDemoResets(r *route.Engine, held map[string][]domain.Reset) {
	d := &demoResets{held: held}
	api := sub.ResetAPI{Read: d.read, Use: d.use}
	sub.RegisterResets(domain.ProviderClaude, api)
	sub.RegisterResets(domain.ProviderCodex, api)
	now := time.Now().UnixMilli()
	for id, grants := range held {
		r.SetResets(id, domain.Resets{Grants: append([]domain.Reset(nil), grants...), CheckedAt: now})
	}
}

func (d *demoResets) read(_ context.Context, c domain.Credential) (domain.Resets, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return domain.Resets{Grants: append([]domain.Reset{}, d.held[c.ID]...)}, nil
}

func (d *demoResets) use(_ context.Context, c domain.Credential, resetID, _ string) (sub.Used, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	grants := d.held[c.ID]
	for i, g := range grants {
		if g.ID != resetID || g.Left < 1 {
			continue
		}
		if !g.Usable {
			return sub.Used{}, &sub.UseError{Code: "not_now", Message: g.Blocked}
		}
		grants[i].Left--
		kept := grants[:0]
		for _, k := range grants {
			if k.Left > 0 {
				kept = append(kept, k)
			}
		}
		d.held[c.ID] = kept
		return sub.Used{Cleared: g.Clears}, nil
	}
	return sub.Used{}, &sub.UseError{Code: "no_reset", Message: "It has no resets left"}
}
