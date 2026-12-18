package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"workbuddy2api/internal/upstream"
)

func TestCNFallbackCatalog(t *testing.T) {
	h := NewHandler(Config{Pool: testPoolWith(), Upstream: upstream.New()})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/models: HTTP %d", rec.Code)
	}
	var resp struct {
		Data []struct {
			ID      string `json:"id"`
			Context int    `json:"context_length"`
			Output  int    `json:"max_output_tokens"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"fast-model", "balanced-model", "deep-model", "hy4std", "hy4flash-free", "hy4flash",
		"deepseek-v4.1-flash", "minimax-m4", "minimax-m4-highspeed", "glm-5.4", "glm-5.3",
		"glm-5.3-flash", "glm-5.2", "space-bunny", "minimax-m3.1-flash", "kimi-k3.1-pro",
		"kimi-k3-1", "kimi-k2.8-preview", "deepseek-v4-pro", "step-5", "mimo-v2.6-pro",
		"hy4flashctrl", "hy4flashdev-exp1", "hy4flashdev-exp2",
	}
	if len(resp.Data) != len(want) {
		t.Fatalf("CN fallback returned %d models, want %d", len(resp.Data), len(want))
	}
	for i, m := range resp.Data {
		if m.ID != "cn:"+want[i] {
			t.Errorf("model %d = %q, want cn:%s", i, m.ID, want[i])
		}
		if m.Context <= 0 || m.Output <= 0 {
			t.Errorf("missing token limits for %s", m.ID)
		}
		if m.ID == "cn:glm-5.4" && (m.Context != 300000 || m.Output != 32768) {
			t.Errorf("unexpected GLM-5.4 limits: %+v", m)
		}
	}
}
