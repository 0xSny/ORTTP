package main

import (
	"bytes"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const thumbMaxWidth = 480

// buildThumbnail 尝试解码图片并生成最大宽度 480px 的 JPEG 缩略图。
// 若解码失败（例如 HEIC 等），返回宽高 0 及空缩略图文件名，上层优雅降级为原图。
func buildThumbnail(raw []byte, filesDir string, thumbName string) (width int, height int, createdThumb string) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return 0, 0, ""
	}
	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	if w <= 0 || h <= 0 {
		return 0, 0, ""
	}

	target := img
	if w > thumbMaxWidth {
		newW := thumbMaxWidth
		newH := int(float64(h) * (float64(newW) / float64(w)))
		if newH < 1 {
			newH = 1
		}
		dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, draw.Over, nil)
		target = dst
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, target, &jpeg.Options{Quality: 82}); err != nil {
		return w, h, ""
	}
	if err := os.WriteFile(filepath.Join(filesDir, thumbName), buf.Bytes(), 0o644); err != nil {
		return w, h, ""
	}
	return w, h, thumbName
}
