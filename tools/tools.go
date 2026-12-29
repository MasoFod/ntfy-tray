//go:build tools

// Package tools 记录仅用于构建期嵌入 Windows 资源的工具依赖（与主模块隔离，不进入程序二进制）。
package tools

import _ "github.com/tc-hib/go-winres"
