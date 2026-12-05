package domain

// A reset is something an account holds that refills its limits early: Codex
// calls them rate-limit reset credits, Claude limit resets. Providers grant
// them and they expire. Spending one is the operator's choice.

// Reset is one kind of reset an account holds.
type Reset struct {
	// ID names the reset when spending it. Empty lets the provider pick.
	ID        string   `json:"id,omitempty"`
	Label     string   `json:"label"`
	Left      int      `json:"left"`
	ExpiresAt *int64   `json:"expires_at,omitempty"` // when the first one expires, unix ms
	Clears    []string `json:"clears,omitempty"`     // labels of the limits it refills, when the provider says
	Usable    bool     `json:"usable"`
	Blocked   string   `json:"blocked,omitempty"` // why it can't be used now
}

// Resets is what an account holds, as last read.
type Resets struct {
	Grants    []Reset `json:"grants"`
	CheckedAt int64   `json:"checked_at,omitempty"` // unix ms
}

// Left counts the resets across every kind.
func (r Resets) Left() int {
	n := 0
	for _, g := range r.Grants {
		n += g.Left
	}
	return n
}

// FirstExpiry is when the first reset expires, or 0 when none says.
func (r Resets) FirstExpiry() int64 {
	var first int64
	for _, g := range r.Grants {
		if g.Left > 0 && g.ExpiresAt != nil && (first == 0 || *g.ExpiresAt < first) {
			first = *g.ExpiresAt
		}
	}
	return first
}
