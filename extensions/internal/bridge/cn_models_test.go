package bridge

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"workbuddy2api/internal/auth"
	"workbuddy2api/internal/pool"
	"workbuddy2api/internal/upstream"
)

func TestConsoleAndPublicShareOneCNCatalogPerGrant(t *testing.T) {
	var calls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"code":0,"data":{"models":[{"id":"revision-%d"}]}}`, calls.Add(1))
	}))
	defer ts.Close()
	p := pool.New("")
	defer p.Close()
	p.Add(&auth.Auth{UID: "refresh-demo", AccessToken: "mock", ExpiresAt: 9999999999})
	p.SetCredits("refresh-demo", 1000)
	up := upstream.New()
	up.ChatBaseCN = ts.URL
	h := newTestBridge(Config{Pool: p, Upstream: up, APIKey: "public"})
	for _, id := range []string{"cn:revision-1", "cn:revision-1"} {
		rr := bridgeRequest(h, "GET", "/internal/v1/models", "", "")
		if rr.Code != 200 || !strings.Contains(rr.Body.String(), id) {
			t.Fatalf("console did not reuse %s, requests=%d", id, calls.Load())
		}
		r := httptest.NewRequest("GET", "/v1/models?refresh=1", nil)
		r.Header.Set("Authorization", "Bearer public")
		r.Header.Set("Cache-Control", "no-cache")
		rr = httptest.NewRecorder()
		h.cfg.Public.ServeHTTP(rr, r)
		if rr.Code != 200 || !strings.Contains(rr.Body.String(), id) {
			t.Fatal("public request bypassed cache")
		}
	}
	if calls.Load() != 1 {
		t.Fatal("unexpected catalog fetch")
	}
}
