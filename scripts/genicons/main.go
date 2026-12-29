// Command genicons 使用项目内置的纯 Go SVG 光栅化器（internal/icon），
// 从 assets/icons/app-logo.svg 渲染多尺寸 PNG 图标，供 go-winres 嵌入 exe 与 README 展示使用。
package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	"github.com/MasoFod/ntfy-tray/assets"
	"github.com/MasoFod/ntfy-tray/internal/icon"
)

var sizes = []int{16, 24, 32, 48, 64, 128, 256}

func findRepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "assets", "icons", "app-logo.svg")); err == nil {
				return dir, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("未找到仓库根目录（包含 go.mod 与 assets/icons/app-logo.svg）")
		}
		dir = parent
	}
}

func renderPNG(r *icon.Renderer, size int) ([]byte, error) {
	bgra, err := r.Render("app-logo", size, size, 0xFFFFFF)
	if err != nil {
		return nil, err
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			i := (y*size + x) * 4
			b, g, rr, a := uint32(bgra[i]), uint32(bgra[i+1]), uint32(bgra[i+2]), uint32(bgra[i+3])
			if a == 0 {
				continue
			}
			// 光栅化输出为预乘 Alpha，转换为 PNG 直存 Alpha 时需反预乘。
			if a < 255 {
				rr = rr * 255 / a
				g = g * 255 / a
				b = b * 255 / a
			}
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(rr), G: uint8(g), B: uint8(b), A: uint8(a)})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func main() {
	root, err := findRepoRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, "genicons:", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(filepath.Join(root, "winres"), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "genicons:", err)
		os.Exit(1)
	}

	r := icon.NewRenderer(assets.Icons, "icons")
	var largest []byte
	for _, size := range sizes {
		data, err := renderPNG(r, size)
		if err != nil {
			fmt.Fprintln(os.Stderr, "genicons:", err)
			os.Exit(1)
		}
		out := filepath.Join(root, "winres", fmt.Sprintf("icon%d.png", size))
		if err := os.WriteFile(out, data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "genicons:", err)
			os.Exit(1)
		}
		rel, _ := filepath.Rel(root, out)
		fmt.Printf("generated %s (%d bytes)\n", filepath.ToSlash(rel), len(data))
		if size == 256 {
			largest = data
		}
	}
	// 同步输出一份高清 Logo 供 README 展示。
	logoPath := filepath.Join(root, "assets", "icon.png")
	if err := os.WriteFile(logoPath, largest, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "genicons:", err)
		os.Exit(1)
	}
}
