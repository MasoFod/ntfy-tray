package main

// 资源生成流程（通过 go generate ./cmd/ntfy-tray 或 build.bat 触发）：
//  1. 使用 internal/icon 从 app-logo.svg 渲染多尺寸 PNG 到 winres/。
//  2. 使用 tools 子模块中固定版本的 go-winres，将图标、清单（assets/app.manifest）与版本信息
//     编译为 cmd/ntfy-tray/rsrc_windows_<arch>.syso，go build 会按 GOARCH 自动链接。
// 首次在未缓存 go-winres 的机器上执行 go generate 需要联网下载构建工具（仅构建期使用，不进入主模块依赖与二进制）。

//go:generate go run ../../scripts/genicons
//go:generate go run -C ../../tools github.com/tc-hib/go-winres make --in ../winres/winres.json --out ../cmd/ntfy-tray/rsrc --arch amd64,386 --file-version=git-tag --product-version=git-tag
