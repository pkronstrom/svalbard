// Package tray holds what the Svalbard tray icons share: the check that a
// desktop can show one, the platform setup before the first status item,
// and the survey-mark icon. Importing it keeps the main goroutine on the
// main thread, which status-bar APIs require.
package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"runtime"
)

func init() { runtime.LockOSThread() }

// Icon is the survey mark as a 44x44 template PNG.
func Icon() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 44, 44))
	for y := 6; y < 38; y++ {
		for x := 6; x < 38; x++ {
			dx, dy := x-22, y-22
			squared := dx*dx + dy*dy
			if (squared >= 110 && squared <= 169) || (dx >= -1 && dx <= 1) || (dy >= -1 && dy <= 1) {
				img.Set(x, y, color.Black)
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
