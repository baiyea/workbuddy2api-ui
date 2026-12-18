package auth

import "errors"

var ErrRefreshSave = errors.New("续期凭据保存失败，请检查账号目录并重新授权")

// Both arguments are private snapshots. Callers must recheck membership separately.
func (a *Auth) SameGrant(b *Auth) bool {
	return a.UID == b.UID && a.realm == b.realm && a.Domain == b.Domain && a.EnterpriseID == b.EnterpriseID &&
		a.AccessToken == b.AccessToken && a.RefreshToken == b.RefreshToken &&
		a.ActivationPending == b.ActivationPending
}

// FinishRefresh publishes only after persistence. An intervening login also
// supersedes failures from the old grant, including session-dead responses.
func (a *Auth) FinishRefresh(before, next *Auth, refreshErr error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.SameGrant(before) {
		return nil
	}
	if refreshErr != nil {
		return refreshErr
	}
	next.FilePath = a.FilePath
	next.DeviceToken = a.DeviceToken
	next.Nickname = a.Nickname
	next.BackfillRealm()
	if err := next.saveLocked(); err != nil {
		return ErrRefreshSave
	}
	a.AccessToken, a.RefreshToken, a.ExpiresAt = next.AccessToken, next.RefreshToken, next.ExpiresAt
	a.Domain, a.realm = next.Domain, next.realm
	return nil
}
