package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func smoothstep(edge0, edge1, x float64) float64 {
	t := clamp01((x - edge0) / (edge1 - edge0))
	return t * t * (3 - 2*t)
}

// sdRoundedBox 返回点 (px, py) 到中心在 (cx, cy)、半宽高 (bx, by)、圆角半径 r 的有符号距离
func sdRoundedBox(px, py, cx, cy, bx, by, r float64) float64 {
	dx := math.Abs(px-cx) - bx + r
	dy := math.Abs(py-cy) - by + r
	ox := math.Max(dx, 0)
	oy := math.Max(dy, 0)
	return math.Sqrt(ox*ox+oy*oy) + math.Min(math.Max(dx, dy), 0) - r
}

// sdSegment 返回点 (px, py) 到线段 (ax, ay)-(bx, by) 的距离
func sdSegment(px, py, ax, ay, bx, by float64) float64 {
	pax, pay := px-ax, py-ay
	bax, bay := bx-ax, by-ay
	den := bax*bax + bay*bay
	h := 0.0
	if den > 0 {
		h = clamp01((pax*bax + pay*bay) / den)
	}
	dx := pax - bax*h
	dy := pay - bay*h
	return math.Sqrt(dx*dx + dy*dy)
}

func blend(bg, fg color.RGBA, alpha float64) color.RGBA {
	a := clamp01(alpha)
	return color.RGBA{
		R: uint8(math.Round(float64(bg.R)*(1-a) + float64(fg.R)*a)),
		G: uint8(math.Round(float64(bg.G)*(1-a) + float64(fg.G)*a)),
		B: uint8(math.Round(float64(bg.B)*(1-a) + float64(fg.B)*a)),
		A: 255,
	}
}

func main() {
	const size = 1024
	img := image.NewRGBA(image.Rect(0, 0, size, size))

	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	softWhite := color.RGBA{R: 235, G: 242, B: 255, A: 255}
	accent := color.RGBA{R: 56, G: 189, B: 248, A: 255}

	for y := 0; y < size; y++ {
		ny := float64(y) / float64(size-1)
		for x := 0; x < size; x++ {
			nx := float64(x) / float64(size-1)

			// 深蓝到靛紫对角线渐变 + 轻微径向高光
			t := clamp01(0.55*nx + 0.45*ny)
			r := 22.0*(1-t) + 79.0*t
			g := 46.0*(1-t) + 52.0*t
			b := 125.0*(1-t) + 178.0*t

			dx := nx - 0.3
			dy := ny - 0.25
			glow := math.Exp(-(dx*dx + dy*dy) * 3.5)
			r += glow * 26
			g += glow * 38
			b += glow * 52

			bg := color.RGBA{
				R: uint8(math.Min(255, math.Round(r))),
				G: uint8(math.Min(255, math.Round(g))),
				B: uint8(math.Min(255, math.Round(b))),
				A: 255,
			}

			px := float64(x)
			py := float64(y)

			// 居中极简剪贴板外框（描边）
			outer := sdRoundedBox(px, py, 512, 536, 236, 276, 54)
			inner := sdRoundedBox(px, py, 512, 536, 200, 240, 34)
			frameDist := math.Max(outer, -inner)
			// 顶部预留夹子缺口
			clipCut := sdRoundedBox(px, py, 512, 260, 96, 36, 18)
			if clipCut < 0 {
				frameDist = 100
			}
			frameAlpha := 1.0 - smoothstep(-1.5, 1.5, frameDist)
			bg = blend(bg, softWhite, frameAlpha*0.95)

			// 顶部剪贴板夹子
			clipDist := sdRoundedBox(px, py, 512, 248, 86, 36, 20)
			clipAlpha := 1.0 - smoothstep(-1.5, 1.5, clipDist)
			bg = blend(bg, white, clipAlpha)

			// 内部双向传输箭头（右向 + 左向）
			// 上方右箭头：y = 472
			d1 := sdSegment(px, py, 392, 466, 632, 466)
			d2 := sdSegment(px, py, 580, 416, 634, 466)
			d3 := sdSegment(px, py, 580, 516, 634, 466)
			topArrow := math.Min(d1, math.Min(d2, d3)) - 18
			topAlpha := 1.0 - smoothstep(-1.5, 1.5, topArrow)
			bg = blend(bg, white, topAlpha)

			// 下方左箭头：y = 608
			d4 := sdSegment(px, py, 392, 608, 632, 608)
			d5 := sdSegment(px, py, 444, 558, 390, 608)
			d6 := sdSegment(px, py, 444, 658, 390, 608)
			botArrow := math.Min(d4, math.Min(d5, d6)) - 18
			botAlpha := 1.0 - smoothstep(-1.5, 1.5, botArrow)
			bg = blend(bg, accent, botAlpha)

			img.SetRGBA(x, y, bg)
		}
	}

	targets := []string{
		filepath.Join("ios", "AppIcon.png"),
		filepath.Join("ios", "ORTTP", "Assets.xcassets", "AppIcon.appiconset", "AppIcon.png"),
	}
	for _, target := range targets {
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			panic(err)
		}
		f, err := os.Create(target)
		if err != nil {
			panic(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			panic(err)
		}
		if err := f.Close(); err != nil {
			panic(err)
		}
	}
}
