package upstream

import (
	"net/http"
	"strings"
	"testing"

	"workbuddy2api/internal/auth"
)

func TestCNModelsUsesConfigAndScopedFallback(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
		calls      int
	}{
		{"ordered", 200, modelsBodyCLI("b", "a", "b"), "b,a", 1},
		{"no-agent", 200, `{"code":0,"data":{"models":[{"id":"visible"},{"id":"disabled","disabled":true},{"id":"nes-hidden"}]}}`, "visible", 1},
		{"empty", 200, modelsBodyCLI("nes-excluded"), "legacy", 2},
		{"rejected", 200, `{"code":11101}`, "legacy", 2},
		{"gateway", 401, "<html>denied</html>", "legacy", 2},
		{"malformed", 200, "{}", "legacy", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := testClient(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "GET" || r.URL.Path != []string{"", "/v3/config", "/v2/enterprises/personal/models"}[calls] {
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				for k, v := range map[string]string{"Authorization": "Bearer at", "X-Domain": "www.codebuddy.cn", "X-User-Id": "u1", "X-Tenant-Id": "team", "X-Enterprise-Id": "team", "Origin": "https://www.codebuddy.cn", "Accept": "application/json"} {
					if r.Header.Get(k) != v {
						t.Errorf("wrong header %s", k)
					}
				}
				if calls == 1 {
					return jsonResp(tc.status, tc.body), nil
				}
				return jsonResp(200, modelsBodyCLI("legacy")), nil
			})
			a := authStub()
			a.Domain = "www.codebuddy.cn"
			a.EnterpriseID = "team"
			rows, err := c.FetchModels(a)
			var ids []string
			for _, m := range rows {
				ids = append(ids, m.ID)
			}
			if err != nil || strings.Join(ids, ",") != tc.want || calls != tc.calls {
				t.Fatalf("models %v calls %d err %v", ids, calls, err)
			}
		})
	}
}

func TestCNModelsRejectRedirectAndRedactBody(t *testing.T) {
	c := testClient(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "other.invalid" {
			t.Fatal("followed redirect")
		}
		if r.URL.Path == "/v3/config" {
			resp := jsonResp(302, "")
			resp.Header.Set("Location", "https://other.invalid/")
			return resp, nil
		}
		return jsonResp(401, "sensitive-response"), nil
	})
	if _, err := c.FetchModels(authStub()); err == nil || strings.Contains(err.Error(), "sensitive-response") {
		t.Error("expected sanitized failure")
	}
}

func TestCNConfigRespectsDisabledMultimodal(t *testing.T) {
	c := testClient(func(r *http.Request) (*http.Response, error) {
		return jsonResp(200, `{"code":0,"data":{"models":[
			{"id":"text","supportsImages":true,"disabledMultimodal":true},
			{"id":"vision","supportsImages":true}
		]}}`), nil
	})
	infos, err := c.FetchModels(authStub())
	if err != nil || len(infos) != 2 || infos[0].SupportsImages || !infos[1].SupportsImages {
		t.Fatalf("wrong image support: %v, %v", infos, err)
	}
}

func TestRefreshSourceByCredentialRealm(t *testing.T) {
	for _, tc := range []struct{ domain, source string }{
		{"www.codebuddy.cn", "workbuddy"},
		{"www.workbuddy.ai", "plugin"},
	} {
		t.Run(tc.domain, func(t *testing.T) {
			c := testClient(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("X-Auth-Refresh-Source") != tc.source || r.Header.Get("X-Refresh-Token") != "test-refresh" {
					t.Error("wrong refresh channel or missing refresh token")
				}
				return jsonResp(200, `{"code":0,"data":{"accessToken":"renewed","expiresIn":3600}}`), nil
			})
			c.GlobalEnabled = true
			a := &auth.Auth{UID: "demo", Domain: tc.domain, AccessToken: "old", RefreshToken: "test-refresh"}
			if err := c.RefreshToken(a); err != nil || a.Snapshot().AccessToken != "renewed" {
				t.Fatalf("refresh failed: %v", err)
			}
		})
	}
}
