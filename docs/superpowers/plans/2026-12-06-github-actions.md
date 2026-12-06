# 分层 GitHub Actions 实施计划

使用 Superpowers subagent-driven-development 按任务实施，并进行独立审查。设计见[分层 CI 方案](../specs/2026-12-06-github-actions-design.md)。

## 目标与约束

为 PR、main 推送和手动运行提供一个固定的 CI gate。Python 标准库负责分类与结果判定，GitHub Actions 负责调度。复用仓库现有测试入口和桌面发布工具链。工作流只读，不推送、不发布、不部署，不修改冻结快照与现有发布工作流。

## 重点复核

覆盖跨目录重命名、特殊文件名、缺失比较提交、缺失任务输出、必跑任务意外跳过。远端另验取消过时运行、矩阵失败传播、规则阻止合并。

## 任务 1　实现检查范围和结果判定

- [x] 新建 `scripts/test_ci.py`，在临时 Git 仓库检验重命名和删除，覆盖分类并集和兜底规则。断言 `classify(["docs/api.md"]) == (False, False)`、`classify(["desktop/src/lib.rs", "deploy/a"]) == (True, True)`。逐项改变状态，断言未明确豁免的 skipped、失败、取消和缺失字段均不能通过。
- [x] 运行 `python -m unittest discover -s scripts -p test_ci.py`，确认缺少实现时失败。
- [x] 新建 `scripts/ci.py`。实现 `classify(paths)` 和 `scope(base, head)` 返回 Docker、桌面两个布尔值。`gate(needs)` 返回是否通过。CLI 的 scope 从 BASE_SHA 和 GITHUB_SHA 取提交，向 GITHUB_OUTPUT 写出 docker、desktop。gate 从 NEEDS 读取 JSON，失败返回非零。
- [x] 重跑测试，要求 OK。提交脚本与测试。

## 任务 2　接入工作流

- [x] 新建 `.github/workflows/ci.yml`。scope 读取完整历史，checks 独立运行。docker 和 desktop 按 scope 输出执行，gate 使用 always 与四个依赖，传入 toJSON(needs)。
- [x] 配置常规检查运行三个 Python 套件、check.sh 和 Compose 配置校验。配置 Docker 在 Python 3.12 虚拟环境运行两套 SDK 验收，桌面三目标运行 Go、Node 和 Rust 原生测试。沿用完整 Action SHA。
- [x] 执行 `actionlint .github/workflows/ci.yml`，要求无错误。用实际提交验证 CLI 输出和退出码，再提交工作流。

## 任务 3　开发指引与交付验证

- [x] 新建 `docs/github-pr.md` 和 `.github/pull_request_template.md`，从 `AGENTS.md` 链接指南。给出分支、审查、发布授权、必需检查设置和远端负向验收步骤。
- [x] 核对相对链接和 `git diff --check main`。运行本机可用检查，记录未测平台与阻碍，提交文档并审查整个分支。

## 本地验证（`0a9378b`）

- Ubuntu 24.04（Go 1.26.0、Python 3.12.3、Node 24.14.0）按 Linux 工作流步骤执行。三个 Python 套件分别通过 65、15、11 项，`scripts/check.sh` 和 Compose 配置校验通过。本地模拟通过 scope/gate 正负向检查，注入失败时 gate 返回非零。
- Docker 隔离容器的完整 mock 验收通过，Anthropic 和 OpenAI Responses 的 SDK 网关检查均通过。初始历史状态核对移到聊天请求前，末尾计数和凭据断言保持原样并通过。
- Windows x64 使用新准备的运行时（Rust 1.93.1、Go 1.27.2），`cargo fmt`、`clippy`、全目标测试和显式运行的 `runtime` 集成测试通过。

## 待验收

- [ ] macOS 原生运行、桌面安装包和真实上游验收。
- [ ] GitHub Actions 首次启用、三平台运行、过时运行取消、矩阵失败传播和 `main` 合并规则。步骤见 [PR 指南](../../github-pr.md#启用-main-合并规则并验证)。
