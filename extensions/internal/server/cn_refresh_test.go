package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"workbuddy2api/internal/auth"
	"workbuddy2api/internal/pool"
)

func TestCNModelsReauthorizationRetriesFailureAndRetainsSuccess(t *testing.T) {
	a := &auth.Auth{UID: "demo", AccessToken: "old", ExpiresAt: 9999999999, FilePath: filepath.Join(t.TempDir(), "workbuddy-demo.json")}
	p := testPoolWith(a)
	defer p.Close()
	up := newFakeUpstream(t, func(header string) (int, string, bool) {
		if header == "Bearer old" {
			return 401, "denied", false
		}
		if header == "Bearer newer" {
			return 200, `{"code":0,"data":{"models":[{"id":"second"}],"agents":[{"name":"cli","models":["second"]}]}}`, false
		}
		return 200, `{"code":0,"data":{"models":[{"id":"first"}],"agents":[{"name":"cli","models":["first"]}]}}`, false
	})
	h := NewHandler(Config{Pool: p, Upstream: up})
	if got := h.fetchDynamicModels(); len(got) != 0 {
		t.Fatal("expected unavailable catalog")
	}
	for _, tc := range []struct{ token, id string }{{"new", "first"}, {"newer", "first"}} {
		if err := p.Install(&auth.Auth{UID: "demo", AccessToken: tc.token, ExpiresAt: 9999999999}); err != nil {
			t.Fatal(err)
		}
		if got := h.fetchDynamicModels(); len(got) != 1 || got[0].ID != tc.id {
			t.Fatalf("stale models after reauthorization: %v", got)
		}
	}
	up.HTTP = newFakeUpstream(t, func(string) (int, string, bool) { t.Fatal("repeated catalog fetch"); return 503, "", false }).HTTP
	for i := 0; i < 2; i++ {
		if got := h.fetchDynamicModels(); len(got) != 1 || got[0].ID != "first" {
			t.Fatal("lost last good catalog")
		}
	}
}

func TestCNModelsPersistOnlyCatalogAndRespectRemoval(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state.json")
	creds := filepath.Join(dir, "workbuddy-test.json")
	calls := 0
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		calls++
		return 200, `{"code":0,"data":{"models":[{"id":"demo","maxInputTokens":8000,"supportsImages":true}]}}`, false
	})
	for i, tenant := range []string{"tenant-private", "tenant-private", "other", "other"} {
		p := pool.New(state)
		a := &auth.Auth{UID: "uid-private", EnterpriseID: tenant, Domain: "www.codebuddy.cn", AccessToken: "secret-token", ExpiresAt: 9999999999, FilePath: creds}
		if err := a.SaveAtomic(); err != nil {
			t.Fatal(err)
		}
		p.SyncToDir([]*auth.Auth{a})
		h := NewHandler(Config{Pool: p, Upstream: up})
		rows := h.fetchDynamicModels()
		if len(rows) != 1 || rows[0].ID != "demo" || rows[0].ContextWindow != 8000 || !rows[0].SupportsImages || calls != []int{1, 1, 2, 3}[i] {
			t.Fatalf("step=%d calls=%d models=%v", i, calls, rows)
		}
		if i == 0 {
			files, _ := filepath.Glob(filepath.Join(dir, "cn-models", "*.json"))
			if len(files) != 1 {
				t.Fatal("missing persistent catalog")
			}
			b, err := os.ReadFile(files[0])
			if err != nil || strings.Contains(string(b), "private") || strings.Contains(string(b), "secret-token") || strings.Contains(files[0], "uid-private") {
				t.Fatal("unsafe cache")
			}
		}
		if i == 2 {
			if err := p.Remove(dir, a.UID, "cn"); err != nil {
				t.Fatal(err)
			}
		}
		p.Close()
	}
}

func TestCNModelsDiscardLateResultAfterInstall(t *testing.T) {
	a := &auth.Auth{UID: "demo", AccessToken: "old", ExpiresAt: 9999999999, FilePath: filepath.Join(t.TempDir(), "workbuddy-demo.json")}
	p := testPoolWith(a)
	defer p.Close()
	started, release := make(chan struct{}), make(chan struct{})
	up := newFakeUpstream(t, func(header string) (int, string, bool) {
		if header == "Bearer old" {
			close(started)
			<-release
			return 200, `{"code":0,"data":{"models":[{"id":"stale"}]}}`, false
		}
		return 200, `{"code":0,"data":{"models":[{"id":"current"}]}}`, false
	})
	h := NewHandler(Config{Pool: p, Upstream: up})
	results := make(chan int, 1)
	go func() { results <- len(h.fetchDynamicModels()) }()
	<-started
	err := p.Install(&auth.Auth{UID: "demo", AccessToken: "new", ExpiresAt: 9999999999})
	close(release)
	if n := <-results; err != nil || n != 0 {
		t.Fatalf("late catalog survived reauthorization: %d, %v", n, err)
	}
	if rows := h.fetchDynamicModels(); len(rows) != 1 || rows[0].ID != "current" {
		t.Fatal("new credential did not fetch its own catalog")
	}
}

func TestCNModelsCoolingReadsOnlyCachedMetadata(t *testing.T) {
	dir := t.TempDir()
	p := pool.New(filepath.Join(dir, "state.json"))
	defer p.Close()
	p.Add(&auth.Auth{UID: "u", AccessToken: "test", ExpiresAt: 9999999999})
	calls := 0
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		calls++
		return 200, `{"code":0,"data":{"models":[{"id":"from-upstream"}]}}`, false
	})
	newHandler := func() *Handler { return NewHandler(Config{Pool: p, Upstream: up}) }
	first := newHandler()
	if len(first.fetchDynamicModels()) != 1 {
		t.Fatal("catalog not loaded")
	}
	p.Cooldown("u", pool.CoolSoft, 10*time.Minute, "429")
	for _, h := range []*Handler{first, newHandler()} {
		if rows := h.fetchDynamicModels(); len(rows) != 1 || rows[0].ID != "from-upstream" {
			t.Error("lost cached models during chat cooldown")
		}
	}
	if err := os.WriteFile(p.CNCatalogPath("u"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if rows := newHandler().fetchDynamicModels(); len(rows) != 0 || calls != 1 {
		t.Fatal("cold account used corrupt data or queried upstream")
	}
	if s, ok := p.Status("u"); !ok || !s.Cooling {
		t.Fatal("catalog read cleared the rate limit")
	}
}

func TestCNModelsFollowMostRecentLoginAndSkipDisabled(t *testing.T) {
	p := testPoolWith(&auth.Auth{UID: "old", AccessToken: "old", ExpiresAt: 9999999999})
	defer p.Close()
	calls := 0
	up := newFakeUpstream(t, func(header string) (int, string, bool) {
		calls++
		switch header {
		case "Bearer old":
			return 200, `{"code":0,"data":{"models":[{"id":"original"}]}}`, false
		case "Bearer fresh":
			return 200, `{"code":0,"data":{"models":[{"id":"fresh"}]}}`, false
		default:
			t.Fatalf("unexpected credential for CN catalog")
			return 500, "", false
		}
	})
	h := NewHandler(Config{Pool: p, Upstream: up})
	check := func(want string) {
		t.Helper()
		got := h.fetchDynamicModels()
		if len(got) != 1 || got[0].ID != want {
			t.Errorf("got %v, want %s", got, want)
		}
	}
	check("original")
	p.SetMaxInFlight(1)
	if !p.Acquire("old") {
		t.Fatal("cannot simulate chat")
	}
	check("original")
	p.Release("old")
	dir := t.TempDir()
	if err := p.Install(&auth.Auth{UID: "new", AccessToken: "fresh", ExpiresAt: 9999999999, FilePath: filepath.Join(dir, "workbuddy-new.json")}); err != nil {
		t.Fatal(err)
	}
	check("fresh")
	check("fresh")
	if err := p.Install(&auth.Auth{UID: "global", AccessToken: "foreign", Domain: "www.workbuddy.ai", ExpiresAt: 9999999999, FilePath: filepath.Join(dir, "workbuddy-global.json")}); err != nil {
		t.Fatal(err)
	}
	check("fresh")
	p.Disable("new", "user disabled")
	check("original")
	if calls != 2 {
		t.Fatalf("expected one fetch per account, got %d", calls)
	}
	p.Disable("old", "user disabled")
	if got := h.fetchDynamicModels(); len(got) != 0 {
		t.Errorf("disabled accounts still supply a catalog: %v", got)
	}
}
