package pool

import (
	"testing"
	"time"

	"workbuddy2api/internal/auth"
)

func TestModelBusyExpiryAndFallback(t *testing.T) {
	p := New("")
	defer p.Close()
	p.Add(&auth.Auth{UID: "u", AccessToken: "a", ExpiresAt: 9999999999})
	p.SetSoftRateMax(time.Minute)
	start := time.Now()
	until := p.CooldownModelBusy("u", "fast", time.Hour)
	if until.Before(start.Add(time.Minute)) || until.After(time.Now().Add(time.Minute)) {
		t.Fatalf("uncapped deadline: %v", until)
	}
	if !p.CooldownModelBusy("u", "fast", time.Second).Equal(until) {
		t.Fatal("late response shortened active cooldown")
	}
	if !p.ModelBusyUntil("fast", "global").IsZero() || !p.ModelBusyUntil("fast", "cn").Equal(until) {
		t.Fatal("deadline leaked across realms")
	}
	p.CooldownModelBusy("u", "slow", time.Minute)
	if len(p.AvailableUIDsForModelRealm("fast", "cn")) != 0 || len(p.AvailableUIDsForModelRealm("other", "cn")) != 1 {
		t.Fatal("incorrect model availability")
	}
	p.mu.Lock()
	p.byUID["u"].modelCooldowns["fast"] = modelCooldown{Busy: true, Until: time.Now().Add(-time.Second)}
	p.mu.Unlock()
	if p.PickExcludingForRealm(nil, "fast", "cn") == nil || !p.ModelBusyUntil("fast", "cn").IsZero() {
		t.Fatal("expired cooldown still in effect")
	}
	p.SetBreaker(1, time.Hour, time.Hour)
	p.NoteError("u")
	if p.PickExcludingForRealm(nil, "slow", "cn") != nil || p.PickExcludingForRealm(nil, "other", "cn") == nil {
		t.Fatal("fallback must respect model cooldowns")
	}
}

func TestModelBusyPreservesQuotaFallback(t *testing.T) {
	p := New("")
	defer p.Close()
	p.Add(&auth.Auth{UID: "u"})
	p.SetBreaker(1, time.Hour, time.Hour)
	p.CooldownModelBusy("u", "fast", time.Minute)
	p.CooldownSoftForModel("u", time.Minute, time.Now().Add(time.Hour), "quota", "6004")
	if p.PickExcludingForRealm(nil, "fast", "cn") != nil {
		t.Fatal("fallback bypassed 14003")
	}
	if p.PickExcludingForRealm(nil, "quota", "cn") == nil {
		t.Fatal("14003 changed the existing 6004 breaker fallback")
	}
}
