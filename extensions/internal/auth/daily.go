package auth

// Only expire the authorization that the worker actually used.
func (a *Auth) MarkExpired(snapshot *Auth) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.AccessToken != snapshot.AccessToken || a.RefreshToken != snapshot.RefreshToken ||
		a.Domain != snapshot.Domain || a.realm != snapshot.realm || a.ExpiresAt != snapshot.ExpiresAt {
		return nil
	}
	a.ExpiresAt = 1
	if err := a.saveLocked(); err != nil {
		a.ExpiresAt = snapshot.ExpiresAt
		return err
	}
	return nil
}
