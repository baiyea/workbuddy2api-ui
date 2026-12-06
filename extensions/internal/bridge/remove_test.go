package bridge

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"workbuddy2api/internal/auth"
	"workbuddy2api/internal/oauth"
	"workbuddy2api/internal/pool"
	"workbuddy2api/internal/scheduler"
	"workbuddy2api/internal/upstream"
)

func TestRemoveCancelsPendingLogins(t *testing.T) {
	var calls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(503)
	}))
	defer ts.Close()
	dir := t.TempDir()
	p := pool.New("")
	defer p.Close()
	a := &auth.Auth{UID: "one", AccessToken: "token", Domain: "www.workbuddy.ai", ActivationPending: true, FilePath: filepath.Join(dir, "workbuddy-one.json")}
	if err := p.Install(a); err != nil {
		t.Fatal(err)
	}
	h := newTestBridge(Config{Pool: p, AuthDir: dir})
	owner := strings.Repeat("o", 32)
	client := &oauth.Client{Realm: "global", Base: ts.URL, HTTP: ts.Client()}
	for _, status := range []string{"retry", "needs_region"} {
		ctx, cancel := context.WithCancel(h.ctx)
		defer cancel()
		h.flows[status] = &loginFlow{id: status, owner: owner, status: status, ctx: ctx, cancel: cancel,
			expires: time.Now().Add(time.Minute), client: client, account: a.Snapshot(), countries: []oauth.Country{{IOS2: "SG"}}}
	}
	retry, region := h.flows["retry"], h.flows["needs_region"]
	const route = "/internal/v1/accounts/remove"
	if bridgeRequest(h, "POST", route, `{"uid":"one","realm":"cn"}`, owner).Code != 409 || retry.ctx.Err() != nil || region.ctx.Err() != nil {
		t.Fatal("failed removal affected pending login")
	}
	if rr := bridgeRequest(h, "POST", route, `{"uid":"one","realm":"global"}`, strings.Repeat("x", 32)); rr.Code != 200 {
		t.Fatal(rr.Body)
	}
	poll := bridgeRequest(h, "GET", "/internal/v1/oauth/retry", "", owner)
	submit := bridgeRequest(h, "POST", "/internal/v1/oauth/needs_region/region", `{"region":"SG"}`, owner)
	if poll.Code != 404 || submit.Code != 404 || calls.Load() != 0 || retry.ctx.Err() == nil || region.ctx.Err() == nil {
		t.Fatalf("removed login still active: poll=%d region=%d upstream=%d", poll.Code, submit.Code, calls.Load())
	}
}

func TestRemoveAccount(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state.json")
	p := pool.New(state)
	defer p.Close()
	for _, uid := range []string{"one", "two"} {
		a := &auth.Auth{UID: uid, AccessToken: "before", RefreshToken: "rt", FilePath: filepath.Join(dir, "workbuddy-"+uid+".json")}
		if err := p.Install(a); err != nil {
			t.Fatal(err)
		}
	}
	p.SetCredits("two", 42)
	old := p.AuthByUID("one")
	path := old.FilePath
	h := newTestBridge(Config{Pool: p, AuthDir: dir})
	const route = "/internal/v1/accounts/remove"
	const body = `{"uid":"one","realm":"cn"}`
	owner := strings.Repeat("o", 32)
	remove := func() *httptest.ResponseRecorder { return bridgeRequest(h, "POST", route, body, owner) }
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", route, strings.NewReader(body)))
	if w.Code != 401 || bridgeRequest(h, "POST", route, body, "").Code != 400 {
		t.Fatal("missing bridge/owner protection")
	}
	for _, bad := range []string{`{"uid":"../one","realm":"cn"}`, `{"uid":"one","realm":"global"}`, `{"uid":"one"}`} {
		if bridgeRequest(h, "POST", route, bad, owner).Code < 400 {
			t.Fatal("accepted", bad)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dup := filepath.Join(dir, "workbuddy-copy.json")
	if err := os.WriteFile(dup, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if remove().Code < 400 || p.AuthByUID("one") != old {
		t.Fatal("duplicate would restore on restart")
	}
	if err := os.Remove(dup); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"uid":"two","accessToken":"changed"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if remove().Code < 400 || p.AuthByUID("one") != old {
		t.Fatal("removed changed file")
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}

	started, release := make(chan struct{}), make(chan struct{})
	var first sync.Once
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first.Do(func() { close(started); <-release })
		io.WriteString(w, `{"code":0,"data":{"accessToken":"late","expiresIn":3600}}`)
	}))
	defer ts.Close()
	c := upstream.New()
	c.ChatBaseCN, c.HTTP = ts.URL, ts.Client()
	done := make(chan error, 1)
	go func() { done <- c.RefreshToken(old) }()
	<-started
	result := remove()
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if result.Code != 200 || !strings.Contains(result.Body.String(), `"removed":"one"`) {
		t.Fatal(result.Code, result.Body)
	}
	if old.SaveAtomic() == nil {
		t.Fatal("stale credentials could write back")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if p.AuthByUID("one") != nil || p.Pick("model").UID != "two" || remove().Code != 404 {
		t.Fatal("incorrect pool after removal")
	}
	s := scheduler.New(scheduler.Config{Pool: p, Upstream: c})
	if err := s.OpenDaily(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDailyEnabled(true); err != nil {
		t.Fatal(err)
	}
	p.Disable("two", "fixture")
	task, err := s.ExecuteTask(context.Background(), scheduler.DailyID)
	p.ReviveDisabled("two")
	if err != nil || len(task.Accounts) != 1 || task.Accounts[0].UID != "two" {
		t.Fatal(task, err)
	}
	p.Close()
	loaded, err := auth.LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	restarted := pool.New(state)
	defer restarted.Close()
	restarted.SyncToDir(loaded)
	if got := restarted.List(); len(got) != 1 || got[0].UID != "two" || got[0].Credits != 42 {
		t.Fatal(got)
	}
	next := &auth.Auth{UID: "one", AccessToken: "new", FilePath: path}
	if err := restarted.Install(next); err != nil {
		t.Fatal(err)
	}
	if old.SaveAtomic() == nil {
		t.Fatal("stale save after reauthorization")
	}
}
