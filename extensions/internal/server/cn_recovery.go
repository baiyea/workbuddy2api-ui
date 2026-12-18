package server

import (
	"context"
	"errors"
	"io"
	"net/http"

	"workbuddy2api/internal/auth"
	"workbuddy2api/internal/upstream"
)

var errReauthorize = errors.New("WorkBuddy 会话续期被拒绝，请在账号管理中重新授权。")

func renewalRejected(err error) bool {
	var ue *upstream.Error
	return errors.As(err, &ue) && (ue.Kind == upstream.ErrSessionDead || ue.Status == http.StatusUnauthorized || ue.Status == http.StatusForbidden)
}

func (h *Handler) chatWithRecovery(ctx context.Context, a *auth.Auth, body []byte, ip string, meta upstream.ChatMeta, allowRefresh bool) (*auth.Auth, io.ReadCloser, int, []byte, error) {
	up := h.cfg.Upstream
	before := a.Snapshot()
	rc, status, raw, err := up.ChatStreamContext(ctx, before, body, ip, meta)
	if !allowRefresh || err != nil || status != http.StatusUnauthorized || upstream.Classify(status, string(raw)) != upstream.ErrGatewayAuth || ctx.Err() != nil {
		return before, rc, status, raw, err
	}
	// No bytes have reached the client. Never refresh solely on a gateway page.
	if !up.CNAccessRejected(ctx, before) || ctx.Err() != nil {
		return before, rc, status, raw, err
	}
	if renewal := h.cfg.Pool.RefreshAccount(a, before, up.RefreshToken); renewal != nil {
		if errors.Is(renewal, auth.ErrRefreshSave) {
			return before, nil, 0, nil, renewal
		}
		if renewalRejected(renewal) {
			return before, nil, 0, nil, errReauthorize
		}
		return before, rc, status, raw, err
	}
	next := a.Snapshot()
	if next.AccessToken == before.AccessToken || next.ActivationPending || ctx.Err() != nil || h.cfg.Pool.AuthByUID(a.UID) != a {
		return before, rc, status, raw, err
	}
	// One retry after a verified rotation. No recursion or stream replay.
	rc, status, raw, err = up.ChatStreamContext(ctx, next, body, ip, meta)
	return next, rc, status, raw, err
}
