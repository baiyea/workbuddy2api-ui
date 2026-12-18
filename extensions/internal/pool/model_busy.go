package pool

import "time"

// CooldownModelBusy records 14003 without feeding the account breaker or soft backoff.
func (p *Pool) CooldownModelBusy(uid, model string, delay time.Duration) time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	until := now.Add(min(delay, p.softRateMaxOr()))
	e := p.byUID[uid]
	if e == nil || e.disabled || e.a.PendingActivation() || model == "" || delay <= 0 {
		return until
	}
	e.pruneExpiredModelCooldowns(now)
	if old, ok := e.modelCooldowns[model]; ok && old.Until.After(until) {
		return old.Until
	}
	if e.modelCooldowns == nil {
		e.modelCooldowns = make(map[string]modelCooldown)
	}
	e.modelCooldowns[model] = modelCooldown{Until: until, Reason: "14003 model busy", Busy: true}
	return until
}

// ModelBusyUntil returns the earliest retry for an otherwise healthy account
// when routing found no candidate for this model in the requested realm.
func (p *Pool) ModelBusyUntil(model, realm string) time.Time {
	p.mu.RLock()
	defer p.mu.RUnlock()
	now := time.Now()
	var earliest time.Time
	for _, e := range p.byUID {
		mc := e.modelCooldowns[model]
		if !mc.Busy || !mc.Until.After(now) || (realm != "" && e.a.Realm() != realm) || !e.healthy(now) {
			continue
		}
		if earliest.IsZero() || mc.Until.Before(earliest) {
			earliest = mc.Until
		}
	}
	return earliest
}
