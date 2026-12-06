# WorkBuddy-Daily 隔离验收

2026-12-06。所有账号、回执、网络响应均为测试数据。没有登录真实账号、发布镜像、推送 Git 或部署服务。

## 来源和执行

对照 SOURCE.json 指定的上游提交，逐字节核对六个原始 Git blob 和 SHA-256。保留许可和署名。构建期物化两份补丁，解析上游排程并解包六个固定摘要的 Python wheel。运行时不安装依赖。core 和控制台不维护子任务清单。

| 检查 | 结果 |
| --- | --- |
| Windows 11，Git Bash，`bash scripts/check.sh` | core 和 RelayKit 测试、vet、关键包和 console 竞态测试通过。40 项 Node 和 27 项任务 Python 测试通过 |
| Windows 11，`python -m unittest discover -s desktop/scripts` | 11 项通过。新增的 4 项脚本快照与依赖测试在 Windows 也通过 |
| WSL Debian，仓库和部署目录 unittest、生产 Compose config | scripts 58 项、deploy 15 项通过，Compose 校验通过。Windows 直接运行两组测试时遇到 Unix 路径、文件权限及 shell 差异 |
| Windows x64 原生资源 | prepare 和随包 Python 3.12 的 12 项 Daily 隔离测试通过。Rust 全目标含 ignored 的 14 项通过，覆盖空账号启动、重启密钥与 Job Object 进程树回收 |
| macOS arm64、x64 | 使用本地缓存从最终源码交叉准备，核对 Mach-O、最低系统版本、脚本、依赖、CA 和许可。未在 Mac 上运行 |
| Chrome 隔离预览 | 320 至 1280 像素七种宽度。验证开关、运行中关闭、完成和旧历史分页。空账号与失败为预设历史 |

[启用](daily-enabled.png) · [关闭](daily-disabled.png) · [运行中](daily-running.png) · [完成](daily-complete.png) · [空账号](daily-empty.png) · [失败](daily-failed.png) · [窄屏](daily-mobile.png)

## 容器

用 Git 导出待提交源码，保留 Unix 文件权限。Docker Desktop 上使用 WSL Debian 运行 `bash scripts/acceptance.sh`，镜像平台为 linux/amd64，构建网络使用临时代理。最终构建输入与验收树 `0473b5d7e9d749edab2e7eaf6623c5345f8dafe6` 一致。

默认 WSL 挂载转发会为缺失路径创建空目录，首次运行停在原有负面断言。重试时将隔离源码导出到 WSL 的共享临时目录。测试中的配置和 mock 文件挂载使用 Docker Desktop 对应的虚拟机路径，由 Windows Compose 启动。保留原有断言与生产配置。缺失路径保持不存在，目录和无效 JSON 均被拒绝。

隔离验收通过 fresh、rebuild 和 legacy。断网容器直接加载镜像中的国内和国际原生脚本，运行 12 项模拟测试。管理接口通过 console → core → 国际版原生脚本执行整轮，替换 HTTP 传输并阻止外连。前后余额都是 0，明确回执 12 分、进度 1/1。验证关闭时拒绝运行、管理接口启用、历史和开关在容器重建后保留。独立 Go 测试用虚拟时钟覆盖三个分钟时点，验证过期凭据通知、旧授权不覆盖新授权、进程取消和地区隔离。

## 结果边界

成功表示上游确认签到或已签。其他任务进度与奖励单列。当前存储整数余额及明确积分，无法表达的小数余额保持未知。模拟回执不能证明真实任务完成或奖励到账。本次没有做安装包、macOS 真机或两套协议 SDK 验收。
