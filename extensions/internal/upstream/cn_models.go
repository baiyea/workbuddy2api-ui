package upstream

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"

	"workbuddy2api/internal/auth"
)

func grantDigest(a *auth.Auth) [32]byte {
	return sha256.Sum256([]byte(a.UID + "\x00" + a.Domain + "\x00" + a.EnterpriseID + "\x00" + a.AccessToken))
}

// Published maps are replaced wholesale. A late response from another grant
// can never supply effort defaults to the current request.
func (c *Client) cnEffortsFor(a *auth.Auth) (map[string][]string, map[string]string) {
	key := grantDigest(a)
	c.effortsMu.RLock()
	defer c.effortsMu.RUnlock()
	if key != c.cnEffortGrant {
		return nil, nil
	}
	return c.efforts["cn"], c.defaultEfforts["cn"]
}

// Keep both requests on the configured CN gateway and the same credential snapshot.
func (c *Client) fetchCNModels(a *auth.Auth) ([]ModelInfo, error) {
	if auth.ResolveRealm(a.RealmStored(), a.Domain) != "cn" {
		return nil, errors.New("refusing non-CN credentials for CN catalog")
	}
	rows, primaryErr := c.fetchModelsAt(a, "/v3/config", true)
	if primaryErr == nil {
		return rows, nil
	}
	rows, err := c.fetchModelsAt(a, "/v2/enterprises/personal/models", true)
	if err != nil {
		return nil, fmt.Errorf("CN config: %v; personal models: %w", primaryErr, err)
	}
	return rows, nil
}

func (c *Client) cnCatalogHeaders(req *http.Request, a *auth.Auth) {
	h := req.Header
	h.Set("Origin", originRefererCN)
	h.Set("Referer", originRefererCN+"/")
	h.Set("Accept", "application/json")
	ua := c.userAgent(a)
	if c.UserAgent == "" && c.ClientVersion == "" && c.CliVersion == "" {
		ua = "WorkBuddy/5.8.3 WorkBuddy/5.8.3 CLI/2.161.0"
	}
	h.Set("User-Agent", ua)
	if a.Domain != "" {
		h.Set("X-Domain", a.Domain)
	}
	if a.UID != "" {
		h.Set("X-User-Id", a.UID)
		if a.EnterpriseID != "" {
			h.Set("X-Enterprise-Id", a.EnterpriseID)
			h.Set("X-Tenant-Id", a.EnterpriseID)
		}
	}
}
