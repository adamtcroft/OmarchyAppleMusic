//go:build !unix

package main

import "image"

//////////////////////////////////////////////////////////////////////////////
// Text artwork preview
//
// A zero pixel size keeps the text preview active on platforms where the
// app cannot measure cells for Foot's bitmap rendering.
//////////////////////////////////////////////////////////////////////////////

func terminalCellSize() image.Point {
	return image.Point{}
}
