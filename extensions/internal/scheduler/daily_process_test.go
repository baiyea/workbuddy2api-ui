package scheduler

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"workbuddy2api/internal/auth"
	"workbuddy2api/internal/pool"
)

func dailyFixture(t *testing.T, script string) string {
	t.Helper()
	if _, err := exec.LookPath(pythonCmd()); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "scripts"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "daily.py"), []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestDailyRegionsAndPipe(t *testing.T) {
	root := dailyFixture(t, `import json,os,sys
region=sys.argv[1]
acc,=json.load(sys.stdin)
assert acc==dict(uid=region,token="short-"+region)
assert "WB2A_ADMIN_KEY" not in os.environ and "WORKBUDDY_TOKEN" not in os.environ
if region=="cn": sys.exit(1)
print('{"uid":"global","status":"success","detail":"secret"}')
print('{"uid":"cn","status":"success","detail":"daily_complete"}')
print('{"uid":"global","status":"success","detail":"daily_complete","reward":0,"done":0,"total":1}')
print('{"uid":"global","status":"success","detail":"daily_complete","reward":777}')
`)
	t.Chdir(root)
	t.Setenv("WB2A_ADMIN_KEY", "secret")
	t.Setenv("WORKBUDDY_TOKEN", "secret")
	p := pool.New("")
	defer p.Close()
	p.SyncToDir([]*auth.Auth{
		{UID: "cn", AccessToken: "short-cn", RefreshToken: "secret"},
		{UID: "global", Domain: "www.workbuddy.ai", AccessToken: "short-global"},
		{UID: "pending", AccessToken: "blocked", ActivationPending: true},
		{UID: "disabled", AccessToken: "blocked"},
	})
	p.Disable("disabled", "fixture")
	s := New(Config{Pool: p})
	if err := s.OpenDaily(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDailyEnabled(true); err != nil {
		t.Fatal(err)
	}
	progress := map[string]AccountResult{}
	ctx := WithProgress(context.Background(), func(a AccountResult) { progress[a.UID] = a })
	r, err := s.ExecuteTask(ctx, DailyID)
	if err == nil || len(r.Accounts) != 4 || progress["cn"].Status != "failed" || progress["disabled"].Status != "skipped" || progress["pending"].Status != "skipped" {
		t.Fatal(r, err)
	}
	g := progress["global"]
	if g.Status != "success" || g.Reward == nil || *g.Reward != 0 || g.Done == nil || *g.Done != 0 || r.Log != "" {
		t.Fatal(r)
	}
}

func TestDailyCancellationAfterProgress(t *testing.T) {
	root := dailyFixture(t, `import time
print('{"uid":"u","status":"unknown","detail":"result_unconfirmed"}',flush=True)
time.sleep(60)
`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	seen := false
	err := runDaily(ctx, root, t.TempDir(), "cn", []dailyAccount{{"u", "short"}}, func(r AccountResult) {
		seen = r.Status == "unknown" && r.Reward == nil && ctx.Err() == nil
		cancel()
	})
	if err == nil || !seen {
		t.Fatal(err)
	}
}

func TestDailyRejectsConflictingRealm(t *testing.T) {
	a, err := auth.Parse([]byte(`{"auth":{"accessToken":"test","realm":"cn","domain":"www.workbuddy.ai"},"account":{"uid":"u"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if dailyRealm(a) != "" {
		t.Fatal("conflicting credentials must not go to either region")
	}
}

func TestDailyRejectedTokenDoesNotExpireNewAuthorization(t *testing.T) {
	a := &auth.Auth{UID: "u", FilePath: filepath.Join(t.TempDir(), "workbuddy-u.json"), AccessToken: "old", ExpiresAt: 4102444800}
	snapshot := a.Snapshot()
	a.AccessToken = "new"
	if err := a.MarkExpired(snapshot); err != nil || a.NeedsRefresh(0) {
		t.Fatal("stale token affected new authorization", err)
	}
	if err := a.MarkExpired(a.Snapshot()); err != nil || !a.NeedsRefresh(0) {
		t.Fatal(err)
	}
	content, err := os.ReadFile(a.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := auth.Parse(content)
	if err != nil || !saved.NeedsRefresh(0) || saved.AccessToken != "new" {
		t.Fatal("expiry not persisted", err)
	}
}

func TestDailyScheduleAfterEnabling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		events := make(chan time.Time, 3)
		s := New(Config{Scheduled: func(_ context.Context, id string, at time.Time) {
			if id != DailyID {
				panic(id)
			}
			events <- at
		}})
		if err := s.OpenDaily(t.TempDir()); err != nil {
			t.Fatal(err)
		}
		go s.Run(ctx)
		synctest.Wait()
		time.Sleep(24 * time.Hour)
		if len(events) > 0 {
			t.Fatal("disabled run")
		}
		if err := s.SetDailyEnabled(true); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 3; i++ {
			want := s.TaskCatalog(time.Now())[0].NextAt
			got := <-events
			if !got.Equal(*want) {
				t.Fatal(got, want)
			}
			t.Log(got)
		}
	})
}

func TestDailyExpiredEventMarksCredentials(t *testing.T) {
	root := dailyFixture(t, `import sys, json
acc,=json.load(sys.stdin)
print(json.dumps(dict(uid=acc['uid'],status='failed',detail='token_expired')))
`)
	t.Chdir(root)
	p := pool.New("")
	defer p.Close()
	a := &auth.Auth{UID: "mock", AccessToken: "dummy", RefreshToken: "dummy-refresh", ExpiresAt: 4102444800, FilePath: filepath.Join(root, "workbuddy-mock.json")}
	p.SyncToDir([]*auth.Auth{a})
	s := New(Config{Pool: p})
	if err := s.OpenDaily(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDailyEnabled(true); err != nil {
		t.Fatal(err)
	}
	result, err := s.ExecuteTask(context.Background(), DailyID)
	if err != nil || len(result.Accounts) != 1 || result.Accounts[0].Detail != "token_expired" || !a.NeedsRefresh(0) {
		t.Fatal(err, result)
	}
}
