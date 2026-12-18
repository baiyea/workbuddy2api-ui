package pool

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"workbuddy2api/internal/auth"
	"workbuddy2api/internal/upstream"
)

func TestRefreshAccountCountsOneSessionFailurePerFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := New("")
		defer p.Close()
		a := &auth.Auth{UID: "user", AccessToken: "old", RefreshToken: "rt"}
		p.Add(a)
		var calls atomic.Int32
		block := make(chan struct{})
		refresh := func(*auth.Auth) error {
			calls.Add(1)
			<-block
			return &upstream.Error{Kind: upstream.ErrSessionDead, Status: 401}
		}
		for range 4 {
			go func() {
				if p.RefreshAccount(a, a.Snapshot(), refresh) == nil {
					t.Error("lost rejection")
				}
			}()
		}
		synctest.Wait()
		close(block)
		synctest.Wait()
		if calls.Load() != 1 || p.byUID[a.UID].sessionDeadFails != 1 || p.byUID[a.UID].disabled {
			t.Fatalf("requests=%d counted=%d", calls.Load(), p.byUID[a.UID].sessionDeadFails)
		}
	})
}

func TestRefreshAccount(t *testing.T) {
	for _, scenario := range []string{"shared", "remove", "reauthorize", "persist-failed", "replaced", "late-error", "expiry-marker"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			p := New("")
			defer p.Close()
			a := &auth.Auth{UID: "u", AccessToken: "old", RefreshToken: "same", ExpiresAt: 500, FilePath: filepath.Join(dir, "workbuddy-u.json")}
			if err := p.Install(a); err != nil {
				t.Fatal(err)
			}
			before := a.Snapshot()
			release, started := make(chan struct{}), make(chan struct{})
			var calls atomic.Int32
			refresh := func(next *auth.Auth) error {
				if calls.Add(1) == 1 {
					close(started)
				}
				<-release
				next.AccessToken = "renewed"
				next.ExpiresAt = 9999999999
				if scenario == "late-error" {
					return errors.New("stale error")
				}
				return nil
			}
			done := make(chan error, 2)
			run := func() { done <- p.RefreshAccount(a, before, refresh) }
			go run()
			<-started
			var changeErr error
			want := "old"
			switch scenario {
			case "expiry-marker":
				changeErr = a.MarkExpired(before)
				want = "renewed"
			case "shared":
				go run()
				want = "renewed"
			case "remove":
				changeErr = p.Remove(dir, "u", "cn")
			case "replaced":
				p.Add(&auth.Auth{UID: "u", AccessToken: "other"})
			case "reauthorize", "late-error":
				changeErr = p.Install(&auth.Auth{UID: "u", AccessToken: "new-login", RefreshToken: "same", ExpiresAt: 9999999999})
				want = "new-login"
			case "persist-failed":
				changeErr = os.Mkdir(a.FilePath+".tmp", 0700)
			}
			close(release)
			if changeErr != nil {
				t.Fatal(changeErr)
			}
			err := <-done
			if scenario == "shared" {
				if e := <-done; e != nil || calls.Load() != 1 {
					t.Fatalf("second refresh %v calls=%d", e, calls.Load())
				}
			}
			bad := scenario == "remove" || scenario == "replaced" || scenario == "persist-failed"
			if (err != nil) != bad {
				t.Fatalf("refresh error %v", err)
			}
			if a.Snapshot().AccessToken != want {
				t.Fatal("updated live authorization incorrectly")
			}
			raw, err := os.ReadFile(before.FilePath)
			if scenario == "remove" {
				if !os.IsNotExist(err) {
					t.Fatal("removed file recreated")
				}
				return
			}
			saved, parseErr := auth.Parse(raw)
			if err != nil || parseErr != nil || saved.AccessToken != want {
				t.Fatal("unexpected persisted credential")
			}
		})
	}
}
