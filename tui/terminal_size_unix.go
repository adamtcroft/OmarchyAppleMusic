//go:build unix

package main

import (
	"image"
	"os"

	"golang.org/x/sys/unix"
)

//////////////////////////////////////////////////////////////////////////////
// Terminal cells in pixels
//
// Foot reports both the window's pixel dimensions and its rows and columns.
// Use their ratio to size artwork without changing the text layout.
//////////////////////////////////////////////////////////////////////////////

func terminalCellSize() image.Point {
	size, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || size.Col == 0 || size.Row == 0 {
		return image.Point{}
	}
	return image.Pt(int(size.Xpixel)/int(size.Col), int(size.Ypixel)/int(size.Row))
}
