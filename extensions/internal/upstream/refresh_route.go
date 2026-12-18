package upstream

import (
	"errors"
	"net/http"
	"strings"

	"workbuddy2api/internal/auth"
)

var errRefreshRegion = errors.New("账号授权地区与续期地址不匹配，请重新授权")

func (e *Error) SessionDead() bool { return e.Kind == ErrSessionDead }

func (c *Client) validGrantRoute(a *auth.Auth) bool {
	realm := auth.ResolveRealm(a.RealmStored(), a.Domain)
	if realm == "global" {
		return c.globalOn(a) && (a.Domain == "" || auth.ResolveRealm("", a.Domain) == "global")
	}
	domain := strings.TrimSpace(strings.ToLower(a.Domain))
	return realm == "cn" && !a.IsGlobal() && auth.ResolveRealm("", domain) == "cn" && domain != "codebuddy.ai" && !strings.HasSuffix(domain, ".codebuddy.ai")
}

// Use the configured regional gateway, never a host supplied by the token.
func (c *Client) validRefreshRegion(a *auth.Auth, domain string) bool {
	realm := auth.ResolveRealm(a.RealmStored(), a.Domain)
	domain = strings.ToLower(strings.TrimSpace(domain))
	switch realm {
	case "cn":
		return !a.IsGlobal() && (domain == "" || domain == "www.codebuddy.cn" || domain == "codebuddy.cn" || domain == "www.workbuddy.cn" || domain == "workbuddy.cn")
	case "global":
		return c.globalOn(a) && (domain == "" || domain == "www.workbuddy.ai" || domain == "workbuddy.ai")
	default:
		return false
	}
}

// The standard client may copy custom headers even on cross-host redirects.
func noRedirectHTTP(base *http.Client) *http.Client {
	return &http.Client{Transport: base.Transport, Timeout: base.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return errors.New("拒绝携带凭据重定向")
	}}
}
