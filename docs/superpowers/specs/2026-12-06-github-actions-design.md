# GitHub Actions 开发流程设计

## 决定与边界

用户选定分层 CI。基础 CI 成本最低，但容器与桌面问题要靠人工发现。分层 CI 复用现有验证入口，只在相关改动上增加运行成本。把桌面发布改为草稿还会改变交付方式，本次不采用。

以下细节是实施建议。借鉴 SessionToBot 的分支、PR 证据和合并后复验，以及 Codex App Manager 的代码审查、Squash 合并与平台检查。保留本项目冻结快照、桌面标签驱动版本和 Docker 独立发布。仅改本地仓库，不推送、不修改远端规则、不发布、不部署。

## 开发流程

```mermaid
flowchart TD
    A["从 main 开短期分支，补测试并自查"] --> B["提交或更新 PR"]
    B --> C["Linux 常规检查"]
    B --> D["按改动追加 Docker 或三平台桌面验证"]
    C --> E["CI gate 汇总"]
    D --> E
    E -->|失败| A2["在原分支修复"]
    A2 --> B
    E -->|通过| F["人工审查后 Squash 合并"]
    F --> G["自动复验 main 的合并提交"]
    G -->|失败| H["暂停发布，开修复或撤回 PR"]
    G -->|通过且取得授权| I["沿用现有桌面或镜像发布入口"]
```

## 调度和结果

一个只读工作流覆盖目标为 main 的 PR、main 推送和手动运行。只取消同一 PR 的过时运行，其他运行独立。使用 GitHub 托管运行器和固定完整 SHA 的官方 Actions，checkout 不持久化凭据。不给 PR 密钥或写权限，不使用 pull_request_target，不复用 PR 产物发布。

| 改动范围 | 常规检查之外的验证 |
| --- | --- |
| 根 README、AGENTS、docs 中的说明文档、PR 模板、桌面说明文档 | 无 |
| deploy、Compose、.dockerignore | Docker |
| desktop 其余内容 | Windows x64、macOS arm64 和 x64 |
| core 快照、扩展、补丁、console、脚本、工作流、LICENSE 和未识别路径 | Docker 和全部桌面目标 |

组合改动取并集。按 PR 合并结果相对目标提交、main 推送前后两端比较完整 Git 差异。重命名同时考虑旧名和新名，按 NUL 分隔，文件名不进入 shell 命令。手动运行、历史不足、空差异均全量验证。分类任务自身异常则失败。

始终运行 Linux 常规检查和固定名称的 CI gate。分类和常规检查必须成功。附加任务只有明确无需运行时才接受 skipped，需要时必须全部成功。缺失输出、意外跳过、失败或取消不能视为成功。工作流不使用路径过滤，避免必需检查一直等待。分类与汇总逻辑用 Python 标准库并测试正反例。

## 验证范围

- Linux 使用 Go 1.26、Python 3.12、Node 24。运行 scripts、deploy、desktop/scripts 三组 Python 测试，scripts/check.sh 和 Compose 配置校验。
- Docker 使用 scripts/acceptance.sh 的隔离端口、卷和模拟上游。按仓库指定版本安装 SDK，运行 Anthropic 内存测试及两套 SDK 网关测试。不读真实账号。
- 桌面沿用发布工作流的平台与工具链，在原生系统测试 core、console，准备锁定运行时，执行 Rust fmt、clippy、test 和 runtime 集成测试。日常不制作安装包。安装、升级、签名、公证和真实上游仍需单独验收。
- 新增中文 PR 模板和开发指南，从 AGENTS 链接。记录代码自审、实际验证、未测项、回退方式和发布授权。审查工作流或分类逻辑变更时特别核对是否削弱检查。

## 验收与启用

本地测试路径分类、重命名、缺少基准、错误输出和各任务状态，校验工作流语法与文档。远端首次运行后，维护者把 CI gate 设为 main 必需检查，要求 PR，限制删除、强推和绕过。用无绕过权限的账号验证失败阻止合并，修复后解除阻碍，再核对合并提交的复验 SHA。远端规则未经验证不得声称已强制执行。具体脚本组织与超时由实施者确定。
