package proxy

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/route"
	"github.com/kacperkwapisz/mainspring/internal/store"
	"github.com/kacperkwapisz/mainspring/internal/sub"
)

func TestResetsAreReadOnScheduleAndBackOffAfter429(t *testing.T) {
	usagePause = 0
	const p domain.ProviderID = "resets-poll-test"
	var reads atomic.Int32
	refuse := false
	sub.RegisterResets(p, sub.ResetAPI{Read: func(_ context.Context, c domain.Credential) (domain.Resets, error) {
		reads.Add(1)
		if refuse {
			return domain.Resets{}, &sub.RateLimited{Provider: "Test"}
		}
		return domain.Resets{Grants: []domain.Reset{{ID: "g", Label: "Full reset", Left: 1, Usable: true}}}, nil
	}})
	hub, d := testHub(t, nil)
	defer d.Close()
	defer resetsBackoff.Delete("poll-a")
	for _, id := range []string{"poll-a", "poll-b"} {
		if _, err := hub.Vault.Save(store.SaveCredential{ID: id, Provider: p, Label: id, Tokens: domain.CredentialTokens{AccessToken: "t"}}); err != nil {
			t.Fatal(err)
		}
	}
	hub.Router.MarkSignIn("poll-b", "rejected")
	if n := PollResets(context.Background(), hub, time.Hour); n != 1 {
		t.Fatalf("read %d accounts, want only the signed-in one", n)
	}
	st := hub.Router.Get("poll-a")
	if st.Resets == nil || st.Resets.Left() != 1 || st.Resets.CheckedAt == 0 {
		t.Fatalf("resets not recorded: %+v", st.Resets)
	}
	if n := PollResets(context.Background(), hub, time.Hour); n != 0 {
		t.Fatalf("fresh resets read again: %d", n)
	}
	refuse = true
	if n := PollResets(context.Background(), hub, -time.Second); n != 1 {
		t.Fatalf("stale resets not read: %d", n)
	}
	before := reads.Load()
	if _, err := CheckResets(context.Background(), hub, mustCred(t, hub, "poll-a")); err == nil {
		t.Fatal("read again during the backoff")
	}
	if reads.Load() != before {
		t.Fatal("the provider was asked during the backoff")
	}
	if st := hub.Router.Get("poll-a"); st.Resets == nil || st.Resets.Left() != 1 {
		t.Fatalf("a refused read lost what was known: %+v", st.Resets)
	}
}

func TestUsageCountDecidesWhetherResetsNeedReading(t *testing.T) {
	const p domain.ProviderID = "resets-count-test"
	read := make(chan struct{}, 4)
	sub.RegisterResets(p, sub.ResetAPI{Read: func(_ context.Context, c domain.Credential) (domain.Resets, error) {
		read <- struct{}{}
		return domain.Resets{Grants: []domain.Reset{{Label: "Reset", Left: 2, Usable: true}}}, nil
	}})
	hub, d := testHub(t, nil)
	defer d.Close()
	cred := domain.Credential{ID: "count-a", Provider: p, Label: "count-a"}
	zero := 0
	noteResetsCount(hub, cred, &zero)
	if st := hub.Router.Get("count-a"); st.Resets == nil || st.Resets.Left() != 0 {
		t.Fatalf("a zero count should record none without reading: %+v", st.Resets)
	}
	two := 2
	noteResetsCount(hub, cred, &two)
	select {
	case <-read:
	case <-time.After(2 * time.Second):
		t.Fatal("a new count didn't read the list")
	}
	deadline := time.Now().Add(2 * time.Second)
	for hub.Router.Get("count-a").Resets.Left() != 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	noteResetsCount(hub, cred, &two)
	select {
	case <-read:
		t.Fatal("the same count read the list again")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestUseResetClearsTheCooldownAndRereads(t *testing.T) {
	const p domain.ProviderID = "resets-use-test"
	left := 1
	var gotRequest string
	answer := error(nil)
	sub.RegisterResets(p, sub.ResetAPI{
		Read: func(_ context.Context, c domain.Credential) (domain.Resets, error) {
			return domain.Resets{Grants: []domain.Reset{{ID: "full", Label: "Full reset", Left: left, Usable: left > 0}}}, nil
		},
		Use: func(_ context.Context, c domain.Credential, resetID, requestID string) (sub.Used, error) {
			gotRequest = requestID
			if answer != nil {
				return sub.Used{}, answer
			}
			left--
			return sub.Used{Cleared: []string{"5 hours"}}, nil
		},
	})
	hub, d := testHub(t, nil)
	defer d.Close()
	if _, err := hub.Vault.Save(store.SaveCredential{ID: "use-a", Provider: p, Label: "Work", Tokens: domain.CredentialTokens{AccessToken: "t"}}); err != nil {
		t.Fatal(err)
	}
	cred := mustCred(t, hub, "use-a")
	if _, err := CheckResets(context.Background(), hub, cred); err != nil {
		t.Fatal(err)
	}
	used, until := 100.0, time.Now().Add(time.Hour).UnixMilli()
	hub.Router.ObserveWindows("use-a", "headers", []route.Window{
		{ID: "w", Label: "5 hours", UsedPercent: &used, ResetsAt: &until, Rejected: true},
		{ID: "x", Label: "7 days", UsedPercent: &used, ResetsAt: &until},
	})
	hub.Router.RateLimited("use-a", route.Limit{Until: until, Label: "5 hours", Account: true})
	if hub.Router.Get("use-a").Usable(time.Now().UnixMilli()) {
		t.Fatal("setup: the account should be out")
	}

	var refused *sub.UseError
	if _, err := UseReset(context.Background(), hub, cred, "full", "bad id!"); !errors.As(err, &refused) || refused.Code != "bad_request" || gotRequest != "" {
		t.Fatalf("a malformed request id was sent or replaced: %v %q", err, gotRequest)
	}
	got, err := UseReset(context.Background(), hub, cred, "full", "req_first_attempt")
	if err != nil || len(got.Cleared) != 1 || gotRequest != "req_first_attempt" {
		t.Fatalf("%+v %v %q", got, err, gotRequest)
	}
	st := hub.Router.Get("use-a")
	if st.CoolUntil != 0 || st.Resets.Left() != 0 {
		t.Fatalf("after spending: cool %d, resets %+v", st.CoolUntil, st.Resets)
	}
	for _, w := range st.Windows {
		if refilled := w.Label == "5 hours"; refilled == w.Spent(time.Now().UnixMilli()) {
			t.Fatalf("window %s spent=%v after a reset that cleared 5 hours", w.Label, w.Spent(time.Now().UnixMilli()))
		}
	}
	events, _ := hub.Activity.Since(0, 10)
	if len(events) == 0 || events[0].Kind != store.ActivityResetUsed || events[0].Data["reset"] != "Full reset" {
		t.Fatalf("activity %+v", events)
	}

	answer = errors.New("connection reset")
	left = 1
	hub.Router.SetResets("use-a", domain.Resets{Grants: []domain.Reset{{ID: "full", Label: "Full reset", Left: 1}}, CheckedAt: 1})
	if _, err := UseReset(context.Background(), hub, cred, "full", "req_same_attempt"); err == nil || gotRequest != "req_same_attempt" {
		t.Fatalf("err %v, request %q", err, gotRequest)
	}
	if st := hub.Router.Get("use-a"); st.Resets.CheckedAt != 1 {
		t.Fatal("an unanswered spend rewrote the list")
	}
}

func TestUseResetRefusesASecondSpendWhileOneIsUnderWay(t *testing.T) {
	const p domain.ProviderID = "resets-busy-test"
	release, started := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	sub.RegisterResets(p, sub.ResetAPI{
		Read: func(context.Context, domain.Credential) (domain.Resets, error) { return domain.Resets{}, nil },
		Use: func(context.Context, domain.Credential, string, string) (sub.Used, error) {
			if calls.Add(1) == 1 {
				close(started)
				<-release
			}
			return sub.Used{}, nil
		},
	})
	hub, d := testHub(t, nil)
	defer d.Close()
	cred := domain.Credential{ID: "busy-a", Provider: p, Label: "a"}
	done := make(chan error, 1)
	go func() { _, err := UseReset(context.Background(), hub, cred, "", "req_attempt_one"); done <- err }()
	<-started
	var refused *sub.UseError
	if _, err := UseReset(context.Background(), hub, cred, "", "req_attempt_two"); !errors.As(err, &refused) || refused.Code != "busy" {
		t.Fatalf("second spend: %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("the provider was asked %d times", calls.Load())
	}
}

func TestUseResetKeepsTheCooldownWhenTheLimitThatRanOutIsntRefilled(t *testing.T) {
	const p domain.ProviderID = "resets-fit-test"
	sub.RegisterResets(p, sub.ResetAPI{
		Read: func(context.Context, domain.Credential) (domain.Resets, error) { return domain.Resets{}, nil },
		Use: func(context.Context, domain.Credential, string, string) (sub.Used, error) {
			return sub.Used{Cleared: []string{"5 hours"}}, nil
		},
	})
	hub, d := testHub(t, nil)
	defer d.Close()
	used, until := 100.0, time.Now().Add(48*time.Hour).UnixMilli()
	hub.Router.ObserveWindows("fit-a", "headers", []route.Window{
		{ID: "w5", Label: "5 hours", UsedPercent: &used, ResetsAt: &until},
		{ID: "w7", Label: "7 days", UsedPercent: &used, ResetsAt: &until, Rejected: true},
	})
	hub.Router.RateLimited("fit-a", route.Limit{Until: until, Label: "7 days", Account: true})
	if _, err := UseReset(context.Background(), hub, domain.Credential{ID: "fit-a", Provider: p}, "", "req_fit_attempt"); err != nil {
		t.Fatal(err)
	}
	st := hub.Router.Get("fit-a")
	if st.CoolUntil == 0 || st.Usable(time.Now().UnixMilli()) {
		t.Fatalf("a 5-hour reset ended a 7-day rest: %+v", st)
	}
}

func TestManagementSpendIsRecordedLikeAPanelOne(t *testing.T) {
	const p domain.ProviderID = "resets-mgmt-test"
	sub.RegisterResets(p, sub.ResetAPI{
		Read: func(context.Context, domain.Credential) (domain.Resets, error) { return domain.Resets{}, nil },
		Verdict: func(answer any) (sub.Used, error) {
			if sub.AsStr(sub.AsMap(answer)["code"]) == "reset" {
				return sub.Used{}, nil
			}
			return sub.Used{}, &sub.UseError{Code: "no_reset", Message: "none left"}
		},
	})
	hub, d := testHub(t, nil)
	defer d.Close()
	until := time.Now().Add(time.Hour).UnixMilli()
	hub.Router.RateLimited("mgmt-a", route.Limit{Until: until, Label: "5 hours", Account: true})
	cred := domain.Credential{ID: "mgmt-a", Provider: p, Label: "Work"}
	NoteManagementSpend(hub, cred, []byte(`{"code":"no_credit"}`))
	time.Sleep(50 * time.Millisecond)
	if hub.Router.Get("mgmt-a").CoolUntil == 0 {
		t.Fatal("a refused spend ended the rest")
	}
	NoteManagementSpend(hub, cred, []byte(`{"code":"reset"}`))
	deadline := time.Now().Add(2 * time.Second)
	for hub.Router.Get("mgmt-a").CoolUntil != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if hub.Router.Get("mgmt-a").CoolUntil != 0 {
		t.Fatal("a spend through the management API didn't end the rest")
	}
	if ev, ok := hub.Activity.LatestFor(store.ActivityResetUsed, "mgmt-a", 60_000); !ok || ev.Data["account"] != "Work" {
		t.Fatalf("activity %+v %v", ev, ok)
	}
}

func mustCred(t *testing.T, hub *Hub, id string) domain.Credential {
	t.Helper()
	c, err := hub.Vault.Get(id)
	if err != nil || c == nil {
		t.Fatalf("credential %s: %v", id, err)
	}
	return *c
}
