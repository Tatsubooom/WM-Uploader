// Package artwork prepares cover images for the device:
// centre-crop to a square, resize, and re-encode as baseline JPEG without metadata.
package artwork

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // decoders
	"os"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// DefaultSize is used when no size is given. It will be fixed once the device test (T4) tells us
// which sizes the NW-S706F displays.
const DefaultSize = 240

// Prepare converts any JPEG/PNG/WebP image into a size×size baseline JPEG.
func Prepare(src []byte, size, quality int) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("artwork: %w", err)
	}
	b := img.Bounds()
	side := min(b.Dx(), b.Dy())
	crop := image.Rect(0, 0, side, side).Add(image.Pt(b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2))
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, crop, draw.Src, nil)
	var out bytes.Buffer
	// image/jpeg always writes baseline (non-progressive) 4:2:0 JFIF without EXIF.
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// PrepareFramed is Prepare for the device: contrast and saturation are raised, because the
// player's small LCD looks washed out and blurry, and a 1-pixel white frame makes the picture
// stand out on its screen.
func PrepareFramed(src []byte, size, quality int) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("artwork: %w", err)
	}
	dst := square(img, size)
	Enhance(dst)
	white := color.RGBA{255, 255, 255, 255}
	for i := 0; i < size; i++ {
		dst.Set(i, 0, white)
		dst.Set(i, size-1, white)
		dst.Set(0, i, white)
		dst.Set(size-1, i, white)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func square(img image.Image, size int) *image.RGBA {
	b := img.Bounds()
	side := min(b.Dx(), b.Dy())
	crop := image.Rect(0, 0, side, side).Add(image.Pt(b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2))
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, crop, draw.Src, nil)
	return dst
}

// ToJPEG re-encodes any JPEG/PNG/WebP picture as JPEG at its own size.
func ToJPEG(src []byte, quality int) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("artwork: %w", err)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// PrepareFile is Prepare for a file on disk.
func PrepareFile(path string, size, quality int) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Prepare(b, size, quality)
}

// Contrast and Saturation used by Enhance (1 = unchanged).
const (
	Contrast   = 1.3
	Saturation = 1.2
)

// Enhance raises contrast (around mid grey) and saturation in place.
func Enhance(img *image.RGBA) {
	var lut [256]uint8
	for i := range lut {
		v := (float64(i)-128)*Contrast + 128
		lut[i] = clamp(v)
	}
	p := img.Pix
	for i := 0; i+3 < len(p); i += 4 {
		r, g, b := float64(p[i]), float64(p[i+1]), float64(p[i+2])
		y := 0.299*r + 0.587*g + 0.114*b
		r, g, b = y+(r-y)*Saturation, y+(g-y)*Saturation, y+(b-y)*Saturation
		p[i], p[i+1], p[i+2] = lut[clamp(r)], lut[clamp(g)], lut[clamp(b)]
	}
}

func clamp(v float64) uint8 {
	switch {
	case v < 0:
		return 0
	case v > 255:
		return 255
	}
	return uint8(v + 0.5)
}
