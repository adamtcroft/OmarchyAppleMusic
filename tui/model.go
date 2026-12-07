package main

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type screen string

const (
	artistsScreen        screen = "artists"
	albumsScreen         screen = "albums"
	tracksScreen         screen = "tracks"
	playlistsScreen      screen = "playlists"
	playlistTracksScreen screen = "playlist tracks"
	queueScreen          screen = "queue"
	helpScreen           screen = "help"
)

type statusMsg playbackStatus
type streamErrorMsg struct{ err error }
type listMsg struct {
	kind       string
	items      []musicItem
	tracks     []musicTrack
	err        error
	generation uint64
}
type actionMsg struct {
	status playbackStatus
	err    error
}
type searchMsg struct {
	items []musicItem
	err   error
}

//////////////////////////////////////////////////////////////////////////////
// Terminal navigation and playback
//
// Artists are the opening screen. Enter follows an artist into albums and an
// album into its tracks; saved playlists stay one key away in the same player.
//////////////////////////////////////////////////////////////////////////////

type model struct {
	service *serviceClient
	events  <-chan playbackStatus

	width      int
	height     int
	current    screen
	returnPage screen
	cursor     int
	offset     int
	pending    bool
	message    string
	lastError  string

	artists       []musicItem
	searchResults []musicItem
	searchQuery   string
	searchMode    bool
	albums        []musicItem
	tracks        []musicTrack
	playlists     []musicItem
	queue         []musicTrack
	artist        musicItem
	album         musicItem
	playlist      musicItem
	status        playbackStatus
	generation    uint64
}

var (
	accentStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#fa233b")).Bold(true)
	mutedStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#9b9ba0"))
	selectedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffffff")).Background(lipgloss.Color("#34343a")).Bold(true)
	errorStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#ff686b"))
)

func newModel(client *serviceClient, events <-chan playbackStatus) *model {
	return &model{service: client, events: events, current: artistsScreen, status: playbackStatus{Index: -1}}
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(m.getStatus(), waitForStatus(m.events))
}

func (m *model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clampCursor()
		return m, nil
	case statusMsg:
		return m.updateStatus(playbackStatus(msg))
	case listMsg:
		if msg.generation != m.generation {
			return m, nil
		}
		m.pending = false
		if msg.err != nil {
			m.lastError = msg.err.Error()
			return m, nil
		}
		m.lastError = ""
		switch msg.kind {
		case "artists":
			m.artists = msg.items
		case "albums":
			m.albums = msg.items
		case "albumTracks", "playlistTracks":
			m.tracks = msg.tracks
		case "playlists":
			m.playlists = msg.items
		}
		m.clampCursor()
		return m, nil
	case searchMsg:
		if msg.err != nil {
			m.lastError = msg.err.Error()
			return m, nil
		}
		m.lastError = ""
		m.searchResults = msg.items
		m.cursor, m.offset = 0, 0
		return m, nil
	case actionMsg:
		m.pending = false
		if msg.err != nil {
			m.lastError = msg.err.Error()
			return m, nil
		}
		m.lastError = ""
		m.status = msg.status
		m.queue = msg.status.Queue
		m.clampCursor()
		return m, nil
	case streamErrorMsg:
		m.lastError = msg.err.Error()
		return m, nil
	case tea.KeyPressMsg:
		return m, m.handleKey(msg)
	}
	return m, nil
}

func (m *model) updateStatus(next playbackStatus) (tea.Model, tea.Cmd) {
	wasSignedIn := m.status.SignedIn
	m.status = next
	m.queue = next.Queue
	var commands []tea.Cmd
	if next.SignedIn && !wasSignedIn {
		m.message = "Apple Music is connected"
		m.pending = true
		commands = append(commands, m.loadArtists(), m.loadPlaylists())
	}
	if wasSignedIn && !next.SignedIn {
		m.artists, m.albums, m.tracks, m.playlists, m.queue = nil, nil, nil, nil, nil
		m.lastError = "Apple Music sign-in expired. Press s to sign in again."
	}
	if next.Error != "" {
		m.lastError = next.Error
	} else if !wasSignedIn || next.SignedIn {
		m.lastError = ""
	}
	commands = append(commands, waitForStatus(m.events))
	return m, tea.Batch(commands...)
}

func (m *model) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if m.searchMode {
		switch key {
		case "esc":
			m.searchMode = false
			m.searchQuery = ""
			m.searchResults = nil
			return nil
		case "enter":
			m.searchMode = false
			query := m.searchQuery
			return func() tea.Msg {
				items, err := getJSON[[]musicItem](context.Background(), m.service, "/search?q="+url.QueryEscape(query))
				return searchMsg{items: items, err: err}
			}
		case "backspace":
			query := []rune(m.searchQuery)
			if len(query) > 0 {
				m.searchQuery = string(query[:len(query)-1])
			}
			return nil
		default:
			if msg.Text != "" {
				m.searchQuery += msg.Text
			}
			return nil
		}
	}

	switch key {
	case "ctrl+c", "Q":
		return tea.Quit
	case "?":
		if m.current == helpScreen {
			m.current = m.returnPage
		} else {
			m.returnPage, m.current = m.current, helpScreen
		}
		return nil
	case "esc", "backspace":
		m.goBack()
		return nil
	case "tab":
		m.current = playlistsScreen
		m.cursor, m.offset = 0, 0
		if len(m.playlists) == 0 && m.status.SignedIn {
			m.pending = true
			return m.loadPlaylists()
		}
		return nil
	case "shift+tab":
		m.current = artistsScreen
		m.cursor, m.offset = 0, 0
		return nil
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
		m.keepCursorVisible()
		return nil
	case "down", "j":
		if m.cursor+1 < m.itemCount() {
			m.cursor++
		}
		m.keepCursorVisible()
		return nil
	case "pgup":
		m.cursor = max(0, m.cursor-m.listHeight())
		m.keepCursorVisible()
		return nil
	case "pgdown":
		m.cursor = min(max(0, m.itemCount()-1), m.cursor+m.listHeight())
		m.keepCursorVisible()
		return nil
	case "enter":
		return m.openSelected()
	case "s":
		if m.status.SignedIn || m.status.SigningIn {
			return nil
		}
		m.pending = true
		return m.postAction("/login", map[string]any{})
	case "space":
		if m.status.Playing {
			return m.transport(map[string]any{"action": "pause"})
		}
		return m.transport(map[string]any{"action": "play"})
	case "n", "right":
		return m.transport(map[string]any{"action": "next"})
	case "p", "left":
		return m.transport(map[string]any{"action": "previous"})
	case "z":
		if m.current == tracksScreen || m.current == playlistTracksScreen {
			return m.playCollection(m.cursor, true)
		}
		return m.transport(map[string]any{"action": "shuffle", "shuffle": !m.status.Shuffle})
	case "[":
		return m.transport(map[string]any{"action": "seek", "positionMs": max(int64(0), m.status.PositionMS-10_000)})
	case "]":
		return m.transport(map[string]any{"action": "seek", "positionMs": min(m.status.DurationMS, m.status.PositionMS+10_000)})
	case "a":
		if m.current == tracksScreen || m.current == playlistTracksScreen {
			return m.appendSelectedTrack()
		}
	case "q":
		m.returnPage, m.current = m.current, queueScreen
		m.cursor, m.offset = 0, 0
		m.queue = m.status.Queue
		return nil
	case "r":
		return m.getStatus()
	case "/":
		if m.current == artistsScreen {
			m.searchMode = true
			m.searchQuery = ""
			m.message = "Type an artist name, then press Enter"
		}
		return nil
	case "x":
		if m.current == queueScreen && m.cursor < len(m.queue) {
			return m.transport(map[string]any{"action": "remove", "from": m.cursor})
		}
	case "K", "shift+k":
		if m.current == queueScreen && m.cursor > 0 {
			return m.moveQueue(m.cursor, m.cursor-1)
		}
	case "J", "shift+j":
		if m.current == queueScreen && m.cursor+1 < len(m.queue) {
			return m.moveQueue(m.cursor, m.cursor+1)
		}
	}
	return nil
}

func (m *model) goBack() {
	switch m.current {
	case helpScreen, queueScreen:
		m.current = m.returnPage
	case tracksScreen:
		m.current = albumsScreen
		m.cursor, m.offset = 0, 0
	case playlistTracksScreen:
		m.current = playlistsScreen
		m.cursor, m.offset = 0, 0
	case albumsScreen:
		m.current = artistsScreen
		m.cursor, m.offset = 0, 0
	}
}

func (m *model) openSelected() tea.Cmd {
	if m.current == queueScreen {
		if m.cursor < len(m.queue) {
			return m.transport(map[string]any{"action": "playIndex", "index": m.cursor})
		}
		return nil
	}
	switch m.current {
	case artistsScreen:
		items := m.visibleArtists()
		if m.cursor >= len(items) {
			return nil
		}
		m.artist = items[m.cursor]
		m.current = albumsScreen
		m.cursor, m.offset = 0, 0
		m.albums, m.tracks = nil, nil
		m.generation++
		m.pending = true
		return m.loadArtistAlbums(m.artist, m.generation)
	case albumsScreen:
		if m.cursor >= len(m.albums) {
			return nil
		}
		m.album = m.albums[m.cursor]
		m.current = tracksScreen
		m.cursor, m.offset = 0, 0
		m.tracks = nil
		m.generation++
		m.pending = true
		return m.loadAlbumTracks(m.album, m.generation)
	case playlistsScreen:
		if m.cursor >= len(m.playlists) {
			return nil
		}
		m.playlist = m.playlists[m.cursor]
		m.current = playlistTracksScreen
		m.cursor, m.offset = 0, 0
		m.tracks = nil
		m.generation++
		m.pending = true
		return m.loadPlaylistTracks(m.playlist, m.generation)
	case tracksScreen, playlistTracksScreen:
		if m.cursor < len(m.tracks) {
			return m.playCollection(m.cursor, false)
		}
	}
	return nil
}

func (m *model) playCollection(index int, shuffle bool) tea.Cmd {
	if index < 0 || index >= len(m.tracks) {
		return nil
	}
	tracks := append([]musicTrack(nil), m.tracks...)
	m.pending = true
	return func() tea.Msg {
		state, err := m.service.post(context.Background(), "/queue", map[string]any{"tracks": tracks, "index": index, "shuffle": shuffle})
		return actionMsg{status: state, err: err}
	}
}

func (m *model) appendSelectedTrack() tea.Cmd {
	if m.cursor < 0 || m.cursor >= len(m.tracks) {
		return nil
	}
	m.pending = true
	track := m.tracks[m.cursor]
	return func() tea.Msg {
		state, err := m.service.post(context.Background(), "/queue/append", map[string]any{"tracks": []musicTrack{track}})
		return actionMsg{status: state, err: err}
	}
}

func (m *model) transport(body map[string]any) tea.Cmd {
	m.pending = true
	return m.postAction("/transport", body)
}

func (m *model) moveQueue(from, to int) tea.Cmd {
	return m.transport(map[string]any{"action": "move", "from": from, "to": to})
}

func (m model) postAction(route string, body map[string]any) tea.Cmd {
	return func() tea.Msg {
		state, err := m.service.post(context.Background(), route, body)
		return actionMsg{status: state, err: err}
	}
}

func (m model) getStatus() tea.Cmd {
	return func() tea.Msg {
		var lastErr error
		for attempt := 0; attempt < 12; attempt++ {
			state, err := getJSON[playbackStatus](context.Background(), m.service, "/status")
			if err == nil {
				return statusMsg(state)
			}
			lastErr = err
			time.Sleep(150 * time.Millisecond)
		}
		return streamErrorMsg{lastErr}
	}
}

func (m model) loadArtists() tea.Cmd   { return m.loadItems("artists", "/artists") }
func (m model) loadPlaylists() tea.Cmd { return m.loadItems("playlists", "/playlists") }
func (m model) loadItems(kind, route string) tea.Cmd {
	generation := m.generation
	return func() tea.Msg {
		items, err := getJSON[[]musicItem](context.Background(), m.service, route)
		return listMsg{kind: kind, items: items, err: err, generation: generation}
	}
}

func (m model) loadArtistAlbums(artist musicItem, generation uint64) tea.Cmd {
	route := "/artists/" + url.PathEscape(artist.ID) + "/albums"
	return func() tea.Msg {
		items, err := getJSON[[]musicItem](context.Background(), m.service, route)
		return listMsg{kind: "albums", items: items, err: err, generation: generation}
	}
}

func (m model) loadAlbumTracks(album musicItem, generation uint64) tea.Cmd {
	route := "/albums/" + url.PathEscape(album.ID) + "/tracks"
	return func() tea.Msg {
		tracks, err := getJSON[[]musicTrack](context.Background(), m.service, route)
		return listMsg{kind: "albumTracks", tracks: tracks, err: err, generation: generation}
	}
}

func (m model) loadPlaylistTracks(playlist musicItem, generation uint64) tea.Cmd {
	route := "/playlists/" + url.PathEscape(playlist.ID) + "/tracks"
	return func() tea.Msg {
		tracks, err := getJSON[[]musicTrack](context.Background(), m.service, route)
		return listMsg{kind: "playlistTracks", tracks: tracks, err: err, generation: generation}
	}
}

func waitForStatus(events <-chan playbackStatus) tea.Cmd {
	return func() tea.Msg {
		state, ok := <-events
		if !ok {
			return nil
		}
		return statusMsg(state)
	}
}

func (m model) visibleArtists() []musicItem {
	if strings.TrimSpace(m.searchQuery) != "" && m.searchResults != nil {
		return m.searchResults
	}
	return m.artists
}

func (m model) itemCount() int {
	switch m.current {
	case artistsScreen:
		return len(m.visibleArtists())
	case albumsScreen:
		return len(m.albums)
	case tracksScreen, playlistTracksScreen:
		return len(m.tracks)
	case playlistsScreen:
		return len(m.playlists)
	case queueScreen:
		return len(m.queue)
	}
	return 0
}

func (m model) listHeight() int { return max(1, m.height-12) }
func (m *model) clampCursor() {
	m.cursor = min(max(0, m.cursor), max(0, m.itemCount()-1))
	m.keepCursorVisible()
}
func (m *model) keepCursorVisible() {
	height := m.listHeight()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+height {
		m.offset = m.cursor - height + 1
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

func (m model) View() tea.View {
	if m.width == 0 {
		return tea.NewView("OmarchyAppleMusic")
	}
	var content string
	if m.current == helpScreen {
		content = m.helpView()
	} else {
		content = m.mainView()
	}
	view := tea.NewView(content)
	view.AltScreen = true
	return view
}

func (m model) mainView() string {
	width := max(36, m.width)
	title := accentStyle.Render("OmarchyAppleMusic") + mutedStyle.Render("   Apple Music · native playback")
	crumb := strings.ToUpper(string(m.current))
	switch m.current {
	case albumsScreen:
		crumb = "ALBUMS  /  " + strings.ToUpper(m.artist.Name)
	case tracksScreen:
		crumb = "TRACKS  /  " + strings.ToUpper(m.album.Name)
	case playlistTracksScreen:
		crumb = "PLAYLIST  /  " + strings.ToUpper(m.playlist.Name)
	}
	if m.current == artistsScreen {
		crumb = "ARTISTS"
	}
	if m.current == playlistsScreen {
		crumb = "SAVED PLAYLISTS"
	}
	if m.current == queueScreen {
		crumb = "UP NEXT"
	}
	var body string
	if m.pending && m.itemCount() == 0 {
		body = mutedStyle.Render("Connecting…")
	} else if m.searchMode {
		body = "Find an artist\n\n" + accentStyle.Render("/ ") + m.searchQuery + "▏\n\n" + mutedStyle.Render("Enter searches the catalog · Esc cancels")
	} else {
		body = m.listView()
	}
	if !m.pending && !m.searchMode && (m.current == artistsScreen && len(m.visibleArtists()) == 0 || m.current == playlistsScreen && len(m.playlists) == 0) {
		if m.searchQuery != "" && m.searchResults != nil {
			body = mutedStyle.Render("No artists found. Try another search.")
		} else if m.status.SigningIn {
			body = "Waiting for Apple Music sign-in to finish…\n\n" + mutedStyle.Render("Finish the one-time authorization in your browser.")
		} else if !m.status.SignedIn {
			body = "Your Apple Music library is ready when you are.\n\n" + accentStyle.Render("s") + "  Sign in" + mutedStyle.Render("  (opens your browser once)\n\nPlayback stays in this terminal app.")
		} else if m.current == artistsScreen {
			body = mutedStyle.Render("No saved artists yet. Press / to find one in the catalog.")
		} else {
			body = mutedStyle.Render("No saved playlists found.")
		}
	}
	if m.lastError != "" {
		body += "\n\n" + errorStyle.Render(m.lastError)
	}
	if m.message != "" {
		body += "\n\n" + mutedStyle.Render(m.message)
	}

	listPanel := lipgloss.NewStyle().Width(width-4).Padding(1, 2).Render(body)
	header := lipgloss.NewStyle().Width(width).Padding(1, 2).Render(title + "\n" + mutedStyle.Render(crumb))
	now := m.nowPlaying(width)
	footer := m.keyHints(width)
	return lipgloss.JoinVertical(lipgloss.Left, header, listPanel, now, footer)
}

func (m model) listView() string {
	rows := make([]string, 0)
	items := m.visibleItems()
	end := min(len(items), m.offset+m.listHeight())
	for index := m.offset; index < end; index++ {
		label := items[index]
		marker := "  "
		if index == m.cursor {
			marker = accentStyle.Render("› ")
			label = selectedStyle.Render(label)
		}
		rows = append(rows, marker+label)
	}
	if len(rows) == 0 {
		return mutedStyle.Render("Nothing here yet.")
	}
	return strings.Join(rows, "\n")
}

func (m model) visibleItems() []string {
	items := make([]string, 0, m.itemCount())
	switch m.current {
	case artistsScreen:
		for _, item := range m.visibleArtists() {
			items = append(items, item.Name)
		}
	case albumsScreen:
		for _, item := range m.albums {
			label := item.Name
			if item.Subtitle != "" {
				label += "  ·  " + item.Subtitle
			}
			items = append(items, label)
		}
	case playlistsScreen:
		for _, item := range m.playlists {
			items = append(items, item.Name)
		}
	case tracksScreen, playlistTracksScreen:
		for _, track := range m.tracks {
			items = append(items, fmt.Sprintf("%-42s  %s  %s", track.Title, track.Artist, formatDuration(track.DurationMS)))
		}
	case queueScreen:
		for _, track := range m.queue {
			items = append(items, fmt.Sprintf("%-42s  %s", track.Title, track.Artist))
		}
	}
	return items
}

func (m model) nowPlaying(width int) string {
	name := "Nothing playing"
	if m.status.Index >= 0 && m.status.Index < len(m.status.Queue) {
		track := m.status.Queue[m.status.Index]
		name = track.Title + "  —  " + track.Artist
	}
	state := "paused"
	if m.status.Loading {
		state = "loading"
	} else if m.status.Playing {
		state = "playing"
	}
	barWidth := max(10, min(28, width/4))
	progress := 0
	if m.status.DurationMS > 0 {
		progress = int(float64(barWidth) * float64(m.status.PositionMS) / float64(m.status.DurationMS))
	}
	progress = min(barWidth, max(0, progress))
	bar := accentStyle.Render(strings.Repeat("━", progress)) + mutedStyle.Render(strings.Repeat("─", barWidth-progress))
	line := fmt.Sprintf("%s  %s  %s / %s", name, state, formatDuration(m.status.PositionMS), formatDuration(m.status.DurationMS))
	return lipgloss.NewStyle().Width(width).Padding(1, 2).Render(line + "\n" + bar)
}

func (m model) keyHints(width int) string {
	hints := "↑/↓ move   Enter open/play   Esc back   Tab playlists   / search artists   s sign in   Space play/pause   [ ] seek   n next   p previous   q queue   ? help   Q quit"
	if m.current == tracksScreen || m.current == playlistTracksScreen {
		hints = "↑/↓ move   Enter play from here   z shuffle collection   a add track to queue   Esc back   Space play/pause   [ ] seek   q queue   ? help   Q quit"
	}
	if m.current == queueScreen {
		hints = "↑/↓ select   Enter play   x remove   J/K move   Esc back   Space play/pause   ? help   Q quit"
	}
	return lipgloss.NewStyle().Width(width).Padding(0, 2, 1, 2).Render(mutedStyle.Render(hints))
}

func (m model) helpView() string {
	return lipgloss.NewStyle().Padding(2, 3).Render(accentStyle.Render("OmarchyAppleMusic") + "\n\n" +
		"Artists are the opening view. Open an artist, choose an album, then play any track.\n\n" +
		"Enter   Open artist or album; play the selected track\n" +
		"Tab     Saved playlists\n" +
		"/       Search catalog artists\n" +
		"s       Sign in (opens the browser once)\n" +
		"z       Shuffle the selected collection\n" +
		"a       Add selected track to the queue\n" +
		"Space   Play or pause\n" +
		"n / p   Next or previous track\n" +
		"q       Queue; Enter plays a queued track, x removes it\n" +
		"Esc     Go back\n" +
		"Q       Quit")
}

func formatDuration(milliseconds int64) string {
	seconds := max(int64(0), milliseconds/1000)
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

var _ tea.Model = (*model)(nil)
