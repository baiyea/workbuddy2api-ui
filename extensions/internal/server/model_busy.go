package server

import (
	"math"
	"net/http"
	"strconv"
	"time"
)

func writeModelBusy(w http.ResponseWriter, until time.Time) {
	seconds := max(1, int64(math.Ceil(time.Until(until).Seconds())))
	w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
	writeOpenAIError(w, http.StatusTooManyRequests, "model_busy", "当前模型繁忙，请稍后重试或切换其他模型。")
}
