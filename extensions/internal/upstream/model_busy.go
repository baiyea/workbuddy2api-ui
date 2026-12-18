package upstream

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Only inspect verdict fields. An ID, a message or extError.code can also contain 14003.
func busyFields(body string) (code int64, retry time.Duration) {
	var root map[string]any
	if json.Unmarshal([]byte(body), &root) != nil {
		return 0, 0
	}
	errObj, _ := root["error"].(map[string]any)
	errData, _ := errObj["data"].(map[string]any)
	data, _ := root["data"].(map[string]any)
	found := false
	for _, obj := range []map[string]any{root, errData, errObj, data} {
		if !found {
			code, found = busyInteger(obj["code"])
		}
		if retry == 0 {
			seconds, _ := busyInteger(obj["retry_after"])
			retry = busySeconds(seconds)
		}
	}
	return code, retry
}

func busyInteger(value any) (int64, bool) {
	switch v := value.(type) {
	case float64:
		return int64(v), float64(int64(v)) == v
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n, err == nil
	}
	return 0, false
}

func busySeconds(seconds int64) time.Duration {
	if seconds <= 0 || seconds > int64((1<<63-1)/time.Second) {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

func modelBusyDelay(header, body string, now time.Time) time.Duration {
	if n, ok := busyInteger(header); ok && busySeconds(n) > 0 {
		return busySeconds(n)
	}
	if at, err := http.ParseTime(header); err == nil && at.After(now) {
		return at.Sub(now)
	}
	if _, delay := busyFields(body); delay > 0 {
		return delay
	}
	return 2 * time.Minute
}
