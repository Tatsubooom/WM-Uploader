package artwork

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func encode(t *testing.T, img image.Image) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// picture fills r with a bright gradient, the rest black.
func picture(w, h int, r image.Rectangle) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{0, 0, 0, 255}
			if image.Pt(x, y).In(r) {
				c = color.RGBA{uint8(100 + x%150), 200, uint8(80 + y%150), 255}
			}
			img.Set(x, y, c)
		}
	}
	return img
}

func TestTrimBars(t *testing.T) {
	// 4:3 with letterbox bars around a 16:9 picture (like YouTube hqdefault)
	img := picture(480, 360, image.Rect(0, 45, 480, 315))
	if r := trimBars(img); r != image.Rect(0, 45, 480, 315) {
		t.Errorf("letterbox: %v", r)
	}
	// square album art inside a 16:9 frame (pillarbox)
	img = picture(1280, 720, image.Rect(280, 0, 1000, 720))
	if r := trimBars(img); r != image.Rect(280, 0, 1000, 720) {
		t.Errorf("pillarbox: %v", r)
	}
	// no bars
	img = picture(1280, 720, image.Rect(0, 0, 1280, 720))
	if r := trimBars(img); r != img.Bounds() {
		t.Errorf("full: %v", r)
	}
}

func TestSquareFit(t *testing.T) {
	// 16:9: centre-cropped to 1:1, no dark bands
	out, changed, err := SquareFit(encode(t, picture(1280, 720, image.Rect(0, 0, 1280, 720))), 600, 90)
	if err != nil || !changed {
		t.Fatal(err, changed)
	}
	img, _ := jpeg.Decode(bytes.NewReader(out))
	if img.Bounds().Dx() != 600 || img.Bounds().Dy() != 600 {
		t.Fatalf("size %v", img.Bounds())
	}
	for _, p := range []image.Point{{300, 3}, {300, 596}, {3, 300}} {
		if l := lum(img.At(p.X, p.Y)); l < 100 {
			t.Errorf("dark at %v: %d", p, l)
		}
	}
	// 4:3 with letterbox: bars trimmed before cropping
	out, _, _ = SquareFit(encode(t, picture(480, 360, image.Rect(0, 45, 480, 315))), 600, 90)
	img, _ = jpeg.Decode(bytes.NewReader(out))
	if l := lum(img.At(300, 3)); l < 100 {
		t.Errorf("letterbox not trimmed: top lum %d", l)
	}
	// already square: unchanged
	if _, changed, _ := SquareFit(encode(t, picture(500, 500, image.Rect(0, 0, 500, 500))), 600, 90); changed {
		t.Errorf("square image changed")
	}
}

func TestCropAndFit(t *testing.T) {
	// left half red, right half blue
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			c := color.RGBA{220, 0, 0, 255}
			if x >= 100 {
				c = color.RGBA{0, 0, 220, 255}
			}
			img.Set(x, y, c)
		}
	}
	src := encode(t, img)
	out, err := Crop(src, 120, 0, 60, 50, 90) // inside the blue half
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds().Dx() != 50 || got.Bounds().Dy() != 50 {
		t.Fatalf("size %v", got.Bounds())
	}
	if r, _, b, _ := got.At(25, 25).RGBA(); b>>8 < 150 || r>>8 > 60 {
		t.Errorf("centre not blue: r=%d b=%d", r>>8, b>>8)
	}
	// zoomed out: the whole 200x100 picture in a 200x200 square, black above and below
	whole, err := Crop(src, 0, -50, 200, 50, 90)
	if err != nil {
		t.Fatal(err)
	}
	wi, _, _ := image.Decode(bytes.NewReader(whole))
	if r, g, b, _ := wi.At(25, 3).RGBA(); r>>8 > 30 || g>>8 > 30 || b>>8 > 30 {
		t.Errorf("top band not black: %d %d %d", r>>8, g>>8, b>>8)
	}
	if r, _, _, _ := wi.At(10, 25).RGBA(); r>>8 < 150 {
		t.Errorf("left middle not red: %d", r>>8)
	}
	if _, _, b, _ := wi.At(40, 25).RGBA(); b>>8 < 150 {
		t.Errorf("right middle not blue: %d", b>>8)
	}
	fit, w, h, err := Fit(src, 100, 90)
	if err != nil || w != 200 || h != 100 {
		t.Fatalf("Fit: %v %d %d", err, w, h)
	}
	fi, _, _ := image.Decode(bytes.NewReader(fit))
	if fi.Bounds().Dx() != 100 || fi.Bounds().Dy() != 50 {
		t.Errorf("Fit size %v", fi.Bounds())
	}
}
