package pool

import (
	"errors"
	"os"
	"path/filepath"

	"workbuddy2api/internal/auth"
)

var ErrAccountMissing = errors.New("账号已不存在，请刷新列表")

// WithCurrent keeps removal or replacement from racing a UID-based state update.
// update must only change account state, never pool membership.
func (p *Pool) WithCurrent(a *auth.Auth, update func()) {
	p.WithCurrentGrant(a, nil, update)
}

// Account pointers survive reauthorization. Hold the membership lock across
// both the grant comparison and the update so a login cannot interleave.
func (p *Pool) WithCurrentGrant(a, sent *auth.Auth, update func()) {
	p.membership.RLock()
	defer p.membership.RUnlock()
	if p.AuthByUID(a.UID) == a && (sent == nil || a.Snapshot().SameGrant(sent)) {
		update()
	}
}

// AcquireAccount returns a release bound to the original entry, even after removal.
func (p *Pool) AcquireAccount(a *auth.Auth) func() {
	p.mu.RLock()
	defer p.mu.RUnlock()
	e := p.byUID[a.UID]
	if e == nil || e.a != a || !e.acquire(p.maxInFlight) {
		return nil
	}
	return e.release
}

func (p *Pool) Remove(dir, uid, realm string) error {
	p.membership.Lock()
	defer p.membership.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.byUID[uid]
	if !ok {
		return ErrAccountMissing
	}
	a := e.a
	if accountRealm(a) != realm {
		return errors.New("账号版本已变化，请刷新列表")
	}
	a.Lock()
	defer a.Unlock()
	// Match the startup scan without LoadDir's migration writes. A duplicate
	// would silently restore the account on restart.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return errors.New("无法读取账号目录，请检查权限")
	}
	found := false
	for _, entry := range entries {
		match, _ := filepath.Match("workbuddy*.json", entry.Name())
		if !match || entry.IsDir() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if !entry.Type().IsRegular() {
			return errors.New("账号目录含非普通凭据文件，请先核对")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return errors.New("无法读取账号凭据，请检查权限")
		}
		stored, err := auth.Parse(raw)
		if err != nil || stored.UID != uid {
			continue
		}
		if path != a.FilePath || accountRealm(stored) != realm {
			return errors.New("账号凭据重复或已变化，请核对账号目录")
		}
		found = true
	}
	if !found {
		return errors.New("账号凭据缺失或已变化，请核对账号目录")
	}
	if err := os.Remove(a.FilePath); err != nil {
		return errors.New("无法移除账号凭据，请检查目录权限")
	}
	if path := p.CNCatalogPath(uid); realm == "cn" && path != "" {
		_ = os.Remove(path)
	}
	// SaveAtomic uses this same lock and refuses an empty path, including
	// when a refresh already in flight completes after reauthorization.
	a.FilePath = ""
	delete(p.byUID, uid)
	if p.cnCatalogUID == uid {
		p.cnCatalogUID = ""
	}
	p.dirty.Store(true)
	return nil
}
