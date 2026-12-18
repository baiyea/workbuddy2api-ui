package upstream

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"workbuddy2api/internal/auth"
)

func TestCNGrantIsolation(t *testing.T) {
	t.Run("disabled-global", func(t *testing.T) {
		old := auth.GlobalEnabled()
		auth.SetGlobalEnabled(false)
		defer auth.SetGlobalEnabled(old)
		called := 0
		c := testClient(func(*http.Request) (*http.Response, error) { called++; return jsonResp(401, "denied"), nil })
		a := &auth.Auth{UID: "u", Domain: "www.workbuddy.ai", AccessToken: "old"}
		c.ChatStream(a, []byte(`{"model":"sample","messages":[]}`), "", ChatMeta{})
		c.FetchModels(a)
		if called != 0 {
			t.Fatalf("sent disabled credential %d times", called)
		}
	})
	t.Run("conflict", func(t *testing.T) {
		a, err := auth.Parse([]byte(`{"uid":"user","accessToken":"test","realm":"cn","domain":"www.workbuddy.ai"}`))
		if err != nil {
			t.Fatal(err)
		}
		c := testClient(func(*http.Request) (*http.Response, error) { t.Fatal("sent conflicting credential"); return nil, nil })
		c.GlobalEnabled = true
		c.FetchModels(a)
	})
	t.Run("stale-effort", func(t *testing.T) {
		var body string
		c := testClient(func(r *http.Request) (*http.Response, error) {
			if r.Method == "GET" {
				return jsonResp(200, `{"code":0,"data":{"models":[{"id":"sample","reasoning":{"supportedEfforts":["high"]}}],"agents":[{"name":"cli","models":["sample"]}]}}`), nil
			}
			data, _ := io.ReadAll(r.Body)
			body = string(data)
			return jsonResp(400, "no"), nil
		})
		a := &auth.Auth{UID: "u", AccessToken: "old"}
		models, err := c.FetchModels(a)
		if err != nil || len(models[0].Efforts) == 0 {
			t.Fatal("fixture", err)
		}
		for _, token := range []string{"old", "new"} {
			a.AccessToken = token
			c.ChatStream(a, []byte(`{"model":"sample","reasoning_effort":"low","messages":[]}`), "", ChatMeta{})
			if strings.Contains(body, `"reasoning_effort":"high"`) != (token == "old") {
				t.Errorf("wrong effort for %s: %s", token, body)
			}
		}
	})
}
