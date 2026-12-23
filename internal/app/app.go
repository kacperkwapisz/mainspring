package app

import (
	"context"
	"github.com/kacperkwapisz/mainspring/internal/live"
	"github.com/kacperkwapisz/mainspring/internal/status"
	"github.com/kacperkwapisz/mainspring/internal/tailnet"
	"github.com/kacperkwapisz/mainspring/internal/update"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/auth"
	"github.com/kacperkwapisz/mainspring/internal/db"
	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/env"
	"github.com/kacperkwapisz/mainspring/internal/httpx"
	"github.com/kacperkwapisz/mainspring/internal/oauth"
	"github.com/kacperkwapisz/mainspring/internal/provider"
	claudeexec "github.com/kacperkwapisz/mainspring/internal/provider/claude"
	codexexec "github.com/kacperkwapisz/mainspring/internal/provider/codex"
	cursorexec "github.com/kacperkwapisz/mainspring/internal/provider/cursor"
	googleexec "github.com/kacperkwapisz/mainspring/internal/provider/google"
	grokexec "github.com/kacperkwapisz/mainspring/internal/provider/grok"
	openaiexec "github.com/kacperkwapisz/mainspring/internal/provider/openai"
	opencodeexec "github.com/kacperkwapisz/mainspring/internal/provider/opencode"
	"github.com/kacperkwapisz/mainspring/internal/proxy"
	"github.com/kacperkwapisz/mainspring/internal/route"
	"github.com/kacperkwapisz/mainspring/internal/store"
)

type Booted struct {
	Handler http.Handler
	Env     *env.Env
	Hub     *proxy.Hub
	// Gate decides who may use the panel and its JSON API.
	Gate Gate
	// Auth is the panel sign-in service behind Gate.
	Auth *auth.Service
	DB   *db.DB
	// Tailnet runs Mainspring's own Tailscale device; nil with an in-memory database.
	Tailnet *tailnet.Manager
}

func Create(source map[string]string) (*Booted, error) {
	e, err := env.Load(source)
	if err != nil {
		return nil, err
	}
	d, err := db.Open(e.DatabasePath)
	if err != nil {
		return nil, err
	}
	vault := store.NewVault(d, e.JWTKey)
	keys := store.NewKeyStore(d)
	usage := store.NewUsageStore(d)
	prices, err := store.NewPriceStore(d)
	if err != nil {
		d.Close()
		return nil, err
	}
	settings := store.NewSettingsStore(d)
	router, err := route.New(d)
	if err != nil {
		d.Close()
		return nil, err
	}
	applyRoutingSettings(router, settings)
	activity := store.NewActivityStore(d)
	authSvc := auth.New(e, store.NewWebAuthnStore(d), settings)
	bus := live.New()
	vault.Live, keys.Live, usage.Live, settings.Live, router.Live, activity.Live = bus, bus, bus, bus, bus, bus
	httpx.SetLogHook(func() { bus.Publish(live.Log) })
	hub := &proxy.Hub{
		Env:      e,
		Vault:    vault,
		Keys:     keys,
		Usage:    usage,
		Prices:   prices,
		Settings: settings,
		Router:   router,
		Activity: activity,
		Live:     bus,
		Updates:  update.NewChecker(Version, e.Install),
		Status:   status.NewWatcher(),
		Images:   store.NewImageStore(imageDir(e.DatabasePath)),
		Executors: map[domain.ProviderID]provider.Executor{
			domain.ProviderClaude:   claudeexec.Executor{ClientID: e.ClaudeClientID},
			domain.ProviderCodex:    codexexec.Executor{ClientID: e.CodexClientID},
			domain.ProviderGrok:     grokexec.Executor{ClientID: e.GrokClientID},
			domain.ProviderCursor:   &cursorexec.Executor{},
			domain.ProviderOpenAI:   openaiexec.NewExecutor(),
			domain.ProviderOpenCode: opencodeexec.NewExecutor(),
			domain.ProviderGoogle:   googleexec.NewExecutor(),
		},
	}
	httpx.SetLogLevel(string(e.LogLevel))
	if v, ok := settings.Get(proxy.SettingLogTrace); ok {
		httpx.SetTraceMode(v)
	}
	logins := oauth.Logins(e)
	mux := httpx.NewMux()
	registerHealth(mux)
	registerOpenAI(mux, hub)
	registerAnthropic(mux, hub)
	registerResponses(mux, hub)
	registerResponsesWS(mux, hub)
	registerImages(mux, hub)
	registerAuth(mux, authSvc)
	registerPanel(mux)
	registerDocs(mux)
	registerAPI(mux, hub, authSvc)
	registerLoginAPI(mux, hub, authSvc, logins)
	registerUpdatesAPI(mux, hub, authSvc)
	registerMCP(mux, hub, authSvc)
	registerImageLinks(mux, hub)
	registerPoolAPI(mux, hub)
	// An in-memory database (the demo, tests) gets a scripted device: a real
	// one needs a folder to keep its keys in.
	tn := tailnet.NewDemoManager(nil)
	if e.DatabasePath != "" && e.DatabasePath != ":memory:" {
		tn = tailnet.NewManager(filepath.Join(filepath.Dir(e.DatabasePath), "tailscale"), nil)
		tn.Logf = httpx.Logf
	}
	tn.OnChange = publishTailnet(hub)
	registerTailnetAPI(mux, hub, authSvc, authSvc, tn)
	registerManagement(mux, hub)
	handler := httpx.Guard(mux)
	// Requests over the tailnet always need Mainspring's own sign-in.
	tn.Handler = auth.Strict(handler)
	startTailnet(hub, tn)
	return &Booted{Handler: handler, Env: e, Hub: hub, Gate: authSvc, Auth: authSvc, DB: d, Tailnet: tn}, nil
}

// imageDir is where generate_image keeps pictures: next to the database, or
// nowhere (in memory) when the database is in memory.
func imageDir(dbPath string) string {
	if dbPath == "" || dbPath == ":memory:" {
		return ""
	}
	return filepath.Join(filepath.Dir(dbPath), "images")
}

// Settings keys owned by the routing engine.
const (
	SettingAffinityTTL = "routing.affinityMinutes"
	SettingStaleAfter  = "routing.staleMinutes"
)

func applyRoutingSettings(r *route.Engine, settings *store.SettingsStore) {
	if v, ok := settings.Get(SettingAffinityTTL); ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			r.SetAffinityTTL(time.Duration(n) * time.Minute)
		}
	}
}

// WatchStatus follows providers' status pages for the providers in the pool,
// tells open panels when incidents open, change or close, and logs them.
func WatchStatus(ctx context.Context, hub *proxy.Hub) {
	hub.Status.OnChange = func(opened, resolved []status.Incident) {
		for _, in := range opened {
			httpx.Logf("status: %s reports an incident: %s (%s)", in.Company, in.Name, in.URL)
		}
		for _, in := range resolved {
			httpx.Logf("status: %s resolved: %s", in.Company, in.Name)
		}
		hub.Live.Publish(live.Pool)
	}
	inPool := func(p domain.ProviderID) bool {
		creds, _ := hub.Vault.List()
		for _, c := range creds {
			if c.Provider == p {
				return true
			}
		}
		return false
	}
	t := time.NewTicker(status.Every)
	defer t.Stop()
	for {
		hub.Status.Check(ctx, inPool)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
