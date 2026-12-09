package main

import (
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestResponsiveAlbumLayoutFitsTheTerminal(t *testing.T) {
	m := newModel(nil, nil)
	m.Update(statusMsg{SignedIn: true})
	m.open(albumsScreen)
	m.library[albumsScreen].items = []musicItem{{
		Name:     "A very long example album title with several words to truncate",
		Artist:   "An artist with an equally long name",
		Subtitle: "2026",
		Artwork:  "https://is1.mzstatic.com/example",
	}}
	m.height = 48
	var widths, previews []int
	for _, width := range []int{14, 58, 88, 124, 208} {
		m.width = width
		widths = append(widths, m.contentWidth())
		previews = append(previews, m.previewSize().X)
		for _, line := range strings.Split(m.View().Content, "\n") {
			if ansi.StringWidth(line) > width {
				t.Fatalf("layout overflowed terminal width %d: %d", width, ansi.StringWidth(line))
			}
		}
	}
	if widths[4] <= 100 || widths[3] <= widths[2] {
		t.Fatalf("wide layout failed to expand: %v", widths)
	}
	if previews[0] != 0 || previews[1] != 0 || previews[2] == 0 || previews[4] <= previews[2] {
		t.Fatalf("artwork panel did not adapt to terminal width: %v", previews)
	}

	m.art.foot, m.art.cell = true, image.Pt(7, 17)
	key := m.artworkKey()
	m.art.cache = map[artworkKey]cover{key: {bitmap: bitmapCover{size: image.Pt(300, 300), sixel: "test"}}}
	placement := m.bitmapPlacement()
	if placement.row < 8 || placement.col+300/7 > m.width {
		t.Fatalf("bitmap escaped its reserved panel: %#v", placement)
	}
}

func TestMinusGoesBackOutsideTheFilter(t *testing.T) {
	m := newModel(nil, nil)
	m.Update(statusMsg{SignedIn: true})
	m.open(artistsScreen)
	m.handleKey(tea.KeyPressMsg{Code: '/'})
	minus := tea.KeyPressMsg{Code: '-', Text: "-"}
	m.handleKey(minus)
	if m.searchQuery != "-" || m.current != artistsScreen {
		t.Fatal("typing a hyphen should work while filtering")
	}
	m.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	m.handleKey(minus)
	if m.current != libraryScreen {
		t.Fatal("minus should go back when the filter is closed")
	}
}
