package icon

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"path"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// Renderer 从给定的文件系统目录加载 SVG 图标源，并缓存解析结果用于多尺寸光栅化。
// 光栅化过程为纯 Go 实现（4×4 超采样抗锯齿），不依赖 Windows 或 CGO。
type Renderer struct {
	fsys fs.FS
	dir  string

	mu    sync.Mutex
	cache map[string]parsedSVG
}

// NewRenderer 创建一个绑定到 fsys/dir 的 SVG 渲染器。
func NewRenderer(fsys fs.FS, dir string) *Renderer {
	return &Renderer{fsys: fsys, dir: dir, cache: make(map[string]parsedSVG)}
}

type fPoint struct {
	x, y float64
}

type svgSubpath struct {
	pts    []fPoint
	closed bool
}

type svgPrim struct {
	subs    []svgSubpath
	fill    string
	stroke  string
	strokeW float64
	evenOdd bool
}

type parsedSVG struct {
	vx, vy, vw, vh float64
	prims          []svgPrim
}

func (r *Renderer) load(name string) (parsedSVG, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if doc, ok := r.cache[name]; ok {
		return doc, nil
	}
	if strings.ContainsAny(name, `/\`) || name == "" {
		return parsedSVG{}, errors.New("非法图标名称")
	}
	data, err := fs.ReadFile(r.fsys, path.Join(r.dir, name+".svg"))
	if err != nil {
		return parsedSVG{}, err
	}
	doc, err := parseSVGDoc(string(data))
	if err != nil {
		return parsedSVG{}, fmt.Errorf("解析 %s.svg 失败: %w", name, err)
	}
	r.cache[name] = doc
	return doc, nil
}

func parseSVGDoc(src string) (parsedSVG, error) {
	doc := parsedSVG{vx: 0, vy: 0, vw: 24, vh: 24}
	dec := xml.NewDecoder(strings.NewReader(src))
	type frame struct {
		tag          string
		fill, stroke string
		sw, evenOdd  string
	}
	stack := []frame{{tag: "#root", fill: "black", stroke: "none", sw: "1", evenOdd: "nonzero"}}
	cur := stack[0]
	sawRoot := false

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return doc, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			m := make(map[string]string, len(t.Attr))
			for _, a := range t.Attr {
				m[a.Name.Local] = a.Value
			}
			isContainer := t.Name.Local == "svg" || t.Name.Local == "g"
			f := frame{tag: t.Name.Local, fill: cur.fill, stroke: cur.stroke, sw: cur.sw, evenOdd: cur.evenOdd}
			if isContainer {
				if t.Name.Local == "svg" && !sawRoot {
					sawRoot = true
					if vb := strings.TrimSpace(m["viewBox"]); vb != "" {
						parts := strings.Fields(strings.ReplaceAll(vb, ",", " "))
						if len(parts) == 4 {
							var vals [4]float64
							valid := true
							for i := 0; i < 4; i++ {
								v, e := strconv.ParseFloat(parts[i], 64)
								if e != nil {
									valid = false
									break
								}
								vals[i] = v
							}
							if valid && vals[2] > 0 && vals[3] > 0 {
								doc.vx, doc.vy, doc.vw, doc.vh = vals[0], vals[1], vals[2], vals[3]
							}
						}
					}
					// 根 <svg> 默认 stroke 为 none，只有显式给出 stroke 才描边。
					f.fill, f.stroke, f.sw, f.evenOdd = "black", "none", "1", "nonzero"
				}
			}
			if v, ok := m["fill"]; ok {
				f.fill = strings.TrimSpace(v)
			}
			if v, ok := m["stroke"]; ok {
				f.stroke = strings.TrimSpace(v)
			}
			if v, ok := m["stroke-width"]; ok {
				f.sw = strings.TrimSpace(v)
			}
			if v, ok := m["fill-rule"]; ok {
				f.evenOdd = strings.TrimSpace(v)
			}
			if isContainer {
				stack = append(stack, f)
				cur = f
				continue
			}
			sw, _ := strconv.ParseFloat(strings.TrimSuffix(f.sw, "px"), 64)
			if sw <= 0 {
				sw = 1
			}
			prim := svgPrim{fill: f.fill, stroke: f.stroke, strokeW: sw, evenOdd: f.evenOdd == "evenodd"}
			switch t.Name.Local {
			case "path":
				if strings.TrimSpace(m["d"]) != "" {
					subs, err := parsePathD(m["d"])
					if err != nil {
						return doc, err
					}
					prim.subs = subs
					doc.prims = append(doc.prims, prim)
				}
			case "rect":
				x, y, w, h := attrFloat(m, "x"), attrFloat(m, "y"), attrFloat(m, "width"), attrFloat(m, "height")
				if w > 0 && h > 0 {
					rx, ry := attrFloat(m, "rx"), attrFloat(m, "ry")
					if _, ok := m["rx"]; !ok {
						rx = ry
					}
					if _, ok := m["ry"]; !ok {
						ry = rx
					}
					rx = math.Min(math.Max(0, rx), w/2)
					ry = math.Min(math.Max(0, ry), h/2)
					prim.subs = []svgSubpath{roundedRectPoly(x, y, w, h, rx, ry)}
					doc.prims = append(doc.prims, prim)
				}
			case "circle":
				cx, cy, r := attrFloat(m, "cx"), attrFloat(m, "cy"), attrFloat(m, "r")
				if r > 0 {
					prim.subs = []svgSubpath{circlePoly(cx, cy, r, r)}
					doc.prims = append(doc.prims, prim)
				}
			case "ellipse":
				cx, cy, rx, ry := attrFloat(m, "cx"), attrFloat(m, "cy"), attrFloat(m, "rx"), attrFloat(m, "ry")
				if rx > 0 && ry > 0 {
					prim.subs = []svgSubpath{circlePoly(cx, cy, rx, ry)}
					doc.prims = append(doc.prims, prim)
				}
			case "line":
				prim.fill = "none"
				prim.subs = []svgSubpath{{pts: []fPoint{{attrFloat(m, "x1"), attrFloat(m, "y1")}, {attrFloat(m, "x2"), attrFloat(m, "y2")}}}}
				doc.prims = append(doc.prims, prim)
			case "polyline", "polygon":
				pts := parseNumberList(m["points"])
				if len(pts) >= 2 {
					prim.subs = []svgSubpath{{pts: pts, closed: t.Name.Local == "polygon"}}
					doc.prims = append(doc.prims, prim)
				}
			}
		case xml.EndElement:
			if t.Name.Local == "svg" || t.Name.Local == "g" {
				if len(stack) > 1 {
					stack = stack[:len(stack)-1]
					cur = stack[len(stack)-1]
				}
			}
		}
	}
	if !sawRoot {
		return doc, errors.New("缺少 <svg> 根元素")
	}
	return doc, nil
}

func attrFloat(m map[string]string, k string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(m[k]), 64)
	return v
}

func circlePoly(cx, cy, rx, ry float64) svgSubpath {
	const n = 56
	pts := make([]fPoint, 0, n)
	for i := 0; i < n; i++ {
		a := 2 * math.Pi * float64(i) / n
		pts = append(pts, fPoint{cx + rx*math.Cos(a), cy + ry*math.Sin(a)})
	}
	return svgSubpath{pts: pts, closed: true}
}

func roundedRectPoly(x, y, w, h, rx, ry float64) svgSubpath {
	if rx <= 0 || ry <= 0 {
		return svgSubpath{pts: []fPoint{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}, closed: true}
	}
	pts := make([]fPoint, 0, 40)
	corner := func(cx, cy, startA float64) {
		for i := 0; i <= 8; i++ {
			a := startA + (math.Pi/2)*float64(i)/8
			pts = append(pts, fPoint{cx + rx*math.Cos(a), cy + ry*math.Sin(a)})
		}
	}
	corner(x+w-rx, y+ry, -math.Pi/2)
	corner(x+w-rx, y+h-ry, 0)
	corner(x+rx, y+h-ry, math.Pi/2)
	corner(x+rx, y+ry, math.Pi)
	return svgSubpath{pts: pts, closed: true}
}

func parseNumberList(s string) []fPoint {
	sc := &pathScanner{s: s}
	var nums []float64
	for {
		sc.skipSep()
		if sc.i >= len(sc.s) {
			break
		}
		v, err := sc.num()
		if err != nil {
			break
		}
		nums = append(nums, v)
	}
	pts := make([]fPoint, 0, len(nums)/2)
	for i := 0; i+1 < len(nums); i += 2 {
		pts = append(pts, fPoint{nums[i], nums[i+1]})
	}
	return pts
}

// ---------------- SVG path d 解析 ----------------

type pathScanner struct {
	s string
	i int
}

func (p *pathScanner) skipSep() {
	for p.i < len(p.s) {
		c := p.s[p.i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == ',' {
			p.i++
		} else {
			break
		}
	}
}

func (p *pathScanner) eof() bool {
	p.skipSep()
	return p.i >= len(p.s)
}

func (p *pathScanner) peekByte() byte {
	p.skipSep()
	if p.i >= len(p.s) {
		return 0
	}
	return p.s[p.i]
}

func (p *pathScanner) num() (float64, error) {
	p.skipSep()
	start := p.i
	if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
		p.i++
	}
	digits := false
	for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
		p.i++
		digits = true
	}
	if p.i < len(p.s) && p.s[p.i] == '.' {
		p.i++
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
			digits = true
		}
	}
	if !digits {
		return 0, fmt.Errorf("路径数字解析失败（位置 %d: %q）", start, p.s[start:minInt(p.i+8, len(p.s))])
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		save := p.i
		p.i++
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			p.i++
		}
		expDigits := false
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
			expDigits = true
		}
		if !expDigits {
			p.i = save
		}
	}
	return strconv.ParseFloat(p.s[start:p.i], 64)
}

func (p *pathScanner) flag() (bool, error) {
	c := p.peekByte()
	if c == '0' || c == '1' {
		p.i++
		return c == '1', nil
	}
	return false, fmt.Errorf("SVG arc 标志位无效: %q", c)
}

func parsePathD(d string) ([]svgSubpath, error) {
	sc := &pathScanner{s: d}
	var subs []svgSubpath
	var curSub svgSubpath
	flush := func() {
		if len(curSub.pts) >= 2 {
			subs = append(subs, curSub)
		}
		curSub = svgSubpath{}
	}
	appendPt := func(x, y float64) {
		curSub.pts = append(curSub.pts, fPoint{x, y})
	}

	var cx, cy, startX, startY float64
	var lastCX, lastCY, lastQX, lastQY float64
	var prevUpper byte
	lastCmd := byte(0)
	cmd := byte(0)

	for !sc.eof() {
		c := sc.peekByte()
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
			cmd = c
			sc.i++
		} else {
			if lastCmd == 0 {
				return nil, errors.New("路径数据缺少起始命令")
			}
			switch lastCmd {
			case 'M':
				cmd = 'L'
			case 'm':
				cmd = 'l'
			default:
				cmd = lastCmd
			}
		}
		rel := cmd >= 'a' && cmd <= 'z'
		up := byte(unicode.ToUpper(rune(cmd)))

		readXY := func() (float64, float64, error) {
			x, err := sc.num()
			if err != nil {
				return 0, 0, err
			}
			y, err := sc.num()
			if err != nil {
				return 0, 0, err
			}
			if rel {
				x += cx
				y += cy
			}
			return x, y, nil
		}

		switch up {
		case 'M':
			x, y, err := readXY()
			if err != nil {
				return nil, err
			}
			flush()
			cx, cy, startX, startY = x, y, x, y
			appendPt(cx, cy)
		case 'L':
			x, y, err := readXY()
			if err != nil {
				return nil, err
			}
			cx, cy = x, y
			appendPt(cx, cy)
		case 'H':
			v, err := sc.num()
			if err != nil {
				return nil, err
			}
			if rel {
				v += cx
			}
			cx = v
			appendPt(cx, cy)
		case 'V':
			v, err := sc.num()
			if err != nil {
				return nil, err
			}
			if rel {
				v += cy
			}
			cy = v
			appendPt(cx, cy)
		case 'C':
			x1, y1, err := readPair(sc)
			if err != nil {
				return nil, err
			}
			x2, y2, err := readPair(sc)
			if err != nil {
				return nil, err
			}
			x, y, err := readPair(sc)
			if err != nil {
				return nil, err
			}
			if rel {
				x1, y1 = x1+cx, y1+cy
				x2, y2 = x2+cx, y2+cy
				x, y = x+cx, y+cy
			}
			x0, y0 := cx, cy
			for k := 1; k <= 16; k++ {
				t := float64(k) / 16
				mt := 1 - t
				appendPt(mt*mt*mt*x0+3*mt*mt*t*x1+3*mt*t*t*x2+t*t*t*x, mt*mt*mt*y0+3*mt*mt*t*y1+3*mt*t*t*y2+t*t*t*y)
			}
			cx, cy, lastCX, lastCY = x, y, x2, y2
		case 'S':
			x2, y2, err := readPair(sc)
			if err != nil {
				return nil, err
			}
			x, y, err := readPair(sc)
			if err != nil {
				return nil, err
			}
			if rel {
				x2, y2 = x2+cx, y2+cy
				x, y = x+cx, y+cy
			}
			x1, y1 := cx, cy
			if prevUpper == 'C' || prevUpper == 'S' {
				x1, y1 = 2*cx-lastCX, 2*cy-lastCY
			}
			x0, y0 := cx, cy
			for k := 1; k <= 16; k++ {
				t := float64(k) / 16
				mt := 1 - t
				appendPt(mt*mt*mt*x0+3*mt*mt*t*x1+3*mt*t*t*x2+t*t*t*x, mt*mt*mt*y0+3*mt*mt*t*y1+3*mt*t*t*y2+t*t*t*y)
			}
			cx, cy, lastCX, lastCY = x, y, x2, y2
		case 'Q':
			x1, y1, err := readPair(sc)
			if err != nil {
				return nil, err
			}
			x, y, err := readPair(sc)
			if err != nil {
				return nil, err
			}
			if rel {
				x1, y1 = x1+cx, y1+cy
				x, y = x+cx, y+cy
			}
			x0, y0 := cx, cy
			for k := 1; k <= 14; k++ {
				t := float64(k) / 14
				mt := 1 - t
				appendPt(mt*mt*x0+2*mt*t*x1+t*t*x, mt*mt*y0+2*mt*t*y1+t*t*y)
			}
			cx, cy, lastQX, lastQY = x, y, x1, y1
		case 'T':
			x, y, err := readXY()
			if err != nil {
				return nil, err
			}
			x1, y1 := cx, cy
			if prevUpper == 'Q' || prevUpper == 'T' {
				x1, y1 = 2*cx-lastQX, 2*cy-lastQY
			}
			x0, y0 := cx, cy
			for k := 1; k <= 14; k++ {
				t := float64(k) / 14
				mt := 1 - t
				appendPt(mt*mt*x0+2*mt*t*x1+t*t*x, mt*mt*y0+2*mt*t*y1+t*t*y)
			}
			cx, cy, lastQX, lastQY = x, y, x1, y1
		case 'A':
			rx, err := sc.num()
			if err != nil {
				return nil, err
			}
			ry, err := sc.num()
			if err != nil {
				return nil, err
			}
			phi, err := sc.num()
			if err != nil {
				return nil, err
			}
			largeArc, err := sc.flag()
			if err != nil {
				return nil, err
			}
			sweep, err := sc.flag()
			if err != nil {
				return nil, err
			}
			x, y, err := readXY()
			if err != nil {
				return nil, err
			}
			for _, p := range arcToPoints(cx, cy, math.Abs(rx), math.Abs(ry), phi, largeArc, sweep, x, y) {
				appendPt(p.x, p.y)
			}
			cx, cy = x, y
		case 'Z':
			curSub.closed = true
			flush()
			cx, cy = startX, startY
		default:
			return nil, fmt.Errorf("不支持的 SVG 路径命令: %c", cmd)
		}
		prevUpper = up
		lastCmd = cmd
	}
	flush()
	return subs, nil
}

func readPair(sc *pathScanner) (float64, float64, error) {
	a, err := sc.num()
	if err != nil {
		return 0, 0, err
	}
	b, err := sc.num()
	if err != nil {
		return 0, 0, err
	}
	return a, b, nil
}

// arcToPoints 按 SVG 规范 F.6.5 将端点参数椭圆弧转换为中心参数并离散采样。
func arcToPoints(x1, y1, rx, ry, phiDeg float64, largeArc, sweep bool, x2, y2 float64) []fPoint {
	if rx <= 1e-9 || ry <= 1e-9 || (math.Abs(x1-x2) < 1e-12 && math.Abs(y1-y2) < 1e-12) {
		return nil
	}
	phi := phiDeg * math.Pi / 180
	cosP, sinP := math.Cos(phi), math.Sin(phi)
	dx, dy := (x1-x2)/2, (y1-y2)/2
	x1p := cosP*dx + sinP*dy
	y1p := -sinP*dx + cosP*dy

	lambda := x1p*x1p/(rx*rx) + y1p*y1p/(ry*ry)
	if lambda > 1 {
		s := math.Sqrt(lambda)
		rx *= s
		ry *= s
	}
	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	coef := 0.0
	if den > 1e-12 {
		coef = math.Sqrt(math.Max(0, num/den))
	}
	if largeArc == sweep {
		coef = -coef
	}
	cxp := coef * (rx * y1p / ry)
	cyp := coef * (-ry * x1p / rx)
	cx := cosP*cxp - sinP*cyp + (x1+x2)/2
	cy := sinP*cxp + cosP*cyp + (y1+y2)/2

	u1 := math.Atan2((y1p-cyp)/ry, (x1p-cxp)/rx)
	u2 := math.Atan2((-y1p-cyp)/ry, (-x1p-cxp)/rx)
	dt := u2 - u1
	if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	} else if sweep && dt < 0 {
		dt += 2 * math.Pi
	}
	n := int(math.Ceil(math.Abs(dt) / (math.Pi / 32)))
	if n < 8 {
		n = 8
	}
	pts := make([]fPoint, 0, n)
	for k := 1; k <= n; k++ {
		t := u1 + dt*float64(k)/float64(n)
		px := cx + cosP*rx*math.Cos(t) - sinP*ry*math.Sin(t)
		py := cy + sinP*rx*math.Cos(t) + cosP*ry*math.Sin(t)
		pts = append(pts, fPoint{px, py})
	}
	return pts
}

// ---------------- 颜色与光栅化 ----------------

func svgColor(s string, currentColor uint32) (uint8, uint8, uint8, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "none", "transparent":
		return 0, 0, 0, false
	case "currentcolor":
		return uint8(currentColor & 0xFF), uint8((currentColor >> 8) & 0xFF), uint8((currentColor >> 16) & 0xFF), true
	case "white":
		return 255, 255, 255, true
	case "black":
		return 0, 0, 0, true
	}
	if strings.HasPrefix(s, "#") {
		h := s[1:]
		if len(h) == 3 {
			r := hexDigit(h[0])
			g := hexDigit(h[1])
			b := hexDigit(h[2])
			return uint8(r * 17), uint8(g * 17), uint8(b * 17), true
		}
		if len(h) == 6 {
			v, err := strconv.ParseUint(h, 16, 32)
			if err == nil {
				return uint8(v >> 16), uint8(v >> 8), uint8(v), true
			}
		}
	}
	return 0, 0, 0, true
}

func hexDigit(b byte) int {
	switch {
	case b >= '0' && b <= '9':
		return int(b - '0')
	case b >= 'a' && b <= 'f':
		return int(b-'a') + 10
	}
	return 0
}

type floatBufs struct {
	r, g, b, a, cov []float32
}

var svgScratch floatBufs

func (fb *floatBufs) ensure(n int) {
	if cap(fb.r) < n {
		fb.r = make([]float32, n)
		fb.g = make([]float32, n)
		fb.b = make([]float32, n)
		fb.a = make([]float32, n)
		fb.cov = make([]float32, n)
	}
	fb.r = fb.r[:n]
	fb.g = fb.g[:n]
	fb.b = fb.b[:n]
	fb.a = fb.a[:n]
	fb.cov = fb.cov[:n]
}

// rasterizeSVG 以 4x4 超采样渲染 SVG 为预乘 BGRA 像素缓冲（AlphaBlend / 32bpp DIB 直接可用）。
func rasterizeSVG(doc parsedSVG, pxW, pxH int, currentColor uint32) []byte {
	if pxW <= 0 || pxH <= 0 {
		return nil
	}
	const ss = 4
	bw, bh := pxW*ss, pxH*ss
	fb := &svgScratch
	fb.ensure(bw * bh)
	for i := range fb.r {
		fb.r[i], fb.g[i], fb.b[i], fb.a[i] = 0, 0, 0, 0
	}

	scale := math.Min(float64(pxW)/doc.vw, float64(pxH)/doc.vh)
	ox := (float64(pxW)-doc.vw*scale)/2 - doc.vx*scale
	oy := (float64(pxH)-doc.vh*scale)/2 - doc.vy*scale
	sx := func(x float64) float64 { return (x*scale + ox) * ss }
	sy := func(y float64) float64 { return (y*scale + oy) * ss }

	blendPixel := func(idx int, r, g, b uint8, alpha float64) {
		if alpha <= 0 {
			return
		}
		if alpha > 1 {
			alpha = 1
		}
		a := float32(alpha)
		inv := 1 - a
		fb.r[idx] = (float32(r) / 255 * a) + fb.r[idx]*inv
		fb.g[idx] = (float32(g) / 255 * a) + fb.g[idx]*inv
		fb.b[idx] = (float32(b) / 255 * a) + fb.b[idx]*inv
		fb.a[idx] = a + fb.a[idx]*inv
	}

	for _, pr := range doc.prims {
		if len(pr.subs) == 0 {
			continue
		}
		// 预先转换到超采样坐标。
		type poly struct {
			pts    []fPoint
			closed bool
		}
		polys := make([]poly, 0, len(pr.subs))
		minX, minY := math.MaxFloat64, math.MaxFloat64
		maxX, maxY := -math.MaxFloat64, -math.MaxFloat64
		for _, sp := range pr.subs {
			p := poly{pts: make([]fPoint, len(sp.pts)), closed: sp.closed}
			for i, pt := range sp.pts {
				q := fPoint{sx(pt.x), sy(pt.y)}
				p.pts[i] = q
				if q.x < minX {
					minX = q.x
				}
				if q.x > maxX {
					maxX = q.x
				}
				if q.y < minY {
					minY = q.y
				}
				if q.y > maxY {
					maxY = q.y
				}
			}
			polys = append(polys, p)
		}

		if sr, sg, sb, ok := svgColor(pr.fill, currentColor); ok {
			bx0 := clampInt(int(math.Floor(minX)), 0, bw-1)
			bx1 := clampInt(int(math.Ceil(maxX)), 0, bw-1)
			by0 := clampInt(int(math.Floor(minY)), 0, bh-1)
			by1 := clampInt(int(math.Ceil(maxY)), 0, bh-1)
			for py := by0; py <= by1; py++ {
				fy := float64(py) + 0.5
				for px := bx0; px <= bx1; px++ {
					fx := float64(px) + 0.5
					wind := 0
					for _, p := range polys {
						n := len(p.pts)
						if n < 2 {
							continue
						}
						for i := 0; i < n; i++ {
							a := p.pts[i]
							b := p.pts[(i+1)%n]
							if (a.y <= fy && b.y > fy) || (b.y <= fy && a.y > fy) {
								cross := (b.x-a.x)*(fy-a.y) - (fx-a.x)*(b.y-a.y)
								if b.y > a.y && cross > 0 {
									wind++
								} else if b.y < a.y && cross < 0 {
									wind--
								}
							}
						}
					}
					inside := wind != 0
					if pr.evenOdd {
						inside = wind%2 != 0
					}
					if inside {
						blendPixel(py*bw+px, sr, sg, sb, 1)
					}
				}
			}
		}

		if sr, sg, sb, ok := svgColor(pr.stroke, currentColor); ok && pr.strokeW > 0 {
			radius := pr.strokeW * scale * ss / 2
			if radius < 0.35 {
				radius = 0.35
			}
			cov := fb.cov
			for i := range cov {
				cov[i] = 0
			}
			drawSeg := func(x0, y0, x1, y1 float64) {
				dx, dy := x1-x0, y1-y0
				lenSq := dx*dx + dy*dy
				pad := radius + 1.0
				bx0 := clampInt(int(math.Floor(math.Min(x0, x1)-pad)), 0, bw-1)
				bx1 := clampInt(int(math.Ceil(math.Max(x0, x1)+pad)), 0, bw-1)
				by0 := clampInt(int(math.Floor(math.Min(y0, y1)-pad)), 0, bh-1)
				by1 := clampInt(int(math.Ceil(math.Max(y0, y1)+pad)), 0, bh-1)
				for py := by0; py <= by1; py++ {
					pyF := float64(py) + 0.5
					for px := bx0; px <= bx1; px++ {
						pxF := float64(px) + 0.5
						t := 0.0
						if lenSq > 1e-9 {
							t = ((pxF-x0)*dx + (pyF-y0)*dy) / lenSq
							if t < 0 {
								t = 0
							} else if t > 1 {
								t = 1
							}
						}
						cx := x0 + t*dx
						cy := y0 + t*dy
						dist := math.Hypot(pxF-cx, pyF-cy)
						a := radius + 0.5 - dist
						if a > 0 {
							if a > 1 {
								a = 1
							}
							idx := py*bw + px
							if float32(a) > cov[idx] {
								cov[idx] = float32(a)
							}
						}
					}
				}
			}
			for _, p := range polys {
				n := len(p.pts)
				for i := 0; i+1 < n; i++ {
					drawSeg(p.pts[i].x, p.pts[i].y, p.pts[i+1].x, p.pts[i+1].y)
				}
				if p.closed && n >= 2 {
					drawSeg(p.pts[n-1].x, p.pts[n-1].y, p.pts[0].x, p.pts[0].y)
				}
			}
			for i, a := range cov {
				if a > 0 {
					blendPixel(i, sr, sg, sb, float64(a))
				}
			}
		}
	}

	out := make([]byte, pxW*pxH*4)
	for y := 0; y < pxH; y++ {
		for x := 0; x < pxW; x++ {
			var sr, sg, sb, sa float32
			for syOff := 0; syOff < ss; syOff++ {
				row := (y*ss + syOff) * bw
				col := x * ss
				sr += fb.r[row+col] + fb.r[row+col+1] + fb.r[row+col+2] + fb.r[row+col+3]
				sg += fb.g[row+col] + fb.g[row+col+1] + fb.g[row+col+2] + fb.g[row+col+3]
				sb += fb.b[row+col] + fb.b[row+col+1] + fb.b[row+col+2] + fb.b[row+col+3]
				sa += fb.a[row+col] + fb.a[row+col+1] + fb.a[row+col+2] + fb.a[row+col+3]
			}
			n := float32(ss * ss)
			r := clamp255(int(sr/n*255 + 0.5))
			g := clamp255(int(sg/n*255 + 0.5))
			b := clamp255(int(sb/n*255 + 0.5))
			a := clamp255(int(sa/n*255 + 0.5))
			di := (y*pxW + x) * 4
			// 输出预乘 BGRA。
			out[di+0] = byte(minInt(b, a))
			out[di+1] = byte(minInt(g, a))
			out[di+2] = byte(minInt(r, a))
			out[di+3] = byte(a)
		}
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func clampInt(v, lo, hi int) int {
	if lo > hi {
		lo, hi = hi, lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clamp255(v int) int {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

// Render 按指定像素尺寸与 currentColor 渲染内嵌 SVG，返回预乘 Alpha 的 BGRA 像素缓冲（长度 pxW*pxH*4）。
func (r *Renderer) Render(name string, pxW, pxH int, currentColor uint32) ([]byte, error) {
	doc, err := r.load(name)
	if err != nil {
		return nil, err
	}
	return rasterizeSVG(doc, pxW, pxH, currentColor), nil
}
