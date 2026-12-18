package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"workbuddy2api/internal/auth"
)

func postBusyChat(h http.Handler, model string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`)))
	return w
}

func TestChatModelBusyIsolated(t *testing.T) {
	calls := 0
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		calls++
		if calls == 1 {
			return 429, `{"code":14003,"msg":"private too many requests","retry_after":30}`, false
		}
		return 200, sseOK, true
	})
	p := testPoolWith(&auth.Auth{UID: "u", AccessToken: "a", ExpiresAt: 9999999999})
	defer p.Close()
	p.SetBreaker(1, time.Hour, time.Hour)
	h := NewHandler(Config{Pool: p, Upstream: up})
	checkBusy := func(model string) {
		t.Helper()
		w := postBusyChat(h, model)
		if w.Code != 429 || w.Header().Get("Retry-After") != "30" || strings.Contains(w.Body.String(), "private") {
			t.Errorf("%s: status=%d retry=%s body=%s", model, w.Code, w.Header().Get("Retry-After"), w.Body)
		}
		assertJSONErrorCode(t, w.Body.String(), "model_busy")
	}
	checkBusy("cn:fast-model")
	st, _ := p.Status("u")
	if st.Cooling || st.Disabled || st.SoftStreak != 0 || st.BreakerFails != 0 || !st.BreakerUntil.IsZero() || st.ErrTotal != 0 || st.InFlight != 0 {
		t.Fatalf("unexpected account state: %+v", st)
	}
	if len(st.RateLimitedModels) != 1 || st.RateLimitedModels[0].Model != "fast-model" {
		t.Fatalf("unexpected model limits: %+v", st.RateLimitedModels)
	}
	if p.PickByUIDForModel("u", "fast-model") != nil || p.PickByUIDForModel("u", "glm-5.4") == nil {
		t.Fatal("sticky routing did not isolate the busy model")
	}
	w := postBusyChat(h, "cn:glm-5.4")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "你好") {
		t.Fatalf("other model: %d %s", w.Code, w.Body)
	}
	checkBusy("fast-model")
	if calls != 2 {
		t.Fatalf("upstream calls=%d want 2", calls)
	}
}

func TestChatModelBusyLateResponse(t *testing.T) {
	p := testPoolWith(&auth.Auth{UID: "u", AccessToken: "old", ExpiresAt: 9999999999})
	defer p.Close()
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		p.Add(&auth.Auth{UID: "u", AccessToken: "new", ExpiresAt: 9999999999})
		return 429, `{"code":14003}`, false
	})
	w := postBusyChat(NewHandler(Config{Pool: p, Upstream: up}), "cn:fast-model")
	if w.Code != 429 || p.PickByUIDForModel("u", "fast-model") == nil {
		t.Fatal("late 14003 must not affect a replacement grant")
	}
}

func TestChatModelBusyNoRotation(t *testing.T) {
	var calls []string
	up := newFakeUpstream(t, func(authz string) (int, string, bool) {
		calls = append(calls, authz)
		if len(calls) == 1 {
			return 400, `{"error":{"data":{"code":"14003"}},"retry_after":30}`, false
		}
		return 200, sseOK, true
	})
	transport := up.HTTP.Transport
	up.HTTP.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		resp, err := transport.RoundTrip(r)
		resp.Header.Set("Retry-After", "45")
		return resp, err
	})
	p := testPoolWith(&auth.Auth{UID: "u", AccessToken: "a", ExpiresAt: 9999999999}, &auth.Auth{UID: "v", AccessToken: "b", ExpiresAt: 9999999999})
	defer p.Close()
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 2})
	w := postBusyChat(h, "cn:fast-model")
	if w.Code != 429 || w.Header().Get("Retry-After") != "45" || len(calls) != 1 {
		t.Fatalf("busy: status=%d retry=%s calls=%d", w.Code, w.Header().Get("Retry-After"), len(calls))
	}
	w = postBusyChat(h, "cn:fast-model")
	if w.Code != 200 || len(calls) != 2 || calls[0] == calls[1] {
		t.Fatalf("new request should use the other account: status=%d calls=%d", w.Code, len(calls))
	}
}
