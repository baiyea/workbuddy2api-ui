package scheduler

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestDailyOnlyCatalog(t *testing.T) {
	s := New(Config{})
	tasks := s.TaskCatalog(time.Now())
	if len(tasks) != 1 || tasks[0].ID != "workbuddy_daily" || tasks[0].Enabled || tasks[0].NextAt != nil {
		t.Fatal(tasks)
	}
	for _, id := range []string{"checkin", "travel", "activity", "keepalive", "school", "cat", "workbuddy_daily"} {
		if _, err := s.ExecuteTask(context.Background(), id); err == nil {
			t.Fatalf("unexpected execution: %s", id)
		}
	}
}

func TestDailySwitchAndClock(t *testing.T) {
	dir := t.TempDir()
	s := New(Config{})
	if err := s.OpenDaily(dir); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDailyEnabled(true); err != nil {
		t.Fatal(err)
	}
	s = New(Config{})
	if err := s.OpenDaily(dir); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 15, 37, 0, 0, time.UTC)
	task := s.TaskCatalog(now)[0]
	if !task.Enabled || !reflect.DeepEqual(task.Times, []string{"07:17", "12:17", "23:37"}) || !task.NextAt.Equal(now.Add(7*time.Hour+40*time.Minute)) {
		t.Fatal(task)
	}
	if err := s.SetDailyEnabled(false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "enabled.json"), []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := New(Config{}).OpenDaily(dir); err == nil {
		t.Fatal("corrupt state accepted")
	}
}

func TestDailyTaskRows(t *testing.T) {
	base := `{"uid":"u","status":"success","detail":"daily_complete","tasks":[`
	row := `{"id":"growth:a","name":"资料库","status":"claimed","current":0,"target":1,"reward":null}`
	got, ok := dailyEvent([]byte(base + row + `]}`))
	if !ok || len(got.Tasks) != 1 || *got.Tasks[0].Current != 0 || got.Tasks[0].Reward != nil {
		t.Fatal(got)
	}
	for _, bad := range []string{row + "," + row, `{"id":"a","status":"claimed","reward":-1}`, `{"id":"a","status":"secret"}`} {
		if _, ok := dailyEvent([]byte(base + bad + `]}`)); ok {
			t.Fatal("invalid row accepted")
		}
	}
}
