//go:build !windows

package main

import "fmt"

func main() {
	fmt.Println("ntfy-tray 是 ntfy 的 Windows 轻量客户端，请在 Windows 10/11 上构建运行。")
	fmt.Println("项目主页：https://github.com/MasoFod/ntfy-tray")
}
