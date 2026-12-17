// Package anthropic authenticates Messages requests and uses the shared converter.
package anthropic

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/relaykit/types"
	"workbuddy2api/internal/protocol"
)

type conversationKey struct{}

// WithConversation accepts a validated ID from authenticated internal callers only.
func WithConversation(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, conversationKey{}, id)
}

func writeError(w http.ResponseWriter, code int, message string) {
	protocol.WriteError(w, code, message, types.RelayFormatClaude)
}

// Every supplied credential must match the same model key. Never fall back
// to another header when one is malformed, duplicated or stale.
func authenticated(headers http.Header, apiKey string) bool {
	keys, auth := headers.Values("x-api-key"), headers.Values("Authorization")
	if apiKey == "" || len(keys)+len(auth) == 0 || len(keys) > 1 || len(auth) > 1 {
		return false
	}
	expected := sha256.Sum256([]byte(apiKey))
	matches := func(key string) bool {
		supplied := sha256.Sum256([]byte(key))
		return subtle.ConstantTimeCompare(expected[:], supplied[:]) == 1
	}
	if len(keys) == 1 && !matches(keys[0]) {
		return false
	}
	if len(auth) == 1 {
		scheme, key, ok := strings.Cut(auth[0], " ")
		return ok && strings.EqualFold(scheme, "Bearer") && matches(key)
	}
	return true
}

// New intercepts only /v1/messages; existing OpenAI routes remain untouched.
func New(next http.Handler, apiKey string, maxBodyBytes int64) http.Handler {
	if maxBodyBytes <= 0 {
		maxBodyBytes = 8 << 20
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeError(w, 405, "仅支持 POST 请求")
			return
		}
		if !authenticated(r.Header, apiKey) {
			writeError(w, 401, "API Key 无效")
			return
		}
		version := r.Header.Get("anthropic-version")
		if len(r.Header.Values("anthropic-version")) != 1 || (version != "2023-06-01" && version != protocol.ClaudeVersion2026) {
			writeError(w, 400, "anthropic-version 必须为 2023-06-01 或 2026-10-21，且只能出现一次")
			return
		}
		if _, beta := r.Header[http.CanonicalHeaderKey("anthropic-beta")]; beta {
			writeError(w, 400, "anthropic-beta 请求头不受支持，请在客户端移除")
			return
		}
		if r.URL.RawQuery != "" || r.URL.ForceQuery {
			writeError(w, 400, "不支持查询参数")
			return
		}
		if r.Header.Get("Content-Encoding") != "" {
			writeError(w, 400, "不支持 Content-Encoding 压缩请求体")
			return
		}
		id, _ := r.Context().Value(conversationKey{}).(string)
		protocol.Serve(w, r, next, apiKey, maxBodyBytes, types.RelayFormatClaude, id)
	})
}
