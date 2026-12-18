package pool

import (
	"errors"
	"workbuddy2api/internal/auth"
)

type refreshFlight struct {
	before *auth.Auth
	done   chan struct{}
	err    error
}

// RefreshAccount shares a refresh across chat and scheduled work for the same
// grant. Never hold membership, pool or credential locks across network I/O.
func (p *Pool) RefreshAccount(a, before *auth.Auth, refresh func(*auth.Auth) error) error {
	p.mu.Lock()
	e := p.byUID[before.UID]
	if e == nil || e.a != a {
		p.mu.Unlock()
		return ErrAccountMissing
	}
	if !a.Snapshot().SameGrant(before) {
		p.mu.Unlock()
		return nil
	}
	if active := p.refreshing[a]; active != nil && active.before.SameGrant(before) {
		p.mu.Unlock()
		<-active.done
		return active.err
	}
	if p.refreshing == nil {
		p.refreshing = make(map[*auth.Auth]*refreshFlight)
	}
	flight := &refreshFlight{before: before, done: make(chan struct{})}
	p.refreshing[a] = flight
	p.mu.Unlock()

	next := before.Snapshot()
	err := refresh(next)
	p.membership.Lock()
	defer p.membership.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if current := p.byUID[before.UID]; current == nil || current.a != a {
		flight.err = ErrAccountMissing
	} else {
		flight.err = a.FinishRefresh(before, next, err)
		var rejected interface{ SessionDead() bool }
		if flight.err == nil {
			current.sessionDeadFails = 0
		} else if errors.As(flight.err, &rejected) && rejected.SessionDead() {
			p.noteSessionDeadLocked(current)
		}
	}
	if p.refreshing[a] == flight {
		delete(p.refreshing, a)
	}
	close(flight.done)
	return flight.err
}
