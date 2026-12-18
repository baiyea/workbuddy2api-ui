package pool

import (
	"errors"
	"time"

	"workbuddy2api/internal/auth"
)

// Credential identity is independent of the global routing switch.
func accountRealm(a *auth.Auth) string {
	snapshot := a.Snapshot()
	return auth.ResolveRealm(snapshot.RealmStored(), snapshot.Domain)
}

// Install persists first and preserves the live Auth pointer on reauthorization.
// Existing refresh/save callers therefore see the newly installed credentials.
func (p *Pool) Install(a *auth.Auth) error {
	p.membership.Lock()
	defer p.membership.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if e, ok := p.byUID[a.UID]; ok {
		if accountRealm(e.a) != accountRealm(a) {
			return errors.New("同一账号 ID 已属于另一个版本")
		}
		if err := e.a.ReplaceAndSave(a); err != nil {
			return err
		}
		e.sessionDeadFails = 0
		if e.disabled && (e.reason == sessionDeadReason || e.reason == "account banned by upstream (11140 request illegal), re-login required") {
			e.disabled = false
			e.reason = ""
		}
	} else {
		if err := a.SaveAtomic(); err != nil {
			return err
		}
		p.upsertLocked(a)
	}
	if accountRealm(a) == "cn" {
		p.cnCatalogUID = a.UID
	}
	p.dirty.Store(true)
	return nil
}

// CNCatalogAccount keeps discovery independent of the chat rotation and its
// last-used counters. If all accounts are cooling down, only local metadata
// may be used. Never select disabled accounts or pending activations.
func (p *Pool) CNCatalogAccount(cachedUID string) (account *auth.Auth, mayFetch bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	now := time.Now()
	for _, healthyOnly := range []bool{true, false} {
		eligible := func(e *entry) bool {
			if e == nil || e.disabled || accountRealm(e.a) != "cn" {
				return false
			}
			if healthyOnly {
				return e.healthy(now)
			}
			return !e.a.PendingActivation()
		}
		for _, uid := range []string{p.cnCatalogUID, cachedUID} {
			if e := p.byUID[uid]; eligible(e) {
				return e.a, healthyOnly
			}
		}
		for uid, e := range p.byUID {
			if (account == nil || uid < account.UID) && eligible(e) {
				account = e.a
			}
		}
		if account != nil {
			return account, healthyOnly
		}
	}
	return nil, false
}
