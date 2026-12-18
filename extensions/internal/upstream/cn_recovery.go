package upstream

import (
	"context"
	"net/http"
	"regexp"
	"time"

	"workbuddy2api/internal/auth"
)

// Only accept the Bearer error parameter, never error_description or the HTML body.
var invalidBearer = regexp.MustCompile(`(?i)^Bearer[ \t]+(?:[a-z_]+[ \t]*=[ \t]*(?:"[^"]*"|[^", ]+)[ \t]*,[ \t]*)*error[ \t]*=[ \t]*(?:"invalid_token"|invalid_token)[ \t]*(?:,|$)`)

// CNAccessRejected checks a second, read-only route. A route-specific 401,
// missing challenge, redirect or timeout is insufficient evidence for renewal.
func (c *Client) CNAccessRejected(ctx context.Context, a *auth.Auth) bool {
	if a.RefreshToken == "" || a.AccessToken == "" || a.IsGlobal() || !c.validRefreshRegion(a, a.Domain) {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.billingBase(a)+"/v2/plugin/account", nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+a.AccessToken)
	req.Header.Set("Accept", "application/json")
	if a.Domain != "" {
		req.Header.Set("X-Domain", a.Domain)
	}
	res, err := noRedirectHTTP(c.HTTP).Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == http.StatusUnauthorized && invalidBearer.MatchString(res.Header.Get("WWW-Authenticate"))
}
