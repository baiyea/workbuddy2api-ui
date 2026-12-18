package oauth

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWorkBuddyLoginByRealm(t *testing.T) {
	for _, tc := range []struct{ realm, host, platform, account string }{
		{"cn", "https://www.codebuddy.cn", "workbuddy", "/v2/plugin/account"},
		{"global", "https://www.workbuddy.ai", "CLI", "/v2/plugin/login/account?state=a%2Bb"},
	} {
		t.Run(tc.realm, func(t *testing.T) {
			c, _ := New(tc.realm)
			if c.Base != tc.host {
				t.Errorf("wrong OAuth host %s", c.Base)
			}
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v2/plugin/auth/state":
					if r.Method != "POST" || r.URL.Query().Get("platform") != tc.platform {
						t.Errorf("wrong login platform %s", r.URL)
					}
					fmt.Fprint(w, `{"code":0,"data":{"state":"a+b","authUrl":"https://www.codebuddy.cn/login"}}`)
				case "/v2/plugin/auth/token":
					if r.URL.Query().Get("state") != "a+b" {
						t.Error("state lost")
					}
					fmt.Fprint(w, `{"code":0,"data":{"accessToken":"test-at","refreshToken":"test-rt","domain":"example.test","expiresIn":3600}}`)
				default:
					if r.URL.RequestURI() != tc.account || r.Header.Get("Authorization") != "Bearer test-at" {
						t.Error("wrong profile request")
					}
					if tc.realm == "cn" && r.Header.Get("X-Domain") != "example.test" {
						t.Error("missing domain")
					}
					fmt.Fprint(w, `{"code":0,"data":{"uid":"demo","enterpriseId":"team"}}`)
				}
			}))
			defer ts.Close()
			c.Base = ts.URL
			state, _, err := c.Start(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			a, err := c.Poll(context.Background(), state)
			if err != nil || a.UID != "demo" || a.EnterpriseID != "team" {
				t.Fatalf("profile failed: %v", err)
			}
		})
	}
}

func TestWorkBuddyTokenAndProfileFallback(t *testing.T) {
	var paths []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/v2/plugin/auth/token":
			fmt.Fprint(w, `{"code":200,"data":{"access_token":"at","refresh_token":"rt","expires_in":3600,"domain":"www.codebuddy.cn"}}`)
		case "/v2/plugin/account":
			fmt.Fprint(w, `{"code":12151}`)
		case "/v2/plugin/login/account":
			if r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer at" || r.Header.Get("X-Domain") != "www.codebuddy.cn" {
				t.Error("incorrect profile fallback credentials")
			}
			fmt.Fprint(w, `{"code":200,"data":{"userId":"domestic-user"}}`)
		}
	}))
	defer ts.Close()
	c, _ := New("cn")
	c.Base = ts.URL
	a, err := c.Poll(context.Background(), "opaque")
	if err != nil || a.UID != "domestic-user" || a.RefreshToken != "rt" || len(paths) != 3 || paths[1] != "/v2/plugin/account" {
		t.Fatalf("profile fallback failed: %v, paths=%v", err, paths)
	}
}
