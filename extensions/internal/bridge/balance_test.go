package bridge

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"workbuddy2api/internal/auth"
	"workbuddy2api/internal/pool"
	"workbuddy2api/internal/upstream"
)

func TestCNBalanceExplicitAndGrantBound(t *testing.T) {
	const path = "/internal/v1/accounts/balance"
	const body = `{"uid":"one","realm":"cn"}`
	owner := strings.Repeat("o", 32)
	for _, mode := range []string{"known", "zero", "cycleZero", "missing", "empty", "invalid", "rejected", "redirect", "replaced", "foreign"} {
		t.Run(mode, func(t *testing.T) {
			p := pool.New("")
			defer p.Close()
			a := &auth.Auth{UID: "one", Domain: "www.codebuddy.cn", AccessToken: "old", ExpiresAt: 9999999999}
			if mode == "foreign" {
				a.Domain = "www.workbuddy.ai"
			}
			p.Add(a)
			p.SetCredits("one", 42)
			var calls atomic.Int32
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if !strings.HasSuffix(r.URL.Path, "/get-user-resource") || r.Header.Get("Authorization") != "Bearer old" {
					t.Error("wrong billing request")
				}
				switch mode {
				case "redirect":
					if calls.Load() == 1 {
						http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
						return
					}
				case "empty":
					fmt.Fprint(w, `{"code":0,"data":{"Response":{"Data":{"Accounts":[]}}}}`)
					return
				case "cycleZero":
					fmt.Fprint(w, `{"code":0,"data":{"Response":{"Data":{"Accounts":[{"CycleCapacityRemain":0}]}}}}`)
					return
				case "missing":
					fmt.Fprint(w, `{"code":0,"data":{}}`)
					return
				case "invalid":
					fmt.Fprint(w, `{"code":0,"data":{"Response":{"Data":{"Accounts":[{}]}}}}`)
					return
				case "rejected":
					http.Error(w, "private-rejection", 401)
					return
				case "replaced":
					p.Add(&auth.Auth{UID: "one", AccessToken: "different", ExpiresAt: 9999999999})
				case "zero":
					fmt.Fprint(w, `{"code":0,"data":{"Response":{"Data":{"Accounts":[{"CapacityRemain":0}]}}}}`)
					return
				}
				fmt.Fprint(w, `{"code":0,"data":{"Response":{"Data":{"Accounts":[{"CapacityRemain":99}]}}}}`)
			}))
			defer ts.Close()
			up := upstream.New()
			up.HTTP, up.BillingBaseCN = ts.Client(), ts.URL
			h := newTestBridge(Config{Pool: p, Upstream: up})
			if rr := bridgeRequest(h, "POST", path, body, ""); rr.Code != 400 && rr.Code != 403 {
				t.Fatalf("owner status=%d", rr.Code)
			}
			rr := bridgeRequest(h, "POST", path, body, owner)
			st, _ := p.Status("one")
			want, credits, n := 502, int64(42), int32(1)
			switch mode {
			case "known":
				want, credits = 200, 99
			case "zero", "cycleZero":
				want, credits = 200, 0
			case "replaced":
				want = 409
			case "foreign":
				want, n = 409, 0
			}
			if calls.Load() != n || rr.Code != want || st.Credits != credits || strings.Contains(rr.Body.String(), "private-rejection") || st.Disabled || st.Cooling {
				t.Fatalf("status=%d credits=%d calls=%d", rr.Code, st.Credits, calls.Load())
			}
		})
	}
}
