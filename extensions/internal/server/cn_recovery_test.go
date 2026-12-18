package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbuddy2api/internal/auth"
)

// A grant can stop working after a successful completion, well before expiry.
// Recover the next stream without a catalog lookup on the chat path.
func TestChatRefreshAfterSuccessfulCompletion(t *testing.T) {
	a := &auth.Auth{UID: "one", Domain: "www.codebuddy.cn", AccessToken: "old", RefreshToken: "rt", ExpiresAt: 9999999999, FilePath: filepath.Join(t.TempDir(), "workbuddy-one.json")}
	if err := a.SaveAtomic(); err != nil {
		t.Fatal(err)
	}
	p := testPoolWith(a)
	defer p.Close()
	up := newFakeUpstream(t, nil)
	var calls []string
	var chats int
	up.HTTP.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		status, body := 200, sseOK
		header := http.Header{}
		authz := r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v3/config":
			calls = append(calls, "catalog")
			id := "first"
			if authz == "Bearer fresh" {
				id = "second"
			}
			body = `{"code":0,"data":{"models":[{"id":"` + id + `"}],"agents":[{"name":"cli","models":["` + id + `"]}]}}`
		case "/v2/chat/completions":
			chats++
			calls = append(calls, "chat")
			if chats == 2 {
				status, body = 401, "<html>openresty Authorization Required</html>"
			}
			if (chats < 3 && authz != "Bearer old") || (chats == 3 && authz != "Bearer fresh") {
				t.Fatal("chat used wrong grant")
			}
		case "/v2/plugin/account":
			calls = append(calls, "profile")
			header.Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			status, body = 401, ""
		case "/v2/plugin/auth/token/refresh":
			calls = append(calls, "refresh")
			body = `{"code":0,"data":{"accessToken":"fresh","refreshToken":"next","expiresIn":3600}}`
		default:
			t.Fatalf("unexpected endpoint %s", r.URL.Path)
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 1})
	checkCatalog := func(id string) {
		t.Helper()
		if rows := h.fetchDynamicModels(); len(rows) != 1 || rows[0].ID != id {
			t.Fatalf("expected %s after %v", id, calls)
		}
	}
	checkCatalog("first")
	for _, stream := range []bool{false, true} {
		body, _ := json.Marshal(map[string]any{"model": "cn:fast-model", "messages": []any{}, "stream": stream})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(string(body))))
		got := rec.Body.String()
		if rec.Code != 200 || strings.Count(got, "你好") != 1 || !strings.Contains(got, `"finish_reason":"stop"`) || (stream && strings.Count(got, "[DONE]") != 1) {
			t.Fatalf("stream=%v HTTP %d response=%s", stream, rec.Code, got)
		}
	}
	checkCatalog("first")
	if strings.Join(calls, " ") != "catalog chat chat profile refresh chat" {
		t.Fatalf("unexpected request sequence %v", calls)
	}
}

func TestChatRefreshConfirmedRejection(t *testing.T) {
	for _, tt := range []struct {
		name    string
		profile int
		refresh string
		calls   string
		want    int
		code    string
	}{
		{"recovered", 401, "ok", "chat profile refresh chat", 200, ""},
		{"route-only", 200, "ok", "chat profile", 502, "upstream_auth_rejected"},
		{"uncertain", 503, "ok", "chat profile", 502, "upstream_auth_rejected"},
		{"bare-profile-401", 401, "none", "chat profile", 502, "upstream_auth_rejected"},
		{"revoked", 401, "revoked", "chat profile refresh", 502, "upstream_reauth_required"},
		{"expired-refresh", 401, "denied", "chat profile refresh", 502, "upstream_reauth_required"},
		{"before-chat-401", 0, "denied", "refresh", 502, "upstream_reauth_required"},
		{"before-chat-12153", 0, "revoked", "refresh", 502, "upstream_reauth_required"},
		{"still-refused", 401, "refused", "chat profile refresh chat", 502, "upstream_auth_rejected"},
		{"save-failure", 401, "disk", "chat profile refresh", 500, "credential_save_failed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := &auth.Auth{UID: "u1", Domain: "www.codebuddy.cn", FilePath: filepath.Join(t.TempDir(), "workbuddy-u1.json"), AccessToken: "old", RefreshToken: "rt", ExpiresAt: 9999999999}
			if tt.profile == 0 {
				a.ExpiresAt = 1
			}
			if err := a.SaveAtomic(); err != nil {
				t.Fatal(err)
			}
			if tt.refresh == "disk" {
				if err := os.Mkdir(a.FilePath+".tmp", 0700); err != nil {
					t.Fatal(err)
				}
			}
			p := testPoolWith(a)
			defer p.Close()
			up := newFakeUpstream(t, nil)
			var calls []string
			up.HTTP.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				status, body := 401, "<html>openresty Authorization Required hidden</html>"
				hdr := http.Header{}
				if req.URL.Path != "/v2/plugin/auth/token/refresh" && req.Header.Get("X-Refresh-Token") != "" {
					t.Error("refresh token leaked")
				}
				switch req.URL.Path {
				case "/v2/chat/completions":
					calls = append(calls, "chat")
					if req.Header.Get("Authorization") == "Bearer renewed" && tt.refresh != "refused" {
						raw, _ := os.ReadFile(a.FilePath)
						saved, e := auth.Parse(raw)
						if e != nil || saved.AccessToken != "renewed" {
							t.Error("retried before persistence")
						}
						status, body = 200, sseOK
					}
				case "/v2/plugin/account":
					calls = append(calls, "profile")
					if req.Method != "GET" || req.Header.Get("Authorization") != "Bearer old" {
						t.Error("profile snapshot")
					}
					status = tt.profile
					if tt.refresh != "none" {
						hdr.Set("WWW-Authenticate", `Bearer realm="upstream", error="invalid_token"`)
					}
				case "/v2/plugin/auth/token/refresh":
					calls = append(calls, "refresh")
					if req.Method != "POST" || req.Header.Get("X-Refresh-Token") != "rt" || req.Header.Get("Authorization") != "" {
						t.Error("wrong renewal")
					}
					status, body = 200, `{"code":0,"data":{"accessToken":"renewed","refreshToken":"rotated","expiresIn":3600}}`
					if tt.refresh == "revoked" {
						body = `{"code":12153,"msg":"session revoked"}`
					}
					if tt.refresh == "denied" {
						status, body = 401, "<html>openresty hidden</html>"
					}
				default:
					t.Fatalf("unexpected endpoint %s", req.URL.Path)
				}
				return &http.Response{StatusCode: status, Header: hdr, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 1})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"cn:glm-5.4","messages":[]}`)))
			var res struct{ Error struct{ Code string } }
			if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			if strings.Join(calls, " ") != tt.calls || rec.Code != tt.want || res.Error.Code != tt.code || strings.Contains(rec.Body.String(), "hidden") {
				t.Errorf("calls=%v status=%d response=%s", calls, rec.Code, rec.Body)
			}
			if st, _ := p.Status("u1"); st.Disabled || st.Cooling {
				t.Error("premature account penalty")
			}
			if tt.refresh == "disk" && a.Snapshot().AccessToken != "old" {
				t.Error("failed write published")
			}
			if tt.want == 200 && !strings.Contains(rec.Body.String(), "你好") {
				t.Error("response missing")
			}
		})
	}
}
