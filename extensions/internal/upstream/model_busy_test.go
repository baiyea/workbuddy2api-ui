package upstream

import (
	"net/http"
	"testing"
	"time"
)

func TestModelBusyRetryAfter(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	for _, tc := range []struct {
		header, body string
		seconds      int
	}{
		{now.Add(42 * time.Second).Format(http.TimeFormat), `{"code":14003,"retry_after":18}`, 42},
		{"invalid", `{"error":{"code":14003,"retry_after":"7"}}`, 7},
		{"", `{"code":14003}`, 120},
		{"-1", `{"code":14003,"retry_after":99999999999999}`, 120},
	} {
		if got := modelBusyDelay(tc.header, tc.body, now); got != time.Duration(tc.seconds)*time.Second {
			t.Errorf("delay=%v want %ds", got, tc.seconds)
		}
	}
}

func TestModelBusyClassification(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{429, `{"code":14003,"msg":"too many requests"}`, "model_busy"},
		{400, `{"error":{"data":{"code":"14003"}}}`, "model_busy"},
		{429, `{"error":{"code":14003}}`, "model_busy"},
		{429, `{"data":{"code":"14003"}}`, "model_busy"},
		{429, `{"code":6004,"error":{"data":{"code":14003}}}`, "soft_rate"},
		{429, `{"code":140030,"msg":"14003","extError":{"code":14003}}`, "soft_rate"},
		{429, `{"requestId":14003,"error":"too many requests"}`, "soft_rate"},
		{402, `{"code":14003}`, "hard_credit"},
		{429, `{"code":14003,"msg":"insufficient credit"}`, "hard_credit"},
	} {
		if got := Classify(tc.status, tc.body).String(); got != tc.want {
			t.Errorf("%d %s: got %s, want %s", tc.status, tc.body, got, tc.want)
		}
	}
}
