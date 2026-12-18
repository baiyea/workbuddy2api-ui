package server

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"workbuddy2api/internal/auth"
	"workbuddy2api/internal/pool"
)

func TestLateChatErrorAfterReinstall(t *testing.T) {
	t.Run("replacement", func(t *testing.T) { testLateChatError(t, true) })
	t.Run("reauthorization", func(t *testing.T) { testLateChatError(t, false) })
}

func testLateChatError(t *testing.T, replace bool) {
	dir := t.TempDir()
	p := pool.New("")
	defer p.Close()
	install := func(token string) {
		t.Helper()
		if err := p.Install(&auth.Auth{UID: "one", AccessToken: token, ExpiresAt: 9999999999, FilePath: filepath.Join(dir, "workbuddy-one.json")}); err != nil {
			t.Fatal(err)
		}
	}
	install("old")
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		if replace {
			if err := p.Remove(dir, "one", "cn"); err != nil {
				t.Fatal(err)
			}
		}
		install("new")
		if replace && !p.Acquire("one") {
			t.Fatal("could not acquire replacement")
		}
		return 401, `{"code":12153,"msg":"Offline user session not found"}`, false
	})
	h := NewHandler(Config{Pool: p, Upstream: up})
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"glm-5.2","messages":[]}`))
	h.ServeHTTP(httptest.NewRecorder(), req)
	st, ok := p.Status("one")
	if !ok || st.Disabled || (replace && st.InFlight != 1) || (!replace && st.InFlight != 0) {
		t.Fatalf("old request changed replacement: disabled=%v inFlight=%d", st.Disabled, st.InFlight)
	}
}
