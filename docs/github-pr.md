# GitHub PR 开发流程

```mermaid
flowchart TD
    A["从 main 开分支，补测试并自查"] --> B["推送分支并提交 PR"]
    B --> C["Linux 常规检查"]
    B --> D["按改动运行 Docker 和桌面检查"]
    C --> E{"CI gate 通过且审查意见已处理？"}
    D --> E
    E -->|否| J["在原分支修复并复验"]
    J --> B
    E -->|是| F["Squash 合并"]
    F --> G{"main 的合并提交复验通过？"}
    G -->|否| H["暂停发布，提交修复或撤回 PR"]
    G -->|是，桌面版本变更已获授权| I["自动打包、创建标签并发布桌面 Release"]
    G -->|是，桌面版本变更或手动选择发布镜像| K["推送并回拉阿里云镜像"]
    K --> L["GitHub App 创建两行 Compose 标签更新 PR"]
    L --> M["PR 的 CI gate 通过后自动 Squash 合并并复验 main"]
```

## 开发与审查

1. 读 [开发指南](../AGENTS.md)。先检查工作区，有无关改动时保留原工作区，在独立工作区开分支。同一 PR 聚焦一项改动。

   ```powershell
   git status --short
   git fetch origin
   git switch --no-track -c codex/fix-account-refresh origin/main
   ```

2. 新增行为先补能失败的测试。按 [本机检查](../AGENTS.md#开发与测试)验证，需执行 POSIX 权限检查时，在 Linux 文件系统上重新检出源码，例如在 WSL 的 Linux 家目录中检出。Windows 或 `/mnt/c`、`/mnt/d` 上的结果不能证明 POSIX 权限通过。纯文档检查链接、命令和事实即可。
3. 只暂存本次文件，核对改动、测试缺口和敏感信息。仓库数据获准交由 Codex 审查时，可在提交前运行 `codex review --uncommitted`（也会读取未跟踪文件），或在提交后运行 `codex review --base origin/main`。使用人工或其他方式审查时，在 PR 中记录方式和结论。提交使用英文 Conventional Commits 风格，避免 `[skip ci]` 及同类指令，以免必需检查一直等待。 [GitHub 跳过规则](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/skip-workflow-runs)

   ```powershell
   git diff --cached
   git diff --cached --check
   git diff --check origin/main
   ```

4. 获授权后推任务分支并创建目标为 `main` 的 PR。根据 [PR 模板](../.github/pull_request_template.md)把正文写入本地文件，填写验证证据和回退方法。需要提前征求意见时，创建命令加 `--draft`。 [gh pr create](https://cli.github.com/manual/gh_pr_create)

   ```powershell
   git push -u origin HEAD
   gh pr create --base main --title "fix: refresh account state" --body-file "pr-body.md"
   ```

5. 将 PR 标记为 Ready for review，确认最新运行的 **CI gate** 通过并处理审查意见。工作流或分类逻辑变更需要核对跳过范围、失败传播和权限。在原分支修复失败并等新结果。获授权后 Squash 合并，下例按实际 PR 编号和已审查的提交 SHA 替换参数。 [gh pr merge](https://cli.github.com/manual/gh_pr_merge)

   ```powershell
   gh pr merge 123 --squash --match-head-commit "PR_HEAD_SHA"
   ```

6. 合并后核对自动触发的 `main` 运行 SHA 与 Squash 提交一致。失败时暂停发布，开修复或撤回 PR。撤回代码前确认配置、状态及数据是否需要独立恢复。

## 检查范围

[CI 工作流](../.github/workflows/ci.yml)支持目标为 `main` 的 PR、`main` 推送和手动运行。新提交、重新打开 PR、修改 PR 标题或正文都会重新触发 CI。同一 PR 的新运行会取消过时运行。PR 与 `main` 的检查结果分别查看，手动执行 **Actions → CI → Run workflow** 会跑全量。

| 检查 | 覆盖范围 |
| --- | --- |
| Linux checks | 每次运行。Python 单元测试、Go/Node/Python 仓库检查和 Compose 配置校验。 |
| Docker acceptance | Compose、`deploy/`、`.dockerignore` 等改动触发。验证隔离容器、模拟上游、Anthropic SDK 内存契约和两套 SDK 的网关请求。 |
| Desktop | `desktop/` 中的非说明文档改动触发。Windows x64、macOS arm64/x64 分别执行原生测试、准备随包运行时并验证桌面生命周期。 |

根 `README.md`、根 `AGENTS.md`、PR 模板、`desktop/README.md`、`docs/` 与 `desktop/docs/` 下的 Markdown 可跳过附加检查。core、控制台、脚本、工作流及其他未识别路径会触发 Docker 和全部桌面平台。组合改动取并集，重命名计入新旧路径，空差异或缺失比较提交走全量。**CI gate** 要求分类和 Linux 成功，只接受明确无需执行的附加任务被跳过。看到缺失、失败或取消时，打开 **Checks → Details** 检查对应提交的日志。

协议验收使用 mock 和隔离数据。真实 WorkBuddy/CodeBuddy 授权、账号调用和任务结果要单独验证。桌面 CI 验证原生运行时，安装包还需在对应系统检查安装、升级、卸载、托盘交互与签名状态。macOS 公证单独核实。PR 应注明各项实测结果和未测项。 [桌面验证入口](../desktop/README.md#验证)

## 启用 main 合并规则并验证

以下操作由获授权的维护者执行。

1. 首次提交包含 CI 工作流的 PR，确认分类、Linux、Docker、三个桌面矩阵项和 **CI gate** 均成功。审查通过并获合并授权后，将 PR 合入默认分支 `main`。在 Actions 核对 `push` 复验已成功且运行 SHA 与 Squash 提交一致。
2. 在 **Settings → Rules → Rulesets** 或 **Settings → Branches** 为 `main` 启用规则，要求通过 PR 合并，限制删除和强推，并核对绕过名单与审批要求。必需检查只选汇总任务 **CI gate**，来源选 GitHub Actions。 [GitHub 规则说明](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets)
3. 在独立测试分支打开指向 `main` 的纯文档 PR，确认只跑 Linux、分类和汇总。通过 **Actions → CI → Run workflow** 选择 `main` 并确认全量调度。GitHub 要求 `workflow_dispatch` 工作流已在默认分支。 [手动运行工作流](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/manually-run-a-workflow)
4. 在运行中再次推该 PR，确认旧运行取消，新运行报告 **CI gate**，其他 PR 与 `main` 运行继续。
5. 让测试 PR 的一个必跑桌面矩阵项临时以非零状态退出。标记 Ready for review，确认桌面矩阵失败传到 **CI gate**。用有合并权限且无绕过权限的账号查看合并面板，确认明确由失败的 **CI gate** 阻止合并。把同一分支的故障改动撤回，确认新版检查通过、该阻碍解除，再关闭测试 PR。
6. 记录测试 PR、运行链接及相应 SHA，单列无法确认的远端规则或平台。

## 发布授权

- **桌面**。修改 `desktop/tauri.conf.json` 的 `version` 时，在更新 `main` 前取得桌面发布授权。直接推送或合并 PR 都会触发 `main` 的 `push` 事件。CI 检测到版本变更且 **CI gate** 通过后自动打包、打标签并公开 GitHub Release，无需另建发布 PR。核对发布提交、附件、SHA-256 和对应平台实测。 [Desktop Release](../desktop/README.md#github-releases-自动发布)
- **Docker**。桌面版本变更进入 `main` 前一并取得镜像发布授权。也可单独手动发布镜像。 [本地发布入口](../AGENTS.md#构建与发布)
- Git 推送、桌面发布、镜像发布、实际部署和服务重启各自需要相应授权。PR CI 只读，不携带发布密钥，发布流程从已验证提交重新构建。

## GitHub Actions 发布阿里云镜像

### 一次性配置

1. 在 [阿里云容器镜像服务](https://cr.console.aliyun.com/) 选择杭州和现有 `cateyes/go` 所在实例，进入 **仓库管理 → 访问凭证**。确认镜像仓库登录名有该仓库的推送和拉取权限，使用对应的 Registry 固定密码。重置密码会影响使用旧密码的客户端。 [阿里云凭证说明](https://help.aliyun.com/zh/acr/user-guide/use-a-container-registry-personal-edition-instance-to-push-and-pull-images)
2. 在 [Settings → Environments](https://github.com/baiyea/workbuddy2api-ui/settings/environments) 创建或打开 `aliyun-acr`。在 **Deployment branches and tags** 选择 **Selected branches and tags**，只添加 **Branch → main**。环境规则限制哪些分支可以读取密钥。工作流中的分支条件可被其他分支修改。
3. 在该环境的 **Environment secrets → Add environment secret** 中分别保存 `ALIYUN_REGISTRY_USER`（镜像仓库登录名）和 `ALIYUN_REGISTRY_PASSWORD`（Registry 固定密码）。发布目标固定为 `registry.cn-hangzhou.aliyuncs.com/cateyes/go`。无需设置 Variables、AccessKey 或修改 Compose。 [GitHub 环境说明](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/manage-environments)
4. 将 [GitHub App](https://github.com/settings/apps) 安装到本仓库，授予 **Contents**、**Pull requests** 的 **Read and write** 权限。保留 `main` 的 PR 和严格 **CI gate** 规则，App 无需绕过规则。修改 App 权限后在安装页批准更新。
5. 新建独立的 `compose-pr` 环境，在 **Deployment branches and tags → Selected branches and tags** 中只添加 **Branch → main**。在 **Environment variables** 中设置 `COMPOSE_APP_CLIENT_ID`（App 的 Client ID），在 **Environment secrets** 中设置 `COMPOSE_APP_PRIVATE_KEY`（包含首尾行的完整 PEM 私钥）。Actions 按次生成仅限本仓库的安装令牌，创建 PR 和合并时可正常触发 CI。检查结果通过只读 `GITHUB_TOKEN` 查询。 [安装令牌](https://github.com/actions/create-github-app-token) · [事件触发规则](https://docs.github.com/en/actions/concepts/security/github_token)

### 触发与交付

- 自动发布随 `main` 的桌面版本变更触发，包括预发布。**CI gate** 通过后，桌面安装包和镜像独立发布。仅推送桌面标签、普通代码变更、Compose 标签更新及 PR 检查均不触发镜像发布。
- 手动发布进入 [Actions → CI → Run workflow](https://github.com/baiyea/workbuddy2api-ui/actions/workflows/ci.yml)，选择 `main`，勾选 `publish_images` 并运行。默认只做全量检查。手动发镜像无需更改桌面版本。
- **Publish Aliyun images** 串行执行。该任务临时登录 Registry，运行 `scripts/release.sh`，对同一时间戳的 core 和 webui 执行 `linux/amd64` 构建、双 SDK 隔离验收、推送和回拉镜像 ID 核对。标签已被占用或查验失败即停止。部分推送失败时保留远端标签，查明原因后重跑失败任务，使用新时间戳。
- 推送和回拉验证通过后，**Update Compose via PR** 在构建提交上只替换两行镜像标签，核对新时间戳和发布任务输出的文件 SHA-256。App 使用 `automation/compose-<时间戳>` 分支创建 PR，等待该提交的 **CI gate** 成功，再核对 PR 和 `main` 的 SHA 并 Squash 合并。Compose 更新只触发常规复验。此流程不需要开启仓库级 **Allow auto-merge**。
- **Summary** 中有源码 SHA、镜像引用和 PR 链接。若 PR 检查失败，先在 PR 上处理失败项。若只有更新任务失败，在发布运行中选择 **Re-run failed jobs**，复用已经验收的标签和 PR。不要重跑整个发布。若 `main` 已前进、PR 已改动或关闭，自动更新停止，维护者可从 **Artifacts** 下载 `aliyun-compose-<时间戳>` 并判断是否仍适合合入。部署另行执行。
