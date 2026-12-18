package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"workbuddy2api/internal/auth"
)

func TestChatGatewayAuth(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   int
		code   string
	}{
		{"openresty", 401, "<html>401 Authorization Required - openresty secret</html>", 502, "upstream_auth_rejected"},
		{"request-id", 401, "<html>openresty request id 12153 secret</html>", 502, "upstream_auth_rejected"},
		{"bad-params", 403, "<html>APISIX Unmarshal chat params failed secret</html>", 502, "upstream_auth_rejected"},
		{"apisix", 403, "<html>APISIX secret</html>", 502, "upstream_auth_rejected"},
		{"business", 403, `{"msg":"permission denied secret"}`, 503, "no_healthy_account"},
		{"server", 500, "<html>openresty secret</html>", 503, "no_healthy_account"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up := newFakeUpstream(t, func(string) (int, string, bool) {
				return tc.status, tc.body, false
			})
			p := testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999})
			h := NewHandler(Config{Pool: p, Upstream: up})
			req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"cn:glm-5.4","stream":true,"messages":[]}`))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			var res struct {
				Error struct{ Code, Message string }
			}
			if json.Unmarshal(rec.Body.Bytes(), &res) != nil || rec.Code != tc.want || res.Error.Code != tc.code ||
				res.Error.Message == "" || strings.Contains(rec.Body.String(), "secret") {
				t.Fatalf("unexpected response: %d %s", rec.Code, rec.Body)
			}
			if st, _ := p.Status("u1"); st.Disabled || st.Cooling {
				t.Fatal("unexpected account penalty")
			}
		})
	}
}
