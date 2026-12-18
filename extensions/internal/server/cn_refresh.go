package server

import (
	"crypto/sha256"
	"log"
	"sync"
	"time"

	"workbuddy2api/internal/auth"
	"workbuddy2api/internal/upstream"
)

const modelsFetchFailCooldown = 5 * time.Minute

type cnModelCache struct {
	sync.Mutex
	uid   string
	byUID map[string]*cnModelEntry
}

type cnModelEntry struct {
	owner    *auth.Auth
	scope    string
	key      [sha256.Size]byte
	ids      []upstream.ModelInfo
	lastFail time.Time
}

func catalogKey(a *auth.Auth) [sha256.Size]byte {
	return sha256.Sum256([]byte(a.UID + "\x00" + a.Domain + "\x00" + a.EnterpriseID + "\x00" + a.AccessToken))
}

// Successful catalogs belong to the account and tenant. Only failures belong
// to the token, so a rejected token cannot delay a new login's first attempt.
// Only catalog readers serialize; no account or pool lock spans the network.
func (h *Handler) fetchDynamicModels() []upstream.ModelInfo {
	cache := &h.catalog
	cache.Lock()
	defer cache.Unlock()
	p := h.cfg.Pool
	for uid, entry := range cache.byUID {
		if p.AuthByUID(uid) != entry.owner {
			delete(cache.byUID, uid)
		}
	}
	live, mayFetch := p.CNCatalogAccount(cache.uid)
	if live == nil {
		return nil
	}
	a := live.Snapshot()
	scope := catalogScope(a)
	key := catalogKey(a)
	if entry := cache.byUID[a.UID]; entry != nil && entry.owner == live && entry.scope == scope {
		if len(entry.ids) > 0 || (entry.key == key && time.Since(entry.lastFail) < modelsFetchFailCooldown) {
			return entry.ids
		}
	}
	path := p.CNCatalogPath(a.UID)
	rows := readCNCatalog(path, scope)
	restored := len(rows) > 0
	if !restored {
		if !mayFetch {
			return nil
		}
		var err error
		rows, err = h.cfg.Upstream.FetchModels(a)
		if err != nil {
			rows = nil
		}
	}
	var result []upstream.ModelInfo
	p.WithCurrentGrant(live, a, func() {
		if current, _ := p.CNCatalogAccount(a.UID); current != live {
			return
		}
		if cache.byUID == nil {
			cache.byUID = make(map[string]*cnModelEntry)
		}
		entry := &cnModelEntry{owner: live, scope: scope, key: key, ids: rows}
		cache.uid = a.UID
		cache.byUID[a.UID] = entry
		if len(rows) == 0 {
			log.Print("[models] cn catalog unavailable")
			entry.lastFail = time.Now()
			return
		}
		result = rows
		if restored {
			log.Printf("[models] cn catalog restored (%d models)", len(rows))
			return
		}
		if err := saveCNCatalog(path, scope, rows); err != nil {
			log.Print("[models] cn catalog persisted only in memory")
		}
		log.Printf("[models] cn catalog cached (%d models)", len(rows))
	})
	return result
}
