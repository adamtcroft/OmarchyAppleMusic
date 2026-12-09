package main

import (
	"fmt"
	"image"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi/sixel"
	"golang.org/x/image/draw"
	"golang.org/x/sys/unix"
)

//////////////////////////////////////////////////////////////////////////////
// Bitmap previews in Foot
//
// Fit the source image inside the preview using the terminal's pixel cell
// size. Foot can paint that bitmap directly in the reserved blank cells.
//////////////////////////////////////////////////////////////////////////////

func terminalCellSize() image.Point {
	size, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || size.Col == 0 || size.Row == 0 {
		return image.Point{}
	}
	return image.Pt(int(size.Xpixel)/int(size.Col), int(size.Ypixel)/int(size.Row))
}

func fitCover(source, box image.Point) image.Point {
	if source.X*box.Y > source.Y*box.X {
		return image.Pt(box.X, max(1, source.Y*box.X/source.X))
	}
	return image.Pt(max(1, source.X*box.Y/source.Y), box.Y)
}

type bitmapCover struct {
	size  image.Point
	sixel string
}

func makeBitmap(pixels image.Image, cell, preview image.Point) bitmapCover {
	box := image.Pt(min(pixels.Bounds().Dx(), preview.X*cell.X), min(pixels.Bounds().Dy(), preview.Y*cell.Y))
	size := fitCover(pixels.Bounds().Size(), box)
	resized := image.NewRGBA(image.Rectangle{Max: size})
	draw.ApproxBiLinear.Scale(resized, resized.Bounds(), pixels, pixels.Bounds(), draw.Src, nil)
	var sequence strings.Builder
	sequence.WriteString("\x1bP0;1;0q")
	if err := (&sixel.Encoder{}).Encode(&sequence, resized); err != nil {
		return bitmapCover{}
	}
	// The encoder terminates its last band with a line break. Omit it so
	// Foot does not make room for another six-pixel row below the cover.
	return bitmapCover{size, strings.TrimSuffix(sequence.String(), "-") + "\x1b\\"}
}

type bitmapPlacement struct {
	key      artworkKey
	col, row int
}

type paintBitmapMsg uint64

func (m *model) setArtworkTerminal(foot bool, cell image.Point) {
	if m.art.foot == foot && m.art.cell == cell {
		return
	}
	if m.art.cancel != nil {
		m.art.cancel()
	}
	m.art.foot, m.art.cell = foot, cell
	m.art.key, m.art.ctx, m.art.cancel, m.art.cache = artworkKey{}, nil, nil, nil
}

func (c cover) bitmapInset(cell image.Point, columns int) int {
	return max(0, (columns*cell.X-c.bitmap.size.X)/2/cell.X)
}

func (m model) bitmapPlacement() bitmapPlacement {
	if !m.art.foot {
		return bitmapPlacement{}
	}
	key := m.artworkKey()
	art := m.art.cache[key]
	if art.bitmap.sixel == "" {
		return bitmapPlacement{}
	}
	width := m.contentWidth()
	padding := max(0, (m.width-width)/2)
	x := art.bitmapInset(m.art.cell, key.cells.X)
	row := 7
	if m.hasColumnHeading() {
		row++
	}
	return bitmapPlacement{key, padding + width - key.cells.X + x + 1, row}
}

func (m *model) presentBitmap(pageChanged bool) tea.Cmd {
	placement := m.bitmapPlacement()
	moved := m.art.planned != placement
	if !moved && (!pageChanged || placement.key.url == "") {
		return nil
	}
	m.art.planned = placement
	m.art.revision++
	revision := m.art.revision
	var clear tea.Cmd
	if moved && m.art.displayed.key.url != "" {
		clear = tea.ClearScreen
		m.art.displayed = bitmapPlacement{}
	}
	if placement.key.url == "" {
		return clear
	}
	// Wait for the text renderer to settle before painting into its blank panel.
	paint := tea.Tick(45*time.Millisecond, func(time.Time) tea.Msg {
		return paintBitmapMsg(revision)
	})
	if clear != nil {
		return tea.Sequence(clear, paint)
	}
	return paint
}

func (m *model) paintBitmap(msg paintBitmapMsg) tea.Cmd {
	placement := m.bitmapPlacement()
	if uint64(msg) != m.art.revision || placement.key.url == "" || placement != m.art.planned {
		return nil
	}
	m.art.displayed = placement
	bitmap := m.art.cache[placement.key].bitmap
	return tea.Raw(fmt.Sprintf("\x1b7\x1b[%d;%dH%s\x1b8", placement.row, placement.col, bitmap.sixel))
}
