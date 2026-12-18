# Upstream patches

> 注意：上游 Sliverkiss/workbuddy2api 仓库已删除。本仓库自行维护该冻结基线与补丁，
> `overlay.py update` 不可用；新增能力优先放 `extensions/`，修改既有文件通过补丁。

Baseline: Sliverkiss/workbuddy2api commit
`c576b489fa22e3c156e960ee6336c4e653a0d95c`. Apply only through
`python3 scripts/overlay.py prepare --output ABS_NEW_DIRECTORY`; never edit
`upstream/`. New source and tests live in `extensions/`, not in these patches.
`series` defines the application order.
The task upstream is locked separately in extensions/third_party/workbuddy_daily/SOURCE.json.

| Patch | Purpose and old files changed | Verification after materializing |
| --- | --- | --- |
| 0001-auth-pool-consistency | `internal/auth/auth.go`: locked snapshots/save/replace, stale activation guard and persisted pending marker. `internal/pool/{cooldown,entry,pick,state}.go`: observed-credit flag, pending guards for ordinary/model-exempt/cooldown-fallback selection and status. Install stays an extension and persists before publishing while preserving the live Auth identity. | `go test ./internal/auth ./internal/pool ./internal/upstream` and their race tests |
| 0002-upstream-credential-snapshots | `internal/upstream/{client,global_models,headers,report,trial,travel}.go`: one refresh snapshot including explicit realm, stale-refresh rejection if either token changes, private per-request snapshots, pending chat rejection, cancellation-aware OAuth post-login requests, snapshot retained across billing fallback. `internal/scheduler/{scheduler,travel}.go`: four credential presence reads use snapshots (checkin, keepalive, activity, travel); no scheduler algorithm changes. | `go test ./internal/upstream ./internal/bridge`; `go test -race ./internal/auth ./internal/pool ./internal/upstream ./internal/scheduler ./internal/bridge` |
| 0003-core-wiring | `cmd/server/main.go`: early initialization before LoadDir, late wrapper after existing dependencies/context, wrapped config-not-found handling through errors.Is; opt-in Scheduled callback captures the local Runner before scheduler.New, then initializes history/Runner before scheduler.Run. `cmd/login/main.go`: reuse OAuth client, strict complete-account validation and pending classification. No admin implementation enters the original public Handler. | `go test ./cmd/server ./cmd/login ./internal/bridge ./internal/oauth`; `go test -race ./internal/taskrun ./internal/scheduler ./internal/bridge ./cmd/server` |
| 0004-scheduler-observation | `internal/scheduler/{scheduler,travel,school}.go`: optional scheduled callback, Beijing-time scheduling, short-lived per-instance observations and context-bound scripts using private CN snapshots. `scripts/{school_open_day_2026,task_runner}.py`: fixed structured events at existing result branches, preserving activity algorithms and limits. `scripts/task_common.py`: close the existing read-only auth handle. | `go test ./internal/scheduler`, `go test -race ./internal/scheduler`, `python3 -m unittest discover -s scripts -p test_task_events.py -v` |
| 0005-regression-tests | `internal/server/handler_test.go` and `internal/pool/pool_test.go`: ledger reset time can be omitted when it equals until; accept either representation but retain the one-second timing assertion. `internal/scheduler/school_test.go`: existing fixed-command/dispatch tests use a valid CN pool and context/output-aware fake; empty pools no longer launch a child. Production ledger format is unchanged. | `go test ./internal/server -run TestStatusRateLimitedModelsLedger`, scheduler tests and full suite |

Remove each patch only when the pinned upstream supplies the corresponding
behavior and the named regression tests pass without that patch. For 0003,
upstream must provide equivalent early/late integration hooks and shared OAuth
validation; for 0005, upstream's test must accept its existing omitted reset_at
representation. Re-evaluate patches individually on an explicit upstream update.

Remove 0004 when upstream supplies equivalent scheduling callbacks, safe account
snapshots and explicit task results. A script exit code is not a per-account
success: nonzero exit preserves explicit events, fails accounts without events,
and returns a fixed process error for the run aggregator. Only explicit reward
fields are collected. Go TravelClaim cannot distinguish omitted reward from
zero, so both remain null. Ordinary script output is replaced with a bounded
omission summary; no process-wide logger is captured. The original auth loader
must remain read-only (the extension test rejects write access).

Task 2 wiring handoff: `initializeCore(*Config) error` validates opt-in
`WB2A_BRIDGE_KEY` and creates account/state directories before loading accounts.
`wrapCore(ctx,cfg,p,up,sch,public,tasks,history,taskError)` uses the same pool/upstream/scheduler; absent
bridge key returns the identical source-mode public handler. Task 4 extends the
early hook with persisted keys and Docker opt-in, not a second pool or scheduler.
Build metadata comes from linker variables `main.upstreamCommit` and
`main.patchIdentity`; empty source-build values mean unknown.

Task 6 wiring: `coreTaskSchedule(&tasks)` remains nil without Docker/bridge opt-in.
`newCoreTasks(ctx,cfg,sch)` opens `tasks/runs.json` alongside the pool state and
binds the same scheduler's catalog/executor to the core lifecycle. Corrupt history
leaves the opt-in callback installed but skipping execution, and passes TaskError
to the bridge without stopping the public handler. Task 7 owns HTTP task routes
and their 503 mapping. Remove this part of 0003 only when upstream provides an
equivalent durable single-runner hook, including fail-closed scheduled execution.

## 0006-desktop-lifecycle

`cmd/server/main.go` obtains its lifecycle through the extension hook, retains
SIGINT/SIGTERM handling, and awaits HTTP/task shutdown before returning.
`WB2A_DESKTOP=true` additionally cancels on parent stdin EOF, read failure, or
`shutdown\n` (CRLF accepted). Other lines do not execute commands. The launcher
must pipe stdin, wait at least 5 seconds plus filesystem flush time, then enforce
its process-group/Windows Job Object cleanup deadline. Plain Docker/source mode
does not watch stdin.

Task shutdown cancels dispatch, waits within the 5-second shared HTTP/task
budget, and persists an interrupted record before exiting if a legacy RPC ignores
cancellation. Late completion cannot replace that interruption. Persistence errors
are returned and logged; no successful flush is claimed after failure.

The `durablefs` extension publishes already-synced same-directory temporary files:
Unix keeps link-without-replacement/rename plus directory fsync; Windows uses
`MoveFileEx` with `MOVEFILE_WRITE_THROUGH` and explicit replacement only for history.
It never removes the destination before publication or ignores arbitrary errors.
Windows file permissions inherit the application-data directory ACL; POSIX mode
bits alone cannot impose an ACL.

Verify with `go test -race ./cmd/server ./internal/taskrun ./internal/durablefs`
and `GOOS=windows GOARCH=amd64 go build ./cmd/server` in a fresh overlay; actual
Windows filesystem behavior also requires the native Windows test job. Remove
0006 only when the base provides equivalent parent lifecycle and bounded durable
shutdown hooks.


## 0007-desktop-script-window

`internal/scheduler/school.go` configures each newly created Python command through
an OS-specific extension. Only Windows with `WB2A_DESKTOP=true` sets `HideWindow`
and `CREATE_NO_WINDOW`, preventing scheduled Python tasks from opening console
windows. The existing context, arguments, standard streams and task lifecycle are
unchanged. Other platforms and non-desktop modes retain native process defaults.

Verify with `go test -race ./internal/scheduler` in a fresh overlay, and compile
Windows tests with `GOOS=windows GOARCH=amd64 go test -c ./internal/scheduler`.
Run `TestDesktopScriptHasNoConsoleWindow` on Windows; cross-compilation alone does
not verify native window behavior. Remove this patch when the base command
factory provides the same desktop-only Windows process flags and these tests pass
without the hook.

## 0008-relaykit-module

`go.mod` requires `github.com/QuantumNous/new-api/relaykit v0.0.0` and replaces
it with `./third_party/relaykit`; the core baseline is Go 1.26. `go.sum` records
the pinned module's dependencies. The core module also records the indirect
dependencies required by the shared protocol transport's public `relayconvert`
imports, so a fresh overlay supports `go test -mod=readonly ./internal/protocol`.
The independent RelayKit snapshot keeps its
original module path and Go 1.25.1 declaration. Its source, tests and dependency
files are unchanged Git blobs from the commit recorded in
`extensions/third_party/relaykit/SOURCE.json`, which also lists each original
file's SHA-256. Root LICENSE, NOTICE and THIRD-PARTY-LICENSES.md from New API
are preserved alongside the module. No New API host service is included.

Materialize a fresh directory, then run `go -C third_party/relaykit test ./...`,
`go -C third_party/relaykit vet ./...` and the core tests from that directory.
The nested module must be checked separately; core `./...` does not include it.
Docker and desktop resources package the notices and SOURCE.json without
packaging RelayKit source files. Remove this patch only if core no longer uses
RelayKit or its base module provides the equivalent pinned local dependency.

## 0009-relaykit-responses-history

The pinned RelayKit Responses request mapper treats a plaintext `reasoning`
input item as an empty user message. Map its `summary_text` blocks to Chat
`reasoning_content`, and attach the following assistant text and tool calls to
that turn. Reject opaque/encrypted reasoning fields instead of dropping them.
The shared protocol validator checks the plaintext shape and reports the exact
input field path before calling the existing Handler. No reasoning signature,
response persistence, or separate tool state is introduced.

Regression tests in the patch cover plaintext summary/text/function/result
history, reasoning followed directly by a tool call, and tools/text arriving
before reasoning within the same assistant turn. Verify the nested
RelayKit module with `go test ./...` and `go vet ./...` in a fresh overlay;
also run core `go test ./internal/responses ./internal/protocol ./internal/server
./cmd/server`. Remove the patch only when a replacement pinned snapshot maps
the same plaintext history without losing text, reasoning, or tool association
and these regressions pass without it.

## 0010-relaykit-claude-history

The pinned RelayKit Claude-to-Chat mapper omits assistant text when the same
message contains tool calls, and discards plaintext thinking history. Preserve
both content and tool calls on the assistant turn; map unsigned plaintext
thinking to `reasoning_content`, including a thinking-only assistant turn.
Tool-result IDs and names continue to use the existing mapper. Public APIs,
module path, and the original vendored source bytes are unchanged.

The host validates nested Claude shapes and rejects signed/redacted history or
meaningful fields the pinned Chat mapper cannot carry, with a field path before
calling the Handler. It does not fabricate signatures or expand tool execution.
Regression tests in the patch reproduce thinking-only and mixed text/thinking/
tool/result history. Verify the nested library with `go test -mod=readonly ./...`
and `go vet -mod=readonly ./...` in a fresh overlay, then test and race-test core
`./internal/anthropic ./internal/protocol ./internal/bridge ./cmd/server`.
Remove this patch only when a replacement pinned snapshot preserves these
histories and the regressions pass without it.

## 0011-relaykit-responses-text-parts

The pinned Chat-to-Responses stream opens a message with empty content, then
emits text deltas without opening a content part. OpenAI Python 2.6.1 raises
`IndexError` while aggregating this stream. Emit `response.content_part.added`
before the first text delta and `response.content_part.done` after text completion.
The shared event DTO accepts both output-text and reasoning-summary parts;
IDs, indices, sequence numbers, annotations and reasoning events are preserved.

The patch includes lifecycle regressions for text and text after reasoning,
and updates only the corresponding stream golden events. Run the independent
RelayKit tests/vet and `bash scripts/check.sh` in a fresh overlay. Run
`scripts/acceptance.sh` with both SDK interpreters enabled to check the actual
console/core/mock stream and final SDK aggregation. Remove the patch when a
replacement pinned snapshot emits these content-part events and the library
and actual SDK regressions pass without it. Original vendored bytes stay frozen.

## 0012-adapter-raw-response

Trusted protocol adapters install a context-only raw response callback. The original
Handler invokes it before legacy Stream/Aggregate and their read-ahead stats reader;
public headers and JSON cannot enable it. Original Chat/no-bridge requests retain
the old path. The adapter enforces raw 8 MiB/frame and 32 MiB/stream limits, validates
terminal evidence and read errors before success, and closes/cancels on failure.
A bounded stats observer retains best-effort existing metrics without hiding errors.
AggregateValidated reuses aggregation after validation, preserving partial cumulative
usage (including zero), empty argument strings and truncated raw Responses arguments.
It does not repair generated JSON. Normal Aggregate is unchanged.

Regressions live in extensions/internal/server/protocol_raw_test.go and exercise the
real Handler with synthetic transports. Run fresh core test/vet/race, the full check
script and both pinned SDKs through newly built isolated acceptance images. Remove
this patch only when the frozen Handler offers an equivalent trusted raw contract
and the real-boundary regressions pass without it.

## 0013-relaykit-image-detail

Preserve sibling Responses input_image.detail when image_url is a string, using the
representable Chat {url, detail} shape. Host admission accepts only low/high/auto.
The real Handler regression checks actual outgoing payloads and rejects invalid
values before transport. Run nested RelayKit test/vet and the isolated gateway media
observations. Remove only when a replacement pinned snapshot preserves this field
and these regressions pass without the patch. Original vendor bytes stay frozen.

## 0014-account-removal

Account status reports `credential_realm` for display and removal alongside the
effective routing `realm` used for model selection. Chat leases
release the original pool entry. Server and scheduler state updates check the
live account under a membership lock so late results cannot affect a reinstalled UID.
Run `go test -race ./internal/pool ./internal/server ./internal/scheduler ./internal/bridge`
in the materialized core. Remove only when the snapshot provides equivalent
identity and concurrency guarantees and the removal regressions pass without it.

## 0015-workbuddy-daily

在物化的国内和国际原生主流程中接入账号输入和结构化结果。保留上游业务顺序，隔离凭据存取、桌面控制、推送和其他云端会话。传输复用强制 TLS 和地区限制的 Session。事件只带明确积分回执和可确认的进度。原始脚本和许可不改动。运行物化后的 scripts/test_daily.py 及隔离容器验收。仅当上游提供等价嵌入接口、隔离边界及回执并通过这些测试时移除。

## 0016-daily-scheduler

移除 core 服务旧排程的接线与启动日志，调度器改用 extensions/internal/scheduler/daily.go，脚本根目录通过 daily.py 定位。旧辅助函数仅供冻结源码的回归测试，运行入口只接受 workbuddy_daily。新开关与历史使用同一原子持久化机制。运行 scheduler、taskrun、bridge 的竞态测试和容器重建验收。仅在基线具备同等单一运行入口和历史保护时移除。

### 0017-daily-task-rows.patch

在 0015 的原生读取和领取分支采集逐账号明细。保留桌面、小程序、等级和活动实际下发的项目，按任务编号合并，活动单独区分。积分仅取本轮经确认的领取回执。没有新增请求、执行入口或调度逻辑。用 scripts/check.sh 验证隔离账号、缺失字段、重复与延迟领取、持久化和页面展示。上游提供等价结构化逐项结果并通过相同测试时移除。

### 0018-daily-execution.patch

在原生流程已有的调用、跳过、异常、查询和领取分支记录步骤名称及执行情况。仅观察现有分支，不改变执行逻辑或网络请求。步骤调用与账号任务的完成、积分回执分开保存。用 scripts/check.sh 和隔离验收验证两地区、历史与显示。上游提供等价的结构化执行记录后移除。

### 0019-daily-sign-confirmation.patch

国内版的签到状态回读必须同时通过 HTTP 和业务码校验。国际版仅在上游明确返回布尔值或 0、1 时采信对应状态，避免把字符串 `"false"` 记为已签到。用 scripts/check.sh 和隔离验收覆盖错误响应与异常字段。上游具备同等校验并通过回归测试时移除。

### 0020-relaykit-claude-tool-error.patch

Chat Completions 的工具消息没有独立的失败字段。Claude 工具结果标记失败时，在对应工具消息的正文前加上 `Tool execution failed.`，保留调用 ID、错误详情及原有媒体转换。用 Anthropic 包的 `TestResumeAfterToolError` 验证混合成功与失败的工具历史。上游提供等价的失败标记并通过这些测试后可移除此补丁。

### 0021-cn-fallback-catalog.patch

国内动态目录为空时，使用 `extensions/internal/server/cn_catalog.go` 中的 WorkBuddy 国内版 CLI 模型列表。静态和动态条目共用现有的 OpenAI 格式转换，保留动态目录优先级和国际版逻辑。用 server 包的 `TestCNFallbackCatalog`、`TestModelsDynamic` 和模型档位测试验证。上游提供等价的国内兜底目录且上述测试通过后，可移除补丁及静态表。

### 0022-cn-workbuddy-models.patch

国内授权由共享 OAuth 客户端在 `www.codebuddy.cn` 发起，使用 `platform=workbuddy`。账号资料优先读取 `/v2/plugin/account`，失败或缺少有效账号 ID 时尝试 `/v2/plugin/login/account`。国内令牌续期使用 `X-Auth-Refresh-Source: workbuddy`，国际版保留 `plugin`。

国内目录优先使用本次运行中最近成功授权且可用的国内账号，其次复用仍可用的缓存账号。没有首选账号时按 UID 选取可用账号，不改变对话轮换顺序。目录请求在国内聊天网关优先读取 `/v3/config`，失败或没有可用模型时读取 `/v2/enterprises/personal/models`。两个请求都携带同一份账号快照的身份和租户信息。沿用 CLI 顺序和对话模型过滤，缺少 CLI 列表时按 models 顺序筛选。上游明确禁用多模态时不声明图片输入能力。

目录失败不计入对话熔断，无可用结果时使用 0021 静态表。缓存策略以 0028 为准。用 `TestWorkBuddyLoginByRealm`、`TestRefreshSourceByCredentialRealm`、`TestCNModels` 系列、`TestCNConfigRespectsDisabledMultimodal`、`TestConsoleAndPublicShareOneCNCatalogPerGrant` 和 `scripts/check.sh` 验证。基础快照提供等价的登录、目录及缓存行为且通过上述测试后，可移除本补丁和对应扩展。

### 0023-gateway-auth.patch

对话上游的 401/403 HTML 网关拒绝页不能证明会话已撤销。保留换号，避免在聊天日志中输出该页面。轮换结束时若最后一次错误属于此类，Chat Completions 返回 502 和 `upstream_auth_rejected`，与本地认证失败和账号池不可用区分。业务错误 12153 沿用原有策略。用 `TestChatGatewayAuth`、`TestChatSessionDeadDisables` 和 `TestChatAllUnavailableReturns503` 验证。基础快照具备等价行为并通过这些测试后可移除。

### 0024-account-refresh.patch

聊天与任务共用账号池的续期操作。同一授权的并发调用合并，网络请求不持锁。写回时核对池成员和授权快照，先原子保存再更新内存，移除或重新授权后丢弃旧结果。续期拒绝地区冲突、未知域、重定向和跨区返回值。用 `TestRefreshRoute`、`TestRefreshAccount` 和关键包竞态测试验证。基础快照提供等价保护时可移除本补丁和相应扩展。

### 0025-cn-session-recovery.patch

国内聊天在输出前收到网关 401 时，用同一授权读取账号资料。仅当资料端点也返回 401 且 Bearer challenge 明确给出 `invalid_token`，并且此次未在聊天前续期时，尝试一次共用续期。令牌变化且成功保存后重试对话一次。续期被拒绝时给出重新授权提示，业务信封的 12153 按会话失效处理。用 `TestChatRefreshConfirmedRejection` 和 `TestChatGatewayAuth` 验证，基础快照提供等价行为后可移除。

### 0026-credential-isolation.patch

国内对话前的续期如果收到 HTTP 401、403 或会话失效业务码，也明确提示重新授权。由 `TestChatRefreshConfirmedRejection` 覆盖。

网关 HTML 优先于业务关键词判定。聊天及目录请求拒绝禁用或区域冲突的国际凭据。国内动态推理档位只对产生它的授权生效。连续会话失败按真实续期次数在账号池内计数，签到的过期标记不影响同一令牌的并发轮换。用 `TestCNGrantIsolation`、`TestChatGatewayAuth`、`TestRefreshAccount` 验证，基础快照具备等价保护后可移除。

### 0027-chat-grant.patch

聊天更新账号状态前核对实际发送的授权快照，续期重试时使用重试凭据。避免登录替换凭据后，旧请求迟到的 12153 禁用新授权。用 `TestLateChatErrorAfterReinstall` 和 `TestChatRefreshConfirmedRejection` 验证。基础快照具备等价保护时可移除。

### 0028-cn-catalog-cache.patch

国内目录首次读取成功后按账号、签发域和租户缓存。状态目录下的 `cn-models/` 仅保存范围摘要和模型元数据。续期、重新授权与服务重启复用目录，移除账号时清理缓存。失败仅对当前令牌退避 5 分钟。管理端刷新与公共接口共享结果，对话占满并发时仍可读缓存。全部可用账号暂时冷却时只读取本地缓存，不用冷却中的账号发起上游请求。用 `TestCNModels` 系列和 `TestConsoleAndPublicShareOneCNCatalogPerGrant` 验证。基础快照具备等价缓存及隔离后可移除。

### 0029-explicit-balance.patch

为账号行的独立查询复用套餐聚合逻辑，禁止国内余额请求跟随重定向，仅在各套餐明确返回余额时更新积分。保留真实零值，缺失、失败或授权变化时保留历史值。用 `TestCNBalanceExplicitAndGrantBound`、`TestFinishLoginPreservesModelLimits` 及控制台测试验证。基础快照提供等价的显式余额读取能力后可移除。

### 0030-model-busy.patch

参考 `dsh-connect-workbuddy`，聊天错误中的业务码 14003 表示模型繁忙。单独记录当前账号与模型的冷却时间，不累计账号软退避或熔断次数，不在当前请求内换号。粘性路由、普通选号和冷却兜底均避开该组合。用 `TestModelBusy` 和 `TestChatModelBusy` 系列验证分类、等待时间和账号隔离。基础快照提供等价的模型级限流和重试语义后可移除。
