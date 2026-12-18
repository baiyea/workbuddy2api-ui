package server

import "workbuddy2api/internal/upstream"

// WorkBuddy CN 5.12.3（2026-12-17）cli 模型，按官方目录顺序，仅在动态目录不可用时使用。
// 优先使用默认上下文长度，未声明时使用 maxInputTokens。输出上限取 maxOutputTokens。
var staticModels = []upstream.ModelInfo{
	{ID: "fast-model", ContextWindow: 300000, MaxTokens: 48000, SupportsImages: true},
	{ID: "balanced-model", ContextWindow: 300000, MaxTokens: 48000, SupportsImages: true},
	{ID: "deep-model", ContextWindow: 300000, MaxTokens: 48000, SupportsImages: true},
	{ID: "hy4std", ContextWindow: 300000, MaxTokens: 64000, SupportsImages: true},
	{ID: "hy4flash-free", ContextWindow: 300000, MaxTokens: 64000, SupportsImages: true},
	{ID: "hy4flash", ContextWindow: 300000, MaxTokens: 64000, SupportsImages: true},
	{ID: "deepseek-v4.1-flash", ContextWindow: 300000, MaxTokens: 128000, SupportsImages: true},
	{ID: "minimax-m4", ContextWindow: 300000, MaxTokens: 128000, SupportsImages: true},
	{ID: "minimax-m4-highspeed", ContextWindow: 300000, MaxTokens: 128000, SupportsImages: true},
	{ID: "glm-5.4", ContextWindow: 300000, MaxTokens: 32768, SupportsImages: true},
	{ID: "glm-5.3", ContextWindow: 300000, MaxTokens: 64000, SupportsImages: true},
	{ID: "glm-5.3-flash", ContextWindow: 300000, MaxTokens: 131072, SupportsImages: true},
	{ID: "glm-5.2", ContextWindow: 300000, MaxTokens: 64000, SupportsImages: true},
	{ID: "space-bunny", ContextWindow: 1000000, MaxTokens: 128000, SupportsImages: true},
	{ID: "minimax-m3.1-flash", ContextWindow: 300000, MaxTokens: 128000, SupportsImages: true},
	{ID: "kimi-k3.1-pro", ContextWindow: 300000, MaxTokens: 32000, SupportsImages: true},
	{ID: "kimi-k3-1", ContextWindow: 300000, MaxTokens: 32000, SupportsImages: true},
	{ID: "kimi-k2.8-preview", ContextWindow: 300000, MaxTokens: 64000, SupportsImages: true},
	{ID: "deepseek-v4-pro", ContextWindow: 300000, MaxTokens: 128000, SupportsImages: true},
	{ID: "step-5", ContextWindow: 300000, MaxTokens: 64000, SupportsImages: true},
	{ID: "mimo-v2.6-pro", ContextWindow: 300000, MaxTokens: 128000, SupportsImages: true},
	{ID: "hy4flashctrl", ContextWindow: 300000, MaxTokens: 64000, SupportsImages: true},
	{ID: "hy4flashdev-exp1", ContextWindow: 300000, MaxTokens: 64000, SupportsImages: true},
	{ID: "hy4flashdev-exp2", ContextWindow: 300000, MaxTokens: 64000, SupportsImages: true},
}
