package scheduler

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"workbuddy2api/internal/auth"
	"workbuddy2api/internal/durablefs"
)

const DailyID = "workbuddy_daily"

// Generated and validated from the locked upstream workflow during prepare.
//
//go:embed daily_times.json
var scheduleData []byte

var dailyTimes = func() []string {
	var times []string
	if json.Unmarshal(scheduleData, &times) != nil || len(times) == 0 {
		panic("invalid Daily schedule")
	}
	return times
}()

type dailyState struct {
	query sync.Mutex
	sync.Mutex
	dir     string
	enabled bool
}

func (s *Scheduler) OpenDaily(dir string) error {
	s.daily.Lock()
	defer s.daily.Unlock()
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "enabled.json")
	enabled := false
	info, err := os.Lstat(path)
	switch {
	case os.IsNotExist(err):
	case err != nil:
		return err
	case !info.Mode().IsRegular() || info.Size() > 16:
		return errors.New("invalid Daily setting")
	default:
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		switch strings.TrimSpace(string(b)) {
		case "true":
			enabled = true
		case "false":
		default:
			return errors.New("invalid Daily setting")
		}
	}
	s.daily.dir, s.daily.enabled = dir, enabled
	return nil
}

func (s *Scheduler) SetDailyEnabled(enabled bool) error {
	s.daily.Lock()
	defer s.daily.Unlock()
	if s.daily.dir == "" {
		return errors.New("Daily unavailable")
	}
	b, _ := json.Marshal(enabled)
	if err := durablefs.Write(filepath.Join(s.daily.dir, "enabled.json"), b); err != nil {
		return err
	}
	s.daily.enabled = enabled
	return nil
}

func dailyNext(now time.Time) time.Time {
	now = now.In(cstZone)
	var next time.Time
	for _, clock := range dailyTimes {
		t, err := time.Parse("15:04", clock)
		if err != nil {
			panic("invalid Daily time")
		}
		at := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, cstZone)
		if !at.After(now) {
			at = at.AddDate(0, 0, 1)
		}
		if next.IsZero() || at.Before(next) {
			next = at
		}
	}
	return next
}

func (s *Scheduler) TaskCatalog(now time.Time) []TaskInfo {
	s.daily.Lock()
	defer s.daily.Unlock()
	task := TaskInfo{ID: DailyID, Enabled: s.daily.enabled, Times: append([]string(nil), dailyTimes...), Timezone: "Asia/Shanghai"}
	if task.Enabled {
		at := dailyNext(now)
		task.NextAt = &at
	}
	return []TaskInfo{task}
}

func (s *Scheduler) Run(ctx context.Context) {
	if s.cfg.Scheduled == nil {
		<-ctx.Done()
		return
	}
	for {
		at := dailyNext(time.Now())
		timer := time.NewTimer(time.Until(at))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			if s.TaskCatalog(at)[0].Enabled {
				s.cfg.Scheduled(ctx, DailyID, at)
			}
		}
	}
}

type progressKey struct{}

func WithProgress(ctx context.Context, publish func(AccountResult)) context.Context {
	return context.WithValue(ctx, progressKey{}, publish)
}

type dailyAccount struct {
	UID   string `json:"uid"`
	Token string `json:"token"`
}

// Never route conflicting metadata or globally disabled credentials to CN.
func dailyRealm(a *auth.Auth) string {
	realm := auth.ResolveRealm(a.RealmStored(), a.Domain)
	if realm != a.Realm() || (realm == "cn" && auth.ResolveRealm("", a.Domain) == "global") {
		return ""
	}
	return realm
}

func refreshFailureDetail(err error) string {
	if errors.Is(err, auth.ErrRefreshSave) {
		return "save_failed"
	}
	return "refresh_failed"
}

func (s *Scheduler) ExecuteTask(ctx context.Context, id string) (TaskResult, error) {
	return s.dailyAccounts(ctx, id, false)
}

// SnapshotDaily bypasses the runner, history, credential refresh and progress publication.
func (s *Scheduler) SnapshotDaily(ctx context.Context) (TaskResult, error) {
	if !s.daily.query.TryLock() {
		return TaskResult{}, errors.New("query in progress")
	}
	defer s.daily.query.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	return s.dailyAccounts(ctx, DailyID, true)
}

func (s *Scheduler) dailyAccounts(ctx context.Context, id string, inspect bool) (TaskResult, error) {
	result := TaskResult{Accounts: []AccountResult{}}
	s.daily.Lock()
	dir, enabled := s.daily.dir, s.daily.enabled
	s.daily.Unlock()
	if id != DailyID || (!enabled && !inspect) {
		return result, errors.New("task unavailable")
	}
	if s.cfg.Pool == nil {
		return result, ctx.Err()
	}
	emit := func(r AccountResult) {
		result.Accounts = append(result.Accounts, r)
		if publish, ok := ctx.Value(progressKey{}).(func(AccountResult)); ok && !inspect {
			publish(r)
		}
	}
	var runErr error
	// Snapshot each region immediately before its process starts.
	seen := map[string]bool{}
	for _, realm := range []string{"cn", "global"} {
		accounts := []dailyAccount{}
		type credential struct{ live, snapshot *auth.Auth }
		sent := map[string]credential{}
		for _, st := range s.cfg.Pool.List() {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			if seen[st.UID] {
				continue
			}
			a := s.cfg.Pool.AuthByUID(st.UID)
			if a == nil {
				continue
			}
			snap := a.Snapshot()
			region := dailyRealm(snap)
			if region != realm && (region == "cn" || region == "global") {
				continue
			}
			seen[st.UID] = true
			skip := ""
			switch {
			case st.Disabled:
				skip = "disabled"
			case snap.ActivationPending:
				skip = "pending_activation"
			case region != realm:
				skip = "ineligible"
			case strings.TrimSpace(snap.AccessToken) == "":
				skip = "no_credentials"
			}
			if skip != "" {
				emit(AccountResult{UID: st.UID, Status: "skipped", Detail: skip})
				continue
			}
			if !inspect && snap.NeedsRefresh(checkinRefreshSkew) && snap.RefreshToken != "" && s.cfg.Upstream != nil {
				err := s.cfg.Pool.RefreshAccount(a, snap, s.cfg.Upstream.RefreshToken)
				if err != nil {
					emit(AccountResult{UID: st.UID, Status: "failed", Detail: refreshFailureDetail(err)})
					continue
				}
				snap = a.Snapshot()
			}
			if s.cfg.Pool.AuthByUID(st.UID) != a || snap.ActivationPending || dailyRealm(snap) != realm {
				emit(AccountResult{UID: st.UID, Status: "skipped", Detail: "ineligible"})
				continue
			}
			sent[st.UID] = credential{a, snap}
			accounts = append(accounts, dailyAccount{st.UID, snap.AccessToken})
		}
		if len(accounts) == 0 {
			continue
		}
		report := func(r AccountResult) {
			if !inspect && r.Detail == "token_expired" {
				c := sent[r.UID]
				s.cfg.Pool.WithCurrent(c.live, func() {
					if c.live.MarkExpired(c.snapshot) != nil {
						r.Detail = "refresh_failed"
					}
				})
			}
			emit(r)
		}
		mode := realm
		if inspect {
			mode = "inspect-" + realm
		}
		if err := runDaily(ctx, repoRoot(), filepath.Join(dir, realm), mode, accounts, report); err != nil {
			runErr = err
		}
	}
	return result, runErr
}

// No command text, environment directives or credentials come from the UI.
func runDaily(ctx context.Context, root, dir, realm string, accounts []dailyAccount, emit func(AccountResult)) (err error) {
	remaining := map[string]bool{}
	for _, a := range accounts {
		remaining[a.UID] = true
	}
	defer func() {
		for _, a := range accounts {
			if remaining[a.UID] {
				r := AccountResult{UID: a.UID, Status: "unknown", Detail: "result_unconfirmed"}
				if err != nil {
					r.Status, r.Detail = "failed", "script_failed"
				}
				emit(r)
			}
		}
	}()
	if !strings.HasPrefix(realm, "inspect-") {
		if err = os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	cmd := exec.CommandContext(ctx, pythonCmd(), "-I", "-S", "-B", "-X", "utf8", "scripts/daily.py", realm)
	configureDesktopScript(cmd)
	cmd.Dir = root
	cmd.Env = []string{"WORKBUDDY_STATE_DIR=" + dir, "TZ=Asia/Shanghai"}
	for _, key := range []string{"SystemRoot", "WINDIR", "PATH", "TEMP", "TMP", "SSL_CERT_FILE"} {
		if v := os.Getenv(key); v != "" {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	payload, err := json.Marshal(accounts)
	if err != nil {
		return err
	}
	cmd.Stdin = bytes.NewReader(payload)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	scan := bufio.NewScanner(stdout)
	scan.Buffer(make([]byte, 4096), 1<<20)
	for scan.Scan() {
		r, ok := dailyEvent(scan.Bytes())
		if !ok || !remaining[r.UID] {
			continue
		}
		delete(remaining, r.UID)
		emit(r)
	}
	if scan.Err() != nil {
		cancel()
	}
	return errors.Join(scan.Err(), cmd.Wait())
}

var assignedID = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,160}$`)

func (r AccountResult) ValidProgress() bool {
	if len(r.Tasks) > 512 || len(r.Steps) > 128 {
		return false
	}
	for _, step := range r.Steps {
		if step.Name == "" || len(step.Name) > 240 || strings.IndexFunc(step.Name, unicode.IsControl) >= 0 {
			return false
		}
		switch step.Status {
		case "called", "skipped", "error", "unknown", "confirmed", "read", "claimed":
		default:
			return false
		}
	}
	ids := make(map[string]bool, len(r.Tasks))
	for _, t := range r.Tasks {
		if !assignedID.MatchString(t.ID) || ids[t.ID] || len(t.Name) > 240 || strings.IndexFunc(t.Name, unicode.IsControl) >= 0 {
			return false
		}
		ids[t.ID] = true
		switch t.Status {
		case "claimed", "completed", "accepted", "available", "not_accepted", "locked", "pending", "unknown":
		default:
			return false
		}
		for _, v := range []*int64{t.Current, t.Target, t.Reward, t.StreakDays} {
			if v != nil && (*v < 0 || *v > 1<<53-1) {
				return false
			}
		}
	}
	return (r.Done == nil || *r.Done >= 0) && (r.Total == nil || *r.Total >= 0) && (r.Done == nil || r.Total == nil || *r.Done <= *r.Total)
}

func dailyEvent(line []byte) (AccountResult, bool) {
	var e struct {
		Steps                              []ExecutionStep
		UID, Status, Detail                string
		Before, After, Reward, Done, Total *int64
		Tasks                              []AssignedTask
		TasksPartial                       bool `json:"tasks_partial"`
	}
	d := json.NewDecoder(bytes.NewReader(line))
	d.DisallowUnknownFields()
	if d.Decode(&e) != nil || d.Decode(new(any)) != io.EOF || e.UID == "" {
		return AccountResult{}, false
	}
	expected := map[string]string{"success": "daily_complete", "failed": "daily_failed", "skipped": "daily_skipped", "unknown": "result_unconfirmed"}
	if detail, ok := expected[e.Status]; !ok || (detail != e.Detail && !(e.Status == "failed" && e.Detail == "token_expired")) {
		return AccountResult{}, false
	}
	r := AccountResult{UID: e.UID, Status: e.Status, Detail: e.Detail, Reward: e.Reward, Done: e.Done, Total: e.Total, Steps: e.Steps, Tasks: e.Tasks, TasksPartial: e.TasksPartial}
	for _, v := range []*int64{e.Before, e.After, e.Reward} {
		if v != nil && *v < 0 {
			return AccountResult{}, false
		}
	}
	now := time.Now().UTC()
	if e.Before != nil {
		r.Before = &Balance{Value: *e.Before, ObservedAt: now}
	}
	if e.After != nil {
		r.After = &Balance{Value: *e.After, ObservedAt: now}
	}
	return r, r.ValidProgress()
}
