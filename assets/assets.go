// Package assets 内嵌应用的 SVG 矢量图标源，供运行时绘制、测试与图标资源生成复用。
package assets

import "embed"

// Icons 包含 assets/icons 目录下的全部 SVG 图标源文件，文件路径形如 "icons/app-logo.svg"。
//
//go:embed icons/*.svg
var Icons embed.FS

// IconPNG 是应用主 Logo 的 256×256 PNG 位图，供系统通知卡片内嵌显示软件图标。
//
//go:embed icon.png
var IconPNG []byte
