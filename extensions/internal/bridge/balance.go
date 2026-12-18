package bridge

import (
	"context"
	"net/http"
	"time"

	"workbuddy2api/internal/auth"
	"workbuddy2api/internal/oauth"
)

// Only the explicit owner-bound action reads CN billing. Never sign in,
// refresh a grant, or change account health in response to a balance error.
func (h *handler) queryCNBalance(w http.ResponseWriter, r *http.Request) {
	var target struct {
		UID   string `json:"uid"`
		Realm string `json:"realm"`
	}
	if !decodeJSON(w, r, &target) {
		return
	}
	if target.Realm != "cn" || !oauth.ValidUID(target.UID) {
		bridgeError(w, 400, "请选择国内账号")
		return
	}
	p := h.cfg.Pool
	if p == nil || h.cfg.Upstream == nil {
		bridgeError(w, 503, "账号服务尚未就绪")
		return
	}
	a := p.AuthByUID(target.UID)
	if a == nil {
		bridgeError(w, 404, "账号已移除")
		return
	}
	snap := a.Snapshot()
	if auth.ResolveRealm(snap.RealmStored(), snap.Domain) != "cn" || snap.IsGlobal() || snap.ActivationPending || snap.AccessToken == "" {
		bridgeError(w, 409, "账号版本或授权状态已变化，请刷新后重试")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	remain, err := h.cfg.Upstream.QueryBalanceContext(ctx, snap)
	if err != nil || ctx.Err() != nil {
		bridgeError(w, 502, "未能确认余额，已保留原有记录")
		return
	}
	updated := false
	p.WithCurrentGrant(a, snap, func() { p.SetCredits(snap.UID, remain); updated = true })
	if !updated {
		bridgeError(w, 409, "授权已变化，请刷新后重试")
		return
	}
	writeJSON(w, 200, map[string]int64{"credits": remain})
}
