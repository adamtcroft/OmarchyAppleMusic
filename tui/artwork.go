package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

//////////////////////////////////////////////////////////////////////////////
// Album artwork preview
//
// Fetch only the settled selection and cancel when it moves. Render the cover
// as a bitmap in Foot or fit the source proportions to the terminal text grid.
//////////////////////////////////////////////////////////////////////////////

type cover struct {
	color, text []string
	bitmap      bitmapCover
}

type artworkKey struct {
	url   string
	cells image.Point
}

type artworkPreview struct {
	key                artworkKey
	ctx                context.Context
	cancel             context.CancelFunc
	cache              map[artworkKey]cover
	color              bool
	foot               bool
	cell               image.Point
	revision           uint64
	planned, displayed bitmapPlacement
}

type artworkMsg struct {
	ctx   context.Context
	cover cover
}

var artworkClient = &http.Client{
	Timeout: 5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func (m model) previewAlbum() (musicItem, bool) {
	if m.current == tracksScreen {
		return m.album, m.album.ID != ""
	}
	items := m.visibleItems()
	if m.cursor < len(items) {
		return items[m.cursor], true
	}
	return musicItem{}, false
}

func (m model) artworkKey() artworkKey {
	preview := m.previewSize()
	if preview.X == 0 {
		return artworkKey{}
	}
	album, ok := m.previewAlbum()
	if !ok || album.Artwork == "" {
		return artworkKey{}
	}
	return artworkKey{album.Artwork, preview}
}

func (m *model) updateArtwork() tea.Cmd {
	key := m.artworkKey()
	if key == m.art.key {
		return nil
	}
	if m.art.cancel != nil {
		m.art.cancel()
	}
	m.art.key, m.art.ctx, m.art.cancel = key, nil, nil
	if key.url == "" {
		return nil
	}
	if _, cached := m.art.cache[key]; cached {
		return nil
	}
	ctx, cancel := context.WithCancel(m.librarySession)
	foot, cell := m.art.foot, m.art.cell
	m.art.ctx, m.art.cancel = ctx, cancel
	return func() tea.Msg {
		timer := time.NewTimer(110 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
		return artworkMsg{ctx, fetchArtwork(ctx, key, foot, cell)}
	}
}

func (m *model) receiveArtwork(msg artworkMsg) {
	if msg.ctx != m.art.ctx || msg.ctx.Err() != nil {
		return
	}
	m.art.cancel()
	m.art.ctx, m.art.cancel = nil, nil
	if len(msg.cover.text) == 0 && msg.cover.bitmap.sixel == "" {
		return
	}
	if m.art.cache == nil || len(m.art.cache) >= 48 {
		m.art.cache = make(map[artworkKey]cover)
	}
	m.art.cache[m.art.key] = msg.cover
}

func fetchArtwork(ctx context.Context, key artworkKey, foot bool, cell image.Point) cover {
	const limit = 2 << 20
	parsed, err := url.Parse(key.url)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" ||
		!strings.HasSuffix(strings.ToLower(parsed.Hostname()), ".mzstatic.com") {
		return cover{}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, key.url, nil)
	if err != nil {
		return cover{}
	}
	req.Header.Set("Accept", "image/jpeg, image/png")
	res, err := artworkClient.Do(req)
	if err != nil {
		return cover{}
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return cover{}
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return cover{}
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width > 1024 || config.Height > 1024 {
		return cover{}
	}
	pixels, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return cover{}
	}
	if foot && cell.X > 0 && cell.Y > 0 {
		return cover{bitmap: makeBitmap(pixels, cell, key.cells)}
	}
	return renderCover(pixels, cell, key.cells)
}

func renderCover(pixels image.Image, cell, preview image.Point) cover {
	coverWidth, coverHeight := preview.X, preview.Y
	if cell.X == 0 || cell.Y == 0 {
		cell = image.Pt(1, 2)
	}
	bounds := pixels.Bounds()
	size := fitCover(bounds.Size(), image.Pt(coverWidth*cell.X, coverHeight*cell.Y))
	columns := max(1, size.X/cell.X)
	rows := max(1, size.Y/cell.Y)
	left, top := (coverWidth-columns)/2, (coverHeight-rows)/2
	result := cover{color: make([]string, coverHeight), text: make([]string, coverHeight)}
	blank := strings.Repeat(" ", coverWidth)
	for row := range coverHeight {
		if row < top || row >= top+rows {
			result.color[row], result.text[row] = blank, blank
			continue
		}
		var color, text strings.Builder
		padding := strings.Repeat(" ", left)
		color.WriteString(padding)
		text.WriteString(padding)
		const levels = " .:-=+*#%@"
		for column := range columns {
			x := bounds.Min.X + (2*column+1)*bounds.Dx()/(2*columns)
			y1 := bounds.Min.Y + (4*(row-top)+1)*bounds.Dy()/(4*rows)
			y2 := bounds.Min.Y + (4*(row-top)+3)*bounds.Dy()/(4*rows)
			r1, g1, b1, _ := pixels.At(x, y1).RGBA()
			r2, g2, b2, _ := pixels.At(x, y2).RGBA()
			fmt.Fprintf(&color, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm▀", r1>>8, g1>>8, b1>>8, r2>>8, g2>>8, b2>>8)
			light := (3*(r1+r2) + 6*(g1+g2) + b1 + b2) / 20
			text.WriteByte(levels[int(light)*len(levels)/65536])
		}
		color.WriteString("\x1b[0m")
		padding = strings.Repeat(" ", coverWidth-left-columns)
		result.color[row], result.text[row] = color.String()+padding, text.String()+padding
	}
	return result
}
