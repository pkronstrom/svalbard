package tray

import (
	"bytes"
	"image/png"
	"testing"
)

func TestIconIsA44PixelPNG(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(Icon()))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 44 || b.Dy() != 44 {
		t.Fatalf("icon is %v", b)
	}
}
