package artwork

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"

	"golang.org/x/image/draw"
)

// SquareFit turns a video thumbnail (16:9, or 4:3 with black bars) into a square cover:
// black bars are trimmed and the rest is centre-cropped to 1:1 (zoomed in, sides cut off).
// It returns changed=false (and nil) when the image is already square without bars.
func SquareFit(src []byte, size, quality int) (out []byte, changed bool, err error) {
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, false, fmt.Errorf("artwork: %w", err)
	}
	b := img.Bounds()
	r := trimBars(img)
	if r == b && b.Dx() == b.Dy() {
		return nil, false, nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	side := min(r.Dx(), r.Dy())
	crop := image.Rect(0, 0, side, side).Add(image.Pt(r.Min.X+(r.Dx()-side)/2, r.Min.Y+(r.Dy()-side)/2))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, crop, draw.Src, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, false, err
	}
	return buf.Bytes(), true, nil
}

func lum(c color.Color) int {
	r, g, b, _ := c.RGBA()
	return int((299*r + 587*g + 114*b) / 1000 >> 8)
}

// trimBars returns the bounds without black bars (letterbox / pillarbox) along the edges.
// A line is a bar when almost all of it is near black. At least 40% of each side is kept.
func trimBars(img image.Image) image.Rectangle {
	b := img.Bounds()
	dark := func(n int, at func(i int) color.Color) bool {
		step := max(1, n/64)
		total, black := 0, 0
		for i := 0; i < n; i += step {
			total++
			if lum(at(i)) < 30 {
				black++
			}
		}
		return black*100 >= total*97
	}
	row := func(y int) bool { return dark(b.Dx(), func(i int) color.Color { return img.At(b.Min.X+i, y) }) }
	col := func(x int, r image.Rectangle) bool {
		return dark(r.Dy(), func(i int) color.Color { return img.At(x, r.Min.Y+i) })
	}
	r := b
	for r.Min.Y < b.Max.Y && row(r.Min.Y) {
		r.Min.Y++
	}
	for r.Max.Y > r.Min.Y && row(r.Max.Y-1) {
		r.Max.Y--
	}
	if r.Dy() < b.Dy()*4/10 {
		r.Min.Y, r.Max.Y = b.Min.Y, b.Max.Y // (almost) all dark: leave it
	}
	for r.Min.X < b.Max.X && col(r.Min.X, r) {
		r.Min.X++
	}
	for r.Max.X > r.Min.X && col(r.Max.X-1, r) {
		r.Max.X--
	}
	if r.Dx() < b.Dx()*4/10 {
		r.Min.X, r.Max.X = b.Min.X, b.Max.X
	}
	// ignore slivers (JPEG noise at the very edge)
	if r.Min.Y-b.Min.Y < b.Dy()/50 {
		r.Min.Y = b.Min.Y
	}
	if b.Max.Y-r.Max.Y < b.Dy()/50 {
		r.Max.Y = b.Max.Y
	}
	if r.Min.X-b.Min.X < b.Dx()/50 {
		r.Min.X = b.Min.X
	}
	if b.Max.X-r.Max.X < b.Dx()/50 {
		r.Max.X = b.Max.X
	}
	return r
}

// Crop cuts the square (x, y, side) out of src (pixel coordinates of the decoded picture) and
// encodes it as a size×size JPEG. The square may be larger than the picture or reach past its
// edges (zoomed out to show a wide thumbnail whole): the uncovered part is black.
func Crop(src []byte, x, y, side, size, quality int) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("artwork: %w", err)
	}
	b := img.Bounds()
	side = max(1, side)
	crop := image.Rect(0, 0, side, side).Add(b.Min).Add(image.Pt(x, y))
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	if r := crop.Intersect(b); !r.Empty() {
		scale := float64(size) / float64(side)
		at := func(p image.Point) image.Point {
			return image.Pt(int(float64(p.X-crop.Min.X)*scale+0.5), int(float64(p.Y-crop.Min.Y)*scale+0.5))
		}
		if dr := (image.Rectangle{Min: at(r.Min), Max: at(r.Max)}); !dr.Empty() {
			draw.CatmullRom.Scale(dst, dr, img, r, draw.Src, nil)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Fit scales src down so that its longer side is at most maxSide (as JPEG), and returns its
// original size. Used to show a picture in the crop editor.
func Fit(src []byte, maxSide, quality int) (out []byte, w, h int, err error) {
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("artwork: %w", err)
	}
	b := img.Bounds()
	w, h = b.Dx(), b.Dy()
	scale := min(1, float64(maxSide)/float64(max(w, h)))
	dw, dh := max(1, int(float64(w)*scale+0.5)), max(1, int(float64(h)*scale+0.5))
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), w, h, nil
}
