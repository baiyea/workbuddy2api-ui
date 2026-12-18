# 国内授权后 401 修复 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal** 识别国内授权后短时间出现的 401，验证官方续期路径，确保并发请求和重新授权期间凭据正确更新。

**Architecture** 由现有 Go 账号池协调单次刷新。上游 HTTP 客户端只操作独立快照，待写入成功后才对同一授权发布结果。区分网关拒绝和会话撤销。

**Tech Stack** Go 1.26、httptest、overlay.py、WSL、Windows 开发版。

**Spec** [方案 C 第一阶段](../specs/2026-12-18-dsh-go-design.md)。国际双渠道目录是第二阶段独立交付项。

## Global Constraints

禁止改写 upstream，新增代码在 extensions，原文件差异通过 patches/series 应用。保留现有 0021–0023 和不相关的工作区内容。禁止将真实账号用于自动化测试。真实续期、重启和对话按授权范围单独验证。

## Review Focus

1. 有效期未到仍被网关拒绝时，不能按 HTML 强制刷新或禁用。
2. 续期重定向、地区冲突或未知域不得透传凭据。
3. 聊天和签到同时刷新只请求一次。
4. 网络返回前移除或再授权，旧请求不得覆盖新状态或复活文件。
5. 原子写盘失败不得把新令牌发布到内存。

### Task 1 · 定位拒绝路径

- [x] 对照 `extensions/internal/oauth/client.go`、`extensions/internal/server/gateway_auth_test.go` 与 DSH 登录、续期和错误分类。复核只读资料和目录结果。
- [x] 一次官方续期，区分业务撤销、HTTP 拒绝和成功。10:19 返回 401 和 12153，未写入，需重新授权。

### Task 2 · 续期路由和单次提交

- [x] 在 `extensions/internal/upstream/refresh_route_test.go` 添加 `TestRefreshRoute`，断言跨域或重定向到目标的请求数为 0。新增 `extensions/internal/pool/refresh_test.go` 的 `TestRefreshAccount`，断言同一授权并发次数为 1、重新授权和移除不被覆盖、保存失败内存保持不变。
- [x] 独立物化，执行 `go test ./internal/upstream ./internal/pool -run 'TestRefreshRoute|TestRefreshAccount'` 确认失败。
- [x] 在 `extensions/internal/upstream/refresh_route.go` 校验官方区域及禁用重定向。用 `extensions/internal/pool/refresh.go` 的 `RefreshAccount(a, snapshot *auth.Auth, refresh func(*auth.Auth) error) error` 合并请求并持久化。将聊天和调度刷新调用接至同一方法，更新 `patches/0024-account-refresh.patch`、`patches/series`、`patches/README.md`。
- [x] 重新物化，验证同组测试、`TestChatGatewayAuth` 和换号回归，检查竞态。仅按路径归集本次变更。

### Task 3 · 验收

- [x] 运行 `bash scripts/check.sh`、server/oauth 补充竞态、桌面隔离测试与 `git diff --check`。
- [x] 隔离容器持久化验收。使用 WSL 独立 Docker 引擎完成，未启动 Docker Desktop 或部署实际服务。
- [x] 真实验证使用同一账号检查目录及间隔至少 30 秒的两次对话。原授权失效且官方续期被拒绝。同一账号独立重新授权后连续对话约 139 秒成功，未覆盖运行中的桌面服务。
- [x] 对实时国内目录返回的每一个对话模型分别发送普通和流式短请求。记录 HTTP、正文是否非空、finish_reason、流结束标记和耗时。21 个模型共 42 项通过。

## 执行记录

- 11:04 隔离容器验收通过。WSL 使用 Docker 26.1.4、Compose 2.38.2 和独立的网络、数据目录及 containerd。Docker Hub 直连失败后使用临时构建代理。下载的 certifi 与锁定 SHA-256 不符，未使用该文件。临时 core Dockerfile 仅为原有依赖准备步骤增加只读缓存挂载，6 个本地 wheel 全部通过原摘要校验。原 console Dockerfile 未修改。先构建两个 linux/amd64 镜像，再用脚本的预构建镜像选项运行 `bash scripts/acceptance.sh`，退出码 0，覆盖 fresh/rebuild/legacy、JSON Schema、管理鉴权及断连取消。未在容器轮次设置可选 SDK 变量，SDK 模拟网关结果来自 Windows 独立运行。Linux 与 Windows 的源码对照仅见换行差异，按字节计算的 overlay 标识不同。

- 10:40 使用同一国内账号独立授权并复用已获取的实时目录，跳过附加签到、余额与目录请求。42 项均只请求一次上游，未触发续期。完整结果及未验证边界见[逐模型记录](../verification/2026-12-18-cn-models.md)。加入 `TestChatRefreshAfterSuccessfulCompletion` 后，Windows 定向测试、WSL 完整检查与补充竞态测试通过。

- 10:14 国内重登后，实时目录与本机公共 API 的 21 个国内模型逐项一致。间隔 33.316 秒的两次对话先成功、后被上游拒绝，资料和目录也再次拒绝当前访问令牌。详见[真实模型验证记录](../verification/2026-12-18-cn-models.md)。

- 2026-12-18 真实账号资料和动态目录均返回 401，Bearer challenge 为 invalid_token。当前授权仍在标称有效期内，单凭这个结果无法确定续期是否可用。
- 0025 在聊天收到 HTML 401 且资料接口同样明确拒绝访问令牌时，最多尝试一次续期与一次重放。只读回查失败或返回正常时不触发。模拟测试覆盖续期拒绝、写盘失败、二次拒绝和成功恢复。
- 0026 根据独立审阅的复现结果修正网关错误分类、并发失败重复计数、本地过期标记与令牌轮换冲突、国际区禁用时的凭据误发、国际续期目标和国内推理档位隔离。
- 重新物化并运行 WSL 的 scripts/check.sh、server/oauth 补充竞态和 Windows 隔离运行检查。结果均通过。隔离桌面在没有账号时显示 24 个静态候选，未计入实测。Docker Desktop 引擎不可用，scripts/acceptance.sh 尚未通过。
- 补测国内对话前的续期拒绝。修正前，401 HTML 对应 `upstream_auth_rejected`，12153 对应 `no_healthy_account`。修正后两者均为 502 `upstream_reauth_required`，均只调用一次续期。Windows 定向测试、WSL 完整检查和补充竞态复跑通过。
- WSL 分别通过 scripts 75 项、deploy 15 项、desktop/scripts 12 项 Python 测试。deploy 使用临时解包的 Linux Docker CLI 和 Compose v2.38.2，`docker compose --env-file /dev/null -f docker-compose.yml config --quiet` 也通过。Windows 原生 deploy 测试有两处 POSIX 路径和权限断言失败。
- 0027 复现并修复了同一账号重新登录后，旧请求的业务 12153 禁用新授权的问题。首次请求和重试按实际发送的凭据核对。Windows 定向测试、WSL 完整检查及补充竞态复跑通过，独立复核未发现此路径的锁顺序冲突。
- 08:20 再次只读访问国内实时目录，仍为 401 `invalid_token`。本轮浏览器等待窗口内未检测到新授权，未执行真实续期或对话。实时目录中模型数量及逐项结果待验证。
- 08:23 在 Windows 隔离目录重新构建含 0027 的桌面资源，运行中的补丁标识与当前 overlay 一致。空账号下 core 和 console 返回的 24 个国内兜底项一致。使用本地模拟国际账号与回环 mock 验证 Python Anthropic 0.67.0、2.22.0，TypeScript Anthropic 0.137.0、1.22.0 的普通、流式和工具调用，以及 Python OpenAI 2.6.1 的 Responses 事件和工具回填。两轮隔离的 core 与 console 均正常退出。以上未使用真实上游，未验证容器或真实账号续期。
