package server

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	minImageEdge   = 64
	maxImageEdge   = 4096
	maxImageSource = 25 << 20
)

type resizeBox struct {
	width  int
	height int
}

// parseResizeBox reads w and h from the query. Both are optional.
func parseResizeBox(q url.Values) (resizeBox, bool, error) {
	width, hasW, err := queryPositive(q, "w")
	if err != nil {
		return resizeBox{}, false, err
	}
	height, hasH, err := queryPositive(q, "h")
	if err != nil {
		return resizeBox{}, false, err
	}
	if !hasW && !hasH {
		return resizeBox{}, false, nil
	}
	return resizeBox{width: width, height: height}, true, nil
}

func queryPositive(q url.Values, key string) (int, bool, error) {
	value := q.Get(key)
	if value == "" {
		value = q.Get(strings.ToUpper(key))
	}
	if value == "" {
		return 0, false, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < minImageEdge || n > maxImageEdge {
		return 0, true, fmt.Errorf("%s must be between %d and %d", key, minImageEdge, maxImageEdge)
	}
	return n, true, nil
}

func (b resizeBox) withinOriginal(srcW, srcH int) error {
	if b.width > 0 && b.width > srcW {
		return fmt.Errorf("w cannot be larger than the original width")
	}
	if b.height > 0 && b.height > srcH {
		return fmt.Errorf("h cannot be larger than the original height")
	}
	return nil
}

func isRasterImage(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".jpe", ".jfif", ".png", ".gif":
		return true
	default:
		return false
	}
}

// fitImageSize returns the output size inside the requested box without upscaling.
func fitImageSize(srcW, srcH, reqW, reqH int) (int, int) {
	if srcW <= 0 || srcH <= 0 {
		return srcW, srcH
	}
	if reqW <= 0 && reqH <= 0 {
		return srcW, srcH
	}
	if reqW <= 0 {
		if reqH >= srcH {
			return srcW, srcH
		}
		w := int(math.Round(float64(srcW) * float64(reqH) / float64(srcH)))
		if w < 1 {
			w = 1
		}
		return w, reqH
	}
	if reqH <= 0 {
		if reqW >= srcW {
			return srcW, srcH
		}
		h := int(math.Round(float64(srcH) * float64(reqW) / float64(srcW)))
		if h < 1 {
			h = 1
		}
		return reqW, h
	}
	if srcW <= reqW && srcH <= reqH {
		return srcW, srcH
	}
	scaleW := float64(reqW) / float64(srcW)
	scaleH := float64(reqH) / float64(srcH)
	scale := scaleW
	if scaleH < scale {
		scale = scaleH
	}
	w := int(math.Round(float64(srcW) * scale))
	h := int(math.Round(float64(srcH) * scale))
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	if w > reqW {
		w = reqW
	}
	if h > reqH {
		h = reqH
	}
	return w, h
}

func resizeImageBytes(name string, data []byte, box resizeBox) ([]byte, string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("unsupported image")
	}
	if cfg.Width > 0 && cfg.Height > 0 && cfg.Width*cfg.Height > 40_000_000 {
		return nil, "", fmt.Errorf("image is too large")
	}
	if err := box.withinOriginal(cfg.Width, cfg.Height); err != nil {
		return nil, "", err
	}
	outW, outH := fitImageSize(cfg.Width, cfg.Height, box.width, box.height)
	ext := strings.ToLower(filepath.Ext(name))
	contentType := imageContentType(ext, format)
	if outW == cfg.Width && outH == cfg.Height {
		return data, contentType, nil
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("unsupported image")
	}
	resized := resizeBilinear(img, outW, outH)
	encoded, contentType, err := encodeResized(ext, resized)
	if err != nil {
		return nil, "", err
	}
	return encoded, contentType, nil
}

func imageContentType(ext, format string) string {
	switch ext {
	case ".jpg", ".jpeg", ".jpe", ".jfif":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	}
	switch format {
	case "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "gif":
		return "image/gif"
	default:
		return "application/octet-stream"
	}
}

func encodeResized(ext string, img image.Image) ([]byte, string, error) {
	var buf bytes.Buffer
	switch ext {
	case ".jpg", ".jpeg", ".jpe", ".jfif":
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
			return nil, "", err
		}
		return buf.Bytes(), "image/jpeg", nil
	case ".gif":
		if err := gif.Encode(&buf, img, nil); err != nil {
			return nil, "", err
		}
		return buf.Bytes(), "image/gif", nil
	default:
		if err := png.Encode(&buf, img); err != nil {
			return nil, "", err
		}
		return buf.Bytes(), "image/png", nil
	}
}

func resizeBilinear(src image.Image, dw, dh int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	bounds := src.Bounds()
	sw, sh := bounds.Dx(), bounds.Dy()
	if sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0 {
		return dst
	}
	for y := 0; y < dh; y++ {
		fy := (float64(y)+0.5)*float64(sh)/float64(dh) - 0.5
		y0 := int(math.Floor(fy))
		wy := fy - float64(y0)
		if y0 < 0 {
			y0 = 0
			wy = 0
		}
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
			wy = 0
		}
		for x := 0; x < dw; x++ {
			fx := (float64(x)+0.5)*float64(sw)/float64(dw) - 0.5
			x0 := int(math.Floor(fx))
			wx := fx - float64(x0)
			if x0 < 0 {
				x0 = 0
				wx = 0
			}
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
				wx = 0
			}
			c00 := src.At(bounds.Min.X+x0, bounds.Min.Y+y0)
			c10 := src.At(bounds.Min.X+x1, bounds.Min.Y+y0)
			c01 := src.At(bounds.Min.X+x0, bounds.Min.Y+y1)
			c11 := src.At(bounds.Min.X+x1, bounds.Min.Y+y1)
			dst.SetRGBA(x, y, blendRGBA(c00, c10, c01, c11, wx, wy))
		}
	}
	return dst
}

func blendRGBA(c00, c10, c01, c11 color.Color, wx, wy float64) color.RGBA {
	r00, g00, b00, a00 := c00.RGBA()
	r10, g10, b10, a10 := c10.RGBA()
	r01, g01, b01, a01 := c01.RGBA()
	r11, g11, b11, a11 := c11.RGBA()
	lerp := func(a, b uint32, t float64) float64 {
		return float64(a) + (float64(b)-float64(a))*t
	}
	topR, topG, topB, topA := lerp(r00, r10, wx), lerp(g00, g10, wx), lerp(b00, b10, wx), lerp(a00, a10, wx)
	botR, botG, botB, botA := lerp(r01, r11, wx), lerp(g01, g11, wx), lerp(b01, b11, wx), lerp(a01, a11, wx)
	to8 := func(v float64) uint8 {
		n := v / 257
		if n < 0 {
			return 0
		}
		if n > 255 {
			return 255
		}
		return uint8(math.Round(n))
	}
	return color.RGBA{
		R: to8(topR + (botR-topR)*wy),
		G: to8(topG + (botG-topG)*wy),
		B: to8(topB + (botB-topB)*wy),
		A: to8(topA + (botA-topA)*wy),
	}
}
