package upstream

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"workbuddy2api/internal/auth"
)

func TestRefreshRoute(t *testing.T) {
	t.Run("chat-override", func(t *testing.T) {
		c := testClient(func(r *http.Request) (*http.Response, error) {
			if r.URL.Scheme != "https" || r.URL.Host != "www.workbuddy.ai" {
				t.Fatalf("unexpected refresh destination %s", r.URL.Host)
			}
			return jsonResp(200, `{"code":0,"data":{"accessToken":"new"}}`), nil
		})
		c.GlobalEnabled = true
		c.ChatBaseGlobal = "https://chat.other.test"
		if err := c.RefreshToken(&auth.Auth{UID: "u", AccessToken: "old", RefreshToken: "r", Domain: "www.workbuddy.ai"}); err != nil {
			t.Fatal(err)
		}
	})
	for _, tc := range []struct {
		realm, domain string
		enabled       bool
	}{
		{"cn", "www.workbuddy.ai", true}, {"global", "www.codebuddy.cn", true},
		{"global", "www.workbuddy.ai", false}, {"bad", "www.codebuddy.cn", false},
		{"cn", "www.codebuddy.cn.bad.test", false}, {"", "www.codebuddy.ai", true},
	} {
		t.Run(tc.realm+"-"+tc.domain, func(t *testing.T) {
			a, err := auth.Parse(fmt.Appendf(nil, `{"uid":"user","accessToken":"old","refreshToken":"r","domain":%q,"realm":%q}`, tc.domain, tc.realm))
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			c := testClient(func(*http.Request) (*http.Response, error) {
				count++
				return jsonResp(200, `{"code":0,"data":{"accessToken":"bad"}}`), nil
			})
			c.GlobalEnabled = tc.enabled
			if err := c.RefreshToken(a); err == nil || count != 0 || a.AccessToken != "old" {
				t.Fatalf("invalid route was used, requests=%d", count)
			}
		})
	}
	t.Run("redirect", func(t *testing.T) {
		var forwarded atomic.Int32
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/other" {
				forwarded.Add(1)
				fmt.Fprint(w, `{"code":0,"data":{"accessToken":"wrong"}}`)
				return
			}
			http.Redirect(w, r, "/other", 307)
		}))
		defer ts.Close()
		c := New()
		c.HTTP = ts.Client()
		c.ChatBaseCN = ts.URL
		a := &auth.Auth{UID: "user", Domain: "www.codebuddy.cn", AccessToken: "old", RefreshToken: "rt"}
		if c.RefreshToken(a) == nil || forwarded.Load() != 0 || a.AccessToken != "old" {
			t.Fatal("refresh followed redirect")
		}
	})
	t.Run("bad-response-domain", func(t *testing.T) {
		c := testClient(func(*http.Request) (*http.Response, error) {
			return jsonResp(200, `{"code":0,"data":{"accessToken":"bad","domain":"www.workbuddy.ai"}}`), nil
		})
		a := &auth.Auth{UID: "user", Domain: "www.codebuddy.cn", AccessToken: "old", RefreshToken: "rt"}
		if c.RefreshToken(a) == nil || a.AccessToken != "old" {
			t.Fatal("accepted cross-realm refresh")
		}
	})
}
