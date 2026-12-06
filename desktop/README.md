# wb2api-desktop 桌面运行器

Windows/macOS 托盘应用，在本机启动同一套 core 和 console。自动任务采用 [WorkBuddy-Daily](https://github.com/L0NE-6/WorkBuddy-Daily)，默认关闭。页面由默认浏览器打开，监听地址仅为 `127.0.0.1`。关闭浏览器不会停止服务。通过托盘退出，才停止应用管理的服务和任务。已有 Docker 部署入口保持独立。

## 使用者

安装包包含对应平台的 Go 服务、Python 解释器、标准库和任务脚本，无需自行安装 Docker、Go、Node.js 或 Python，也不会在应用首次启动时下载这些依赖。应用只创建原生托盘，管理页面使用系统默认浏览器；Windows 安装包不携带、下载或安装 WebView2。

托盘打开本地控制台，管理密钥仅预填登录框，用户仍需点击登录。端口被其他程序占用时提示错误，不会停止其他程序。账号和状态保存在用户应用数据目录，资源目录不用于保存账号。

首批构建目标：Windows x64、macOS Apple Silicon 和 macOS Intel。这里描述的是源码设计和构建入口，安装包是否可交付仍以各平台实际验收结果为准。

macOS 最低支持 **12.0**。资源准备会检查 core、console、Python 及其共享库的 Mach-O 最低版本；任何资源要求更高系统版本都会中止构建，保留已有资源。

本次开发构建的检查结果与尚未验证的范围见 [验证记录](docs/verification.md)。macOS 使用 `~/Library/Application Support/com.workbuddy2api.desktop/`，Windows 使用 `%LOCALAPPDATA%\com.workbuddy2api.desktop\` 保存数据；其中 `logs/` 用于排查启动问题。

后续平台兼容性修复见 [2026-10-09 审查修复记录](../docs/superpowers/verification/2026-10-09-desktop-platform-fixes.md)。

## 开发与构建

从仓库根目录执行。开发机需要 Git、Python **3.12+**（安全 tar 解压）、Go（版本满足两个 `go.mod`）、Node.js/npm、Rust **1.90+** 和对应平台编译工具。macOS 使用 Xcode Command Line Tools；Windows 使用 MSVC C++ 构建工具。这些是开发机要求，不是最终用户要求。

```bash
# 默认选择当前 Windows/macOS 平台；不启动任何业务服务
python3 desktop/scripts/prepare.py

# 安装锁定的构建工具，再构建本机安装包
npm --prefix desktop ci
cd desktop
npm run build
```

Windows 可将 `python3` 换成 `py -3.12`（或已安装的更新版本）。发布用安装包需另行完成平台签名、macOS 公证和干净机器验收。

Windows 构建需要完整 Git 检出。快照校验从 Git 索引读取 Windows 文件系统缺失的可执行模式，同时校验工作区实际内容；`.gitattributes` 保持快照与补丁的原始字节，不受 `core.autocrlf` 影响。已有目录若已被旧换行配置转换，请在新的干净克隆中构建；准备脚本不会自动改写源码或更新锁值。

指定资源目标时：

```bash
python3 desktop/scripts/prepare.py --target aarch64-apple-darwin
python3 desktop/scripts/prepare.py --target x86_64-apple-darwin
python3 desktop/scripts/prepare.py --target x86_64-pc-windows-msvc
```

一次只准备一个目标，随后 `npm run build` 自动读取资源清单选择相同的 Tauri 目标。准备脚本在资源中写入 `runtime-manifest.json`，包含 `target` 和 `python_version`；构建入口据此核对 Cargo 目标，防止把其他平台的服务误装进安装包。完整 Windows 安装包在 Windows 上构建，完整 macOS 安装包在 macOS 上构建。Go 资源可交叉编译，但交叉准备不会声称目标 Python 已运行验证。

安装后的应用名为 `wb2api-desktop`。构建命令从 `tauri.conf.json` 读取版本号，自动将安装包统一命名为 `wb2api-desktop-{系统}-{指令集}-{版本号}.*`，保存到 `desktop/target/<目标>/release/bundle/` 对应子目录。例如版本 `0.1.0`：

- Windows x64：`nsis/wb2api-desktop-windows-x64-0.1.0.exe`
- macOS Apple Silicon：`dmg/wb2api-desktop-macos-arm64-0.1.0.dmg`
- macOS Intel：`dmg/wb2api-desktop-macos-x64-0.1.0.dmg`

macOS 包内应用为 `wb2api-desktop.app`。直接运行底层 `tauri build` 会使用 Tauri 默认安装包文件名，交付构建请使用 `npm run build`。

## GitHub Releases 自动发布

GitHub Actions 监听 `main` 的 `push` 事件。版本变更会同时触发桌面与[阿里云镜像发布](../docs/github-pr.md#github-actions-发布阿里云镜像)，无需另建发布 PR 或手动打标签。取得两项发布授权后，选择尚未使用的版本号，用以下命令同步桌面清单和锁文件中的应用版本。

```powershell
python desktop/scripts/release_version.py --tag v0.3.0
```

提交版本变更后，有直接推送权限的维护者可将提交推送到 `main`。若仓库的分支规则要求通过 PR 合并，合并时也会触发相同的 `push` 事件。

[CI](../.github/workflows/ci.yml) 比较推送前后 `desktop/tauri.conf.json` 的 `version`。该字段变更且 **CI gate** 通过后，自动调用 [Desktop Release](../.github/workflows/desktop-release.yml)。三个平台各自测试并生成安装包，汇总任务确认附件齐全后，在本次通过检查的提交上创建 `v<version>` 标签并公开 Release。版本未变、缺少比较提交、PR 检查或手动运行 CI 时均跳过自动发布。

也可在获授权且通过复验的提交上推送新的 `v*` 标签，直接触发同一打包流程。两种入口按标签串行执行，构建时按标签同步 Tauri、Cargo、npm 的应用版本。支持 `vX.Y.Z` 和预发布 `vX.Y.Z-alpha.N`、`vX.Y.Z-beta.N`、`vX.Y.Z-rc.N`。数字范围为 0–65535，不能带多余前导零。

例如推送 `v0.1.0` 后，Release 附件为：

| 附件 | 平台 |
| --- | --- |
| `wb2api-desktop-windows-x64-0.1.0.exe` | Windows x64 |
| `wb2api-desktop-macos-arm64-0.1.0.dmg` | macOS Apple Silicon |
| `wb2api-desktop-macos-x64-0.1.0.dmg` | macOS Intel |
| `SHA256SUMS.txt` | 三个安装包的 SHA-256 校验值 |

工作流使用仓库自带的 `GITHUB_TOKEN`，只有汇总发布 job 获得 `contents: write` 权限，无需配置个人访问令牌。仓库需允许 GitHub Actions 运行相关官方 Actions。runner 架构依据 [GitHub 官方列表](https://docs.github.com/en/actions/reference/runners/github-hosted-runners)，固定使用 `windows-2022`、`macos-15`（arm64）、`macos-15-intel`。

仓库规则需允许发布任务创建版本标签。标签指向其他提交时发布失败。附件先上传到草稿，公开前再次核对远端标签指向。失败后在原运行中选择 **Re-run failed jobs**，同一提交可续用标签和草稿。安装包缓存过期后需重跑全部任务。已公开的 Release 不覆盖。

当前工作流延续本地构建的签名状态：没有配置 Windows 代码签名或 Apple Developer ID 签名、公证，系统可能拦截或提示无法验证开发者。CI 的原生运行测试不等于安装器、托盘交互及真实账号的端到端验收。

## 构建资源与依赖

构建脚本读取本仓库冻结快照，经 `scripts/overlay.py prepare` 物化到新临时目录，使用 `CGO_ENABLED=0` 和目标 `GOOS/GOARCH` 编译 core、console，不修改 `upstream/`。全部阶段成功后才替换 `desktop/resources/runtime/`；普通替换失败恢复旧目录。若构建进程在替换期间被强制结束，保留的 `runtime.previous/` 需人工检查，不会自动删除后继续。

Python 使用 [Python Build Standalone 固定发行版](https://github.com/astral-sh/python-build-standalone/releases/tag/20261003)。三个归档 URL、上游发布的 SHA-256、证书 wheel 和许可证源码包都记录在 `python-runtime.lock.json`。CA 文件及许可证取自锁定的 certifi wheel。WorkBuddy-Daily 依赖与 Docker 共用[锁定清单](../extensions/third_party/workbuddy_daily_wheels.json)，构建期校验摘要后解包，保留包内许可证。构建和运行均无需 pip。更新 Python、证书或任务依赖时应显式更新对应锁文件并重新验收。

下载缓存默认在 `.build/desktop-cache/`，可用 `--cache-dir PATH` 指定。缓存每次都会检查摘要；错误缓存直接报错，不会静默接受或覆盖。缓存齐备且 Go 模块已下载时，资源准备不需要再次下载 Python。`--output PATH` 可写入单独验证目录。不要并行运行多个写入同一输出目录的准备命令。

## 资源约定

```text
resources/runtime/
├── core[.exe]
├── console[.exe]
├── config.json                  # 空对象，由程序应用默认业务配置
├── runtime-manifest.json        # 目标平台与锁定的 Python 版本
├── python/
│   ├── bin/python3              # macOS
│   ├── python.exe               # Windows（仅对应平台存在）
│   └── cacert.pem
├── scripts/                     # 任务入口、HTTP 模块与地区模块
├── third_party/workbuddy_daily/ # 打补丁后的原生脚本、排程来源、许可和 deps/
└── licenses/                    # 项目、上游来源、Python 依赖和证书许可证
```

Python 原归档中的标准库、共享库和许可证保留。生产任务脚本使用明确文件列表，不带测试文件、shell 定时入口或账号 JSON。core 的工作目录为资源根；运行器使用绝对 Python 路径，并设置 `SSL_CERT_FILE` 指向随包证书、`PYTHONDONTWRITEBYTECODE=1`、`PYTHONNOUSERSITE=1`，避免写入资源或加载用户安装包。

## 验证

```bash
python3 -m unittest discover -s desktop/scripts -p 'test_*.py' -v
```

原生验收在对应平台的开发机执行，仍从仓库根目录开始；Windows 可将 `python3` 换成 `py -3.12`。以下资源准备不能用交叉编译结果代替；代码或补丁修改后应重新准备。Go 核心测试每次使用新的临时物化目录，避免测到旧补丁。

```bash
python3 desktop/scripts/prepare.py
python3 -c "import pathlib, subprocess, sys, tempfile; tmp=tempfile.TemporaryDirectory(prefix='wb2a-native-check-'); core=pathlib.Path(tmp.name)/'core'; subprocess.run([sys.executable,'scripts/overlay.py','prepare','--output',str(core)],check=True); subprocess.run(['go','-C',str(core),'test','./cmd/server','./internal/taskrun','./internal/durablefs','./internal/scheduler'],check=True)"
go -C console test ./...
node --test console/web_test.cjs
python3 -m unittest discover -s desktop/scripts -p 'test_*.py' -v
cargo test --manifest-path desktop/Cargo.toml --all-targets
cargo test --manifest-path desktop/Cargo.toml --test runtime -- --ignored
```

最后一条显式运行默认跳过的原生集成测试，使用临时应用数据、随机本机端口和空账号，检查启动、停止及重启后的密钥保留。Windows 尤其需要运行任务历史恢复和文件替换测试；这些测试在 macOS 上通过不能证明 Windows 文件共享语义通过。支持 CGO 的原生工具链还应执行 `go -C console test -race ./...`；普通 `go test` 不代表竞态检查完成。

打包单测使用临时目录和小型本地归档，不下载依赖、不读取真实凭据，覆盖摘要拒绝、解压越界拒绝、内部符号链接、三平台资源路径与发布后的目标清单、脚本范围，以及失败替换时旧资源保留。

原生目标准备时会以 `-I -S -B` 运行随包 Python，检查 CA，导入标准库、requests、websocket 和任务入口模块。导入检查不会启动任务或请求上游。交叉目标只完成构建和资源布局检查，输出明确的未执行提示。

单测、Python 导入验证和交叉编译都不等于 Windows/macOS 安装后端到端通过，也不证明真实账号授权或任务奖励到账。运行器、浏览器登录、退出清理和数据保留需由隔离集成验收补充记录。

Windows 减包验收还需检查安装包不含 WebView2 安装器，并在未安装 WebView2 的干净 Windows 环境验证安装、托盘启动、默认浏览器打开、原生错误提示和退出后的进程清理。已安装 WebView2 的开发机通过测试，不能替代这一验收。
