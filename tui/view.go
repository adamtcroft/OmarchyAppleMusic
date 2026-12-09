package main

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

//////////////////////////////////////////////////////////////////////////////
// Omarchy colors
//
// Read the active theme's semantic colors at launch. The terminal supplies
// the font and background, including when the app runs outside Omarchy.
//////////////////////////////////////////////////////////////////////////////

type palette struct {
	accent, foreground, subdued, selection, selectionRail, rule, danger lipgloss.Style
}

var themeColor = regexp.MustCompile(`(?m)^\s*(\w+)\s*=\s*["']?(#[[:xdigit:]]{6})["']?\s*(?:#[^\n]*)?$`)

func loadPalette() palette {
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		if home, err := os.UserHomeDir(); err == nil {
			state = filepath.Join(home, ".local", "state")
		}
	}
	colors := map[string]string{}
	if state != "" {
		data, _ := os.ReadFile(filepath.Join(state, "omarchy", "current", "theme", "colors.toml"))
		for _, match := range themeColor.FindAllStringSubmatch(string(data), -1) {
			colors[match[1]] = match[2]
		}
	}
	foreground := func(key, fallback string) lipgloss.Style {
		value := colors[key]
		if value == "" {
			value = fallback
		}
		return lipgloss.NewStyle().Foreground(lipgloss.Color(value))
	}
	selection := colors["selection"]
	if selection == "" {
		selection = "8"
	}
	return palette{
		accent:        foreground("accent", "3").Bold(true),
		foreground:    foreground("foreground", "7"),
		subdued:       lipgloss.NewStyle().Faint(true),
		selection:     foreground("foreground", "15").Background(lipgloss.Color(selection)).Bold(true),
		selectionRail: foreground("accent", "3").Background(lipgloss.Color(selection)),
		rule:          foreground("muted", "8"),
		danger:        foreground("red", "1"),
	}
}

//////////////////////////////////////////////////////////////////////////////
// Screen layout
//
// Keep the heading, selected row and key hints aligned to one column. Give
// long lists the space left over after the heading and playback controls.
//////////////////////////////////////////////////////////////////////////////

func (m model) View() tea.View {
	view := tea.NewView("")
	view.AltScreen = true
	if m.width > 0 && m.height > 0 {
		view.SetContent(m.mainView())
	}
	return view
}

const albumGutter = 5

func (m model) contentWidth() int {
	inset := min(12, max(2, m.width/20))
	return min(164, max(1, m.width-2*inset))
}

func (m model) previewSize() image.Point {
	width := m.contentWidth()
	if (m.current != albumsScreen && m.current != artistAlbumsScreen && m.current != tracksScreen) || width < 73 || m.listHeight() < 12 {
		return image.Point{}
	}
	columns := min(54, width/3, m.listHeight()*2-4)
	return image.Pt(columns, min((columns+1)/2, m.listHeight()-3))
}

func (m model) mainView() string {
	width := m.contentWidth()
	pad := strings.Repeat(" ", max(0, (m.width-width)/2))
	title, subtitle := m.heading()
	empty, notice := m.listFeedback()
	preview := m.previewSize()
	listWidth := width
	if preview.X > 0 {
		listWidth -= preview.X + albumGutter
	}
	if m.current == loginScreen || m.current == libraryScreen {
		listWidth = min(listWidth, 96)
	}
	heading := []string{
		m.headerLine(width),
		"",
		m.theme.foreground.Bold(true).Render(fit(title, width)),
		m.theme.subdued.Render(fit(subtitle, width)),
		m.theme.rule.Render(strings.Repeat("─", width)),
	}
	body := m.listView(listWidth)
	if len(body) == 0 {
		body = []string{m.theme.subdued.Render(fit(empty, listWidth))}
	}
	if preview.X > 0 {
		body = m.withArtwork(body, listWidth, preview)
	}
	footer := []string{
		m.theme.rule.Render(strings.Repeat("─", width)),
		m.theme.subdued.Render(fit(m.keyHints(), width)),
	}
	if m.showPlayer() {
		footer = append(m.nowPlaying(width), footer...)
	}
	if m.height >= 10 {
		if notice != "" {
			footer = append([]string{m.theme.danger.Render(fit(notice, width))}, footer...)
		}
		for len(body) < m.listHeight() {
			body = append(body, "")
		}
		if m.hasColumnHeading() {
			heading = append(heading, m.theme.subdued.Render(m.formatRow(m.columnHeading(), listWidth, "  ")))
		}
	} else {
		heading = []string{heading[2]}
		footer = footer[len(footer)-1:]
		if notice != "" && m.height >= 4 {
			footer = append([]string{m.theme.danger.Render(fit(notice, width))}, footer...)
		}
	}
	lines := append(heading, body...)
	lines = append(lines, footer...)
	if m.height >= 10 {
		lines = append([]string{""}, lines...)
	}
	for i := range lines {
		if lines[i] != "" {
			lines[i] = pad + lines[i]
		}
	}
	return strings.Join(lines[:min(m.height, len(lines))], "\n")
}

func (m model) headerLine(width int) string {
	const brand = "♫  Apple Music"
	line := m.theme.accent.Render(fit(brand, width))
	if width < 54 || len(m.history) == 0 {
		return line
	}
	var path []string
	for _, page := range m.history {
		switch page.screen {
		case libraryScreen:
			path = append(path, "Library")
		case artistsScreen:
			path = append(path, "Artists")
		case albumsScreen, artistAlbumsScreen:
			path = append(path, "Albums")
		case playlistsScreen:
			path = append(path, "Playlists")
		}
	}
	route := fit(strings.Join(path, "  /  "), width-ansi.StringWidth(brand)-4)
	gap := strings.Repeat(" ", width-ansi.StringWidth(brand)-ansi.StringWidth(route))
	return line + gap + m.theme.subdued.Render(route)
}

func (m model) withArtwork(body []string, listWidth int, preview image.Point) []string {
	art := m.art.cache[m.artworkKey()]
	lines := art.text
	if m.art.color {
		lines = art.color
	}
	if art.bitmap.sixel == "" && len(lines) == 0 {
		return body
	}
	rows, inset := preview.Y, 0
	if art.bitmap.sixel != "" {
		rows = (art.bitmap.size.Y + m.art.cell.Y - 1) / m.art.cell.Y
		inset = art.bitmapInset(m.art.cell, preview.X)
	}
	panel := make([]string, rows)
	copy(panel, lines)
	if album, ok := m.previewAlbum(); ok {
		pad := strings.Repeat(" ", inset)
		panel = append(panel, "", pad+m.theme.foreground.Bold(true).Render(fit(album.Name, preview.X-inset)),
			pad+m.theme.subdued.Render(fit(album.Artist, preview.X-inset)))
	}
	for len(body) < len(panel) {
		body = append(body, "")
	}
	for i, line := range panel {
		gap := strings.Repeat(" ", max(0, listWidth+2-ansi.StringWidth(body[i])))
		body[i] += gap + m.theme.rule.Render("│") + "  " + line
	}
	return body
}

func (m model) listHeight() int {
	if m.height < 10 {
		lines := 2
		_, notice := m.listFeedback()
		if m.height >= 4 && notice != "" {
			lines++
		}
		return max(1, m.height-lines)
	}
	lines := 8
	if m.hasColumnHeading() {
		lines++
	}
	if m.showPlayer() {
		lines += 2
	}
	_, notice := m.listFeedback()
	if notice != "" {
		lines++
	}
	height := max(1, m.height-lines)
	if m.current == loginScreen || m.current == libraryScreen {
		return min(4, height)
	}
	return height
}

func (m model) showPlayer() bool {
	return m.height >= 14 && m.current != helpScreen && m.status.SignedIn && len(m.status.Queue) > 0
}

func (m model) heading() (title, subtitle string) {
	title, subtitle = m.pageHeading()
	if subtitle == "Your library" && m.contentWidth() >= 54 && len(m.history) > 0 {
		subtitle = ""
	}
	if m.searchable() && (m.searchMode || m.searchQuery != "") {
		subtitle = "Filter  /  " + m.searchQuery
		if m.searchMode {
			subtitle += "▏"
		}
		if m.current == albumsScreen && m.albumSearch.loading {
			subtitle += "   Searching your library…"
		}
	}
	return title, subtitle
}

func (m model) pageHeading() (title, subtitle string) {
	switch m.current {
	case loginScreen:
		subtitle = "Continue in your browser to connect your library."
		switch {
		case !m.statusReady || m.status.CheckingSession:
			subtitle = "Checking for a saved Apple Music session…"
		case m.loginRequested || m.status.SigningIn:
			subtitle = "Finish signing in to Apple Music in your browser."
		}
		return "Connect your account", subtitle
	case libraryScreen:
		return "Your library", ""
	case artistsScreen:
		if list := m.library[artistsScreen]; list.loading && len(list.items) > 0 {
			return "Artists", "Loading more artists…"
		}
		return "Artists", "Your library"
	case albumsScreen:
		return "Albums", "Your library"
	case artistAlbumsScreen:
		return m.artist.Name, "Albums in your library"
	case tracksScreen:
		return m.album.Name, m.album.Artist
	case playlistsScreen:
		return "Playlists", "Your library"
	case playlistTracksScreen:
		return m.playlist.Name, "Playlist"
	case queueScreen:
		return "Up next", "Playback queue"
	case helpScreen:
		return "Keyboard shortcuts", ""
	}
	return "", ""
}

func (m model) listFeedback() (empty, notice string) {
	notice = m.actionError
	if notice == "" && m.current != helpScreen {
		notice = m.status.Error
	}
	if m.current == albumsScreen && m.albumSearch.failed {
		notice = "Album search could not reach Apple Music. Edit the filter to retry."
	}
	if list := m.library[m.current]; list != nil {
		if list.err != "" {
			return "Could not load this list.", "Press r to retry. " + list.err
		}
		if list.loading {
			if m.searchQuery != "" {
				return "Looking for matches as your library loads…", notice
			}
			return "Loading your library…", notice
		}
	}
	if m.current != helpScreen && m.current != queueScreen {
		if m.listError != "" {
			return "Could not load this list. Press r to retry.", m.listError
		}
		if m.pending {
			if m.current == tracksScreen || m.current == playlistTracksScreen {
				return "Loading tracks…", notice
			}
			return "Loading albums…", notice
		}
	}
	if strings.TrimSpace(m.searchQuery) != "" {
		if m.current == albumsScreen && m.albumSearch.loading {
			return "Searching your saved albums…", notice
		}
		return "No matches.", notice
	}
	switch m.current {
	case artistsScreen:
		return "No saved artists yet.", notice
	case albumsScreen, artistAlbumsScreen:
		return "No saved albums here yet.", notice
	case playlistsScreen:
		return "No saved playlists yet.", notice
	case tracksScreen, playlistTracksScreen:
		return "This collection has no tracks.", notice
	case queueScreen:
		return "Play a track to start a queue.", notice
	}
	return "", notice
}

type row struct {
	title, detail, ending string
}

var shortcuts = []string{
	"↑ / ↓   j / k     Move through a list",
	"Page Up / Down    Move a page",
	"Enter             Open a selection or play a track",
	"- / Esc / h       Back",
	"/                 Filter the current music list",
	"Space             Play or pause",
	"n / p             Next or previous track",
	"[ / ]             Seek back or forward",
	"z                 Shuffle the collection",
	"a                 Add the selected track to the queue",
	"q                 Open the queue",
	"x / J / K         Remove or move queued tracks",
	"Q / Ctrl+C        Quit",
}

func (m model) listView(width int) []string {
	if m.current == helpScreen {
		help := append([]string(nil), shortcuts...)
		for i := range help {
			help[i] = m.theme.foreground.Render(fit(help[i], width))
		}
		return help[m.offset:min(len(help), m.offset+m.listHeight())]
	}
	items := m.rows()
	rows := make([]string, 0, min(len(items), m.listHeight()))
	for index := m.offset; index < min(len(items), m.offset+m.listHeight()); index++ {
		item := items[index]
		if index == m.cursor {
			line := m.formatRow(item, width, "▌ ")
			fill := strings.Repeat(" ", max(0, width-ansi.StringWidth(line)))
			if rest, ok := strings.CutPrefix(line, "▌"); ok {
				rows = append(rows, m.theme.selectionRail.Render("▌")+m.theme.selection.Render(rest+fill))
			} else {
				rows = append(rows, m.theme.selection.Render(line+fill))
			}
		} else {
			rows = append(rows, m.formatRow(item, width, "  "))
		}
	}
	return rows
}

func (m model) hasColumnHeading() bool {
	return m.contentWidth() >= 44 && m.searchable()
}

func (m model) columnHeading() row {
	switch m.current {
	case albumsScreen, artistAlbumsScreen:
		return row{title: "Album", detail: "Artist", ending: "Year"}
	case tracksScreen, playlistTracksScreen, queueScreen:
		return row{title: "Track", detail: "Artist", ending: "Time"}
	case artistsScreen:
		return row{title: "Artist"}
	case playlistsScreen:
		return row{title: "Playlist"}
	}
	return row{}
}

func (m model) formatRow(item row, width int, marker string) string {
	available := max(0, width-4)
	edge := 0
	if available >= 12 && (item.ending != "" || (m.hasColumnHeading() && m.columnHeading().ending != "")) {
		edge = min(7, available/3)
	}
	detail := 0
	if available >= 29 && (item.detail != "" || (m.hasColumnHeading() && m.columnHeading().detail != "")) {
		detail = min(40, (available-edge)/3)
	}
	titleWidth := max(0, available-edge-detail)
	title := fit(item.title, titleWidth)
	label := fit(item.detail, max(0, detail-2))
	ending := fit(item.ending, edge)
	line := marker + title
	if detail > 0 || edge > 0 {
		line += strings.Repeat(" ", max(0, titleWidth-ansi.StringWidth(title)+2)) + label
		line += strings.Repeat(" ", max(0, detail-ansi.StringWidth(label)+edge-ansi.StringWidth(ending))) + ending
	}
	return fit(line, width)
}

func (m model) rows() []row {
	var rows []row
	var items []musicItem
	var tracks []musicTrack
	switch m.current {
	case loginScreen:
		label := "Sign in to Apple Music"
		if m.status.SigningIn || m.loginRequested {
			label = "Sign-in in progress…"
		}
		return []row{{title: label}, {title: "Quit"}}
	case libraryScreen:
		for _, name := range libraryChoices {
			rows = append(rows, row{title: name, ending: "›"})
		}
	case artistsScreen, artistAlbumsScreen, playlistsScreen, albumsScreen:
		items = m.visibleItems()
	case tracksScreen, playlistTracksScreen, queueScreen:
		tracks = m.trackList()
	}
	for _, item := range items {
		rows = append(rows, row{title: item.Name, detail: item.Artist, ending: item.Subtitle})
	}
	if tracks != nil {
		for _, index := range m.visibleTracks() {
			track := tracks[index]
			rows = append(rows, row{title: track.Title, detail: track.Artist, ending: formatDuration(track.DurationMS)})
		}
	}
	if m.showMoreAlbums() {
		label := "Load more albums"
		if m.library[albumsScreen].loading {
			label = "Loading more albums…"
		}
		rows = append(rows, row{title: label})
	}
	return rows
}

func (m model) nowPlaying(width int) []string {
	if m.status.Index < 0 || m.status.Index >= len(m.status.Queue) {
		return []string{"", m.theme.subdued.Render(fit("Nothing playing", width))}
	}
	track := m.status.Queue[m.status.Index]
	state := "Paused"
	if m.status.Loading {
		state = "Loading"
	} else if m.status.Playing {
		state = "Playing"
	}
	barWidth := max(1, min(24, width/3))
	progress := 0
	if m.status.DurationMS > 0 {
		progress = int(float64(barWidth) * float64(m.status.PositionMS) / float64(m.status.DurationMS))
	}
	progress = min(barWidth, max(0, progress))
	bar := m.theme.accent.Render(strings.Repeat("━", progress)) + m.theme.rule.Render(strings.Repeat("─", barWidth-progress))
	return []string{
		m.theme.foreground.Render(fit(state+"   "+track.Title+"  /  "+track.Artist, width)),
		ansi.Truncate(bar+"  "+m.theme.subdued.Render(formatDuration(m.status.PositionMS)+" / "+formatDuration(m.status.DurationMS)), width, ""),
	}
}

func (m model) keyHints() string {
	switch {
	case m.searchMode:
		return "↑↓  Move    Enter  Open    Esc  Clear"
	case m.current == loginScreen || m.current == libraryScreen:
		return "↑↓ / j k  Move    Enter  Select    ?  Help"
	case m.current == helpScreen:
		return "- / Esc  Back    ↑↓ / j k  Scroll"
	case m.current == tracksScreen || m.current == playlistTracksScreen || m.current == queueScreen:
		return "↑↓ / j k  Move    Enter  Play    - / Esc  Back    /  Filter"
	case m.searchable():
		return "↑↓ / j k  Move    Enter  Open    - / Esc  Back    /  Filter"
	default:
		return "↑↓ / j k  Move    Enter  Open    Esc  Back    ?  Help"
	}
}

func fit(text string, width int) string {
	if width <= 0 {
		return ""
	}
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(text))
	return ansi.Truncate(text, max(0, width), "…")
}

func formatDuration(milliseconds int64) string {
	seconds := max(int64(0), milliseconds/1000)
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}
