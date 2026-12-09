package main

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestCoverFitsThePreviewInColorAndText(t *testing.T) {
	pixels := image.NewRGBA(image.Rect(0, 0, 60, 30))
	for y := range 30 {
		for x := range 60 {
			pixels.SetRGBA(x, y, color.RGBA{R: uint8(x * 4), G: uint8(y*7 + 30), B: 100, A: 255})
		}
	}
	preview := image.Pt(24, 12)
	art := renderCover(pixels, image.Pt(1, 2), preview)
	if len(art.color) != preview.Y || len(art.text) != preview.Y {
		t.Fatal("cover did not fit the preview height")
	}
	painted := 0
	for i := range art.color {
		if ansi.StringWidth(art.color[i]) != preview.X || len(art.text[i]) != preview.X {
			t.Fatalf("cover row %d did not fit the preview width", i)
		}
		if strings.Contains(art.color[i], "\x1b[38;2;") {
			painted++
		}
	}
	if painted != 6 {
		t.Fatalf("wide cover should occupy six rows of square pixels, got %d", painted)
	}
	if art.text[3] == art.text[8] {
		t.Fatal("text fallback lost the cover's brightness changes")
	}
}

func TestBitmapCoverPreservesWideTallAndSquareCovers(t *testing.T) {
	cell := image.Pt(7, 17)
	for _, test := range []struct {
		name         string
		source, want image.Point
	}{
		{"wide", image.Pt(300, 150), image.Pt(168, 84)},
		{"tall", image.Pt(150, 300), image.Pt(102, 204)},
		{"square", image.Pt(300, 300), image.Pt(168, 168)},
		{"small", image.Pt(40, 25), image.Pt(40, 25)},
	} {
		t.Run(test.name, func(t *testing.T) {
			pixels := image.NewRGBA(image.Rectangle{Max: test.source})
			art := makeBitmap(pixels, cell, image.Pt(24, 12))
			if art.size != test.want || !strings.HasPrefix(art.sixel, "\x1bP0;1;0q") {
				t.Fatalf("got bitmap size %v, want %v", art.size, test.want)
			}
		})
	}
}
