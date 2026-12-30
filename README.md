<div align="center">
  <img src="assets/icon.png" alt="ntfy-tray logo" width="96" height="96">
  <h1>ntfy-tray</h1>
  <p>ntfy 的 Windows 轻量客户端（纯 Go 标准库、零第三方运行时依赖、原生 Win32 界面）</p>
  <p>
    <a href="https://github.com/MasoFod/ntfy-tray/actions/workflows/ci.yml"><img src="https://github.com/MasoFod/ntfy-tray/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
    <a href="https://github.com/MasoFod/ntfy-tray/releases"><img src="https://img.shields.io/github/v/release/MasoFod/ntfy-tray" alt="Release"></a>
    <a href="LICENSE"><img src="https://img.shields.io/github/license/MasoFod/ntfy-tray" alt="License"></a>
  </p>
</div>

一个使用 **纯 Go 标准库**编写的 [ntfy](https://ntfy.sh) Windows 轻量化客户端。常驻后台接收消息，收到新消息时弹出 Windows 原生通知，单文件免安装。

> **非官方声明**：本项目是个人开发的第三方开源客户端，与 ntfy LLC 无隶属、赞助或背书关系。`ntfy` 名称与商标归 ntfy LLC 所有，此处仅用于说明兼容的服务。详见[许可证与合规说明](#许可证与合规说明)。

## 功能特性

- **轻量原生**：无 Electron / WebView / 第三方 GUI 库，运行时 `go.mod` 零 `require`，约 8 MB 单文件 exe；图标、应用清单（Common Controls v6、PerMonitorV2）与版本信息全部内嵌在 exe 资源段中。
- **独立多服务器订阅**：每条订阅可配置各自的服务器（支持子路径反向代理）、Topic、备注名、访问令牌、启用与静默开关。
- **消息不丢不重**：订阅启动时自动补收历史缓存消息；断线指数退避重连（2s ~ 60s）并按 `since` 补漏、按消息 ID 去重。
- **可靠通知**：直接调用 WinRT Toast（不拉起 PowerShell），启动时自动在开始菜单注册带 `AppUserModel.ID` 的 `ntfy-tray` 快捷方式以保证横幅正常弹出（路径变动自动同步，失败自动回退到兼容 AUMID 或系统气泡）；支持“发送测试通知”与一键打开系统通知设置。
- **现代分层界面**：概览 / 消息中心 / 订阅管理 / 设置与工具 四个主页面 + 独立订阅编辑页；全部界面图标为内嵌 SVG 经自研纯 Go 光栅化渲染，支持 Per-Monitor V2 DPI、自由缩放与窄屏紧凑布局。
- **中英双语切换**：内置简体中文（`zh-CN`）与英文（`en`）界面文案。在 **“设置与工具 → 界面语言”** 下拉框中选择“简体中文”或“English”，界面立即整体切换（含列表表头、筛选器、托盘菜单与状态提示），无需重启并自动保存到配置文件。

## 下载与运行

从 [GitHub Releases](https://github.com/MasoFod/ntfy-tray/releases) 下载压缩包：

- `ntfy-tray_<标签>_windows_amd64.zip`：64 位 Windows 10/11（推荐）
- `ntfy-tray_<标签>_windows_386.zip`：32 位 Windows

其中 `<标签>` 为 Release 标签（例如 `v1.0.0`，对应文件名 `ntfy-tray_v1.0.0_windows_amd64.zip`）。

解压后直接运行 `ntfy-tray.exe`。可用 `SHA256SUMS.txt` 校验完整性；由于未做商业代码签名，若 SmartScreen 提示，确认来源后点击“仍要运行”即可。

## 开机自启、检查更新与一键更新

在 **“设置与工具”** 页底部 **“应用与更新”** 卡片中：

- **开机自动启动**：勾选后直接写入当前用户注册表 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`（值名 `ntfy-tray`，指向带引号的 exe 绝对路径），取消勾选即删除。同时同步 `StartupApproved\Run` 状态，因此与 Windows 任务管理器“启动应用”里的开关保持一致；若移动了 exe 位置，下次启动会自动修正注册表路径。
- **检查更新**：查询 `MasoFod/ntfy-tray` 在 GitHub 上最新发布的正式版（`releases/latest`，不含草稿和预发布）。
- **一键更新**：发现新版本后点击 **“一键更新”**（或在弹出的确认框选“是”）：
  1. 按当前架构（`amd64` / `386`）下载对应 ZIP 包和 `SHA256SUMS.txt`；
  2. 本地核对文件大小与 **SHA256**（仅允许 HTTPS 下载），校验通过后解压出 `ntfy-tray.exe`；
  3. 自动保存历史并关闭当前进程，由独立的更新子进程把新文件替换到原位置并重新启动；
  4. 替换失败会自动回滚恢复原 exe，不会把程序留在不可用状态；残留的 `.old` 备份和暂存目录由新进程启动后自动清理。
  - 注意：若程序放在无写权限的目录（如 `C:\Program Files`），会提示你在浏览器中手动下载更新。

## 配置文件

- 配置：`%AppData%\NtfyTray\config.json`（其中 `language` 字段保存界面语言：`"zh-CN"` 简体中文 / `"en"` 英文，缺省为 `"zh-CN"`）
- 历史：`%AppData%\NtfyTray\history.json`（最多 300 条，400ms 防抖原子写盘，退出/删除/清空时立即写盘）

令牌以明文保存在当前用户配置目录中，建议使用 ntfy 的只读令牌（`read` 权限）以降低风险。删除 `ntfy-tray.exe`、`%AppData%\NtfyTray` 并取消开机自启即可完全卸载。

## 从源码构建

要求：**Windows 10/11**、**Go 1.22+**。Go 命令需加入 `PATH`，或设置 `GOROOT` 环境变量。

```bat
rem 一键生成图标与 exe 资源、执行 vet 和测试、输出 dist\ntfy-tray.exe
build.bat

rem 可选：指定架构与版本号（在命令行先设置再运行 build.bat）
set "GOARCH=386"
set "VERSION=1.0.0"
build.bat
```

手动构建（与 CI 一致）：

```powershell
go generate ./cmd/ntfy-tray   # 生成 winres/*.png 与 cmd/ntfy-tray/*.syso（首次需联网拉取 tools 子模块中的 go-winres）
go run -C tools github.com/tc-hib/go-winres make --in ../winres/winres.json --out ../cmd/ntfy-tray/rsrc --arch amd64 --file-version "1.0.0.0" --product-version "1.0.0.0"
go vet -unsafeptr=false ./...
go test -count=1 ./...
$env:CGO_ENABLED = "0"
go build -trimpath -ldflags "-s -w -H windowsgui -buildid= -X github.com/MasoFod/ntfy-tray/internal/core.Version=1.0.0" -o dist/ntfy-tray.exe ./cmd/ntfy-tray
```

> `-H windowsgui` 隐藏黑色命令行窗口；`go-winres` 仅作为构建工具放在独立 `tools/` 子模块中，不进入根 `go.mod` 和编译产物。桌面真实弹窗集成测试默认跳过，可执行 `$env:NTFY_LIVE_TEST="1"; go test -run Integration ./internal/app -v` 手动触发。

## Git 协作与贡献流程

本项目采用通用的 **GitHub Flow**（主干开发 + 功能分支 + Pull Request 评审 + CI 门禁 + Squash 合并），完整规范见 **[CONTRIBUTING.md](CONTRIBUTING.md)**：

1. 从最新 `main` 拉出短生命周期分支，命名 `<type>/<简短描述>`（如 `feat/english-localization`、`fix/reconnect-dedup`）；
2. 提交信息遵循 Conventional Commits（`feat:`、`fix:`、`docs:`、`ci:` 等），本地跑通 `gofmt`、`go vet -unsafeptr=false ./...`、`go test -count=1 ./...`；
3. 推送分支并向 `main` 提交 Pull Request，等待 CI 门禁 **`CI Passed`** 通过并评审后 **Squash and merge**，合并后删除分支；
4. `main` 分支通过仓库 Ruleset / Branch protection 保护（禁止直接 push 与 force push，要求 PR 及 `CI Passed` 检查通过），具体配置步骤见 [CONTRIBUTING.md](CONTRIBUTING.md)。

## CI 与发布

- **`.github/workflows/ci.yml`**：推送 `main`、指向 `main` 的 PR（打开/更新/重开/Ready）或手动触发时运行；同一 PR/分支的新提交会自动取消旧运行。
  - 格式与零依赖门禁：`gofmt` 检查、根 `go.mod` 无 `require` 检查；
  - Linux：用 Go `1.22.x` 与 `stable` 跑跨平台包的 `go vet` 与 `-race` 测试；
  - Windows：跑全量 `vet` 与测试，并构建 `amd64`、`386` 两个架构、反向提取校验内嵌资源后上传 ZIP 产物；
  - 固定汇总检查 **`CI Passed`**（`needs` 全部核心 job 且 `if: always()`）：作为分支保护中唯一需要勾选的 Required check，避免矩阵子任务名称随 Go 版本/架构配置变化而失效。
- **`.github/workflows/release.yml`**：推送 `v*` tag 自动发布，或手动触发仅打包上传产物（手动触发不发正式 Release）。正式 tag 发布前会校验 tag 提交必须在 `origin/main` 分支历史上：

  ```bash
  git checkout main && git pull origin main
  git tag -a v1.0.0 -m "ntfy-tray v1.0.0"
  git push origin v1.0.0
  ```

## 代码结构

```text
├── assets/                 # SVG 图标源、app.manifest、icon.png 及 go:embed 资源包
├── cmd/ntfy-tray/          # 程序入口与 //go:generate 资源生成指令
├── internal/
│   ├── core/               # 跨平台核心：订阅流、重连、配置/历史落盘、版本比较与下载/SHA256/ZIP 提取
│   ├── i18n/               # 跨平台零依赖多语言文案与线程安全语言状态（zh-CN / en）
│   ├── icon/               # 跨平台纯 Go SVG 解析与 4×4 超采样光栅化
│   └── app/                # Windows 界面、Win32 封装、WinRT 通知、注册表自启与自动更新
├── scripts/genicons/       # 从 app-logo.svg 渲染多尺寸 PNG 的工具
├── .github/                # CI / Release 工作流与 Pull Request 模板
├── CONTRIBUTING.md         # GitHub Flow 分支、提交、PR 与分支保护规范
├── tools/                  # 独立的 go-winres 构建工具模块（与主模块隔离）
├── winres/                 # go-winres 配置与图标 PNG 输入
└── build.bat               # Windows 一键构建脚本
```

## 许可证与合规说明

- **代码许可证**：本项目代码基于 [MIT License](LICENSE) 开源，作者 [MasoFod](https://github.com/MasoFod)。
- **与 ntfy 的关系**：本项目未包含、链接或修改任何 ntfy 源代码，仅以 HTTP 客户端身份调用 ntfy 兼容接口（`/{topic}/json`）。ntfy 服务端采用 Apache-2.0 / GPL-2.0 双许可，双方为相互独立的软件，因此本项目的 MIT 许可证与 ntfy 的开源许可证兼容，无需遵循 GPLv2 传染条款。
- **商标与名称**：根据 ntfy 官方服务条款，`ntfy` 名称、Logo 与品牌属于 ntfy LLC 商标。本项目图标为自绘的通用铃铛图标（非 ntfy 官方图标），名称中的 `ntfy` 仅作描述兼容服务之用；请在发布和宣传时保留本 README 顶部的“非官方第三方客户端”声明。
