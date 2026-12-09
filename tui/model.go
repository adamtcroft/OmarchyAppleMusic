package main

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
)

//////////////////////////////////////////////////////////////////////////////
// Pages and navigation
//
// The login and library menus use the same selection keys as music lists.
// The back stack keeps the selection when returning from a child page.
//////////////////////////////////////////////////////////////////////////////

type screen string

const (
	loginScreen          screen = "login"
	libraryScreen        screen = "library"
	artistsScreen        screen = "artists"
	albumsScreen         screen = "albums"
	artistAlbumsScreen   screen = "artist albums"
	tracksScreen         screen = "tracks"
	playlistsScreen      screen = "playlists"
	playlistTracksScreen screen = "playlist tracks"
	queueScreen          screen = "queue"
	helpScreen           screen = "help"
)

var libraryChoices = []string{"Artists", "Playlists", "Albums"}

type pagePosition struct {
	screen         screen
	cursor, offset int
	query          string
}

type model struct {
	service *serviceClient
	events  <-chan playbackStatus
	theme   palette
	width   int
	height  int

	current   screen
	history   []pagePosition
	cursor    int
	offset    int
	pending   bool
	listError string

	status         playbackStatus
	statusReady    bool
	loginRequested bool
	actionError    string

	librarySession context.Context
	cancelLibrary  context.CancelFunc
	library        map[screen]*libraryList
	details        detailCache

	searchQuery string
	searchMode  bool
	albumSearch albumSearch
	art         artworkPreview
	albums      []musicItem
	tracks      []musicTrack
	artist      musicItem
	album       musicItem
	playlist    musicItem
}

func newModel(client *serviceClient, events <-chan playbackStatus) *model {
	return &model{
		service: client, events: events, theme: loadPalette(), current: loginScreen,
		status: playbackStatus{Index: -1},
	}
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(waitForStatus(m.events), tea.RequestTerminalVersion)
}

func (m *model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	previous := m.current
	next := m.update(message)
	return m, tea.Batch(next, m.updateArtwork(), m.presentBitmap(previous != m.current), m.prefetchDetail())
}

func (m *model) update(message tea.Msg) tea.Cmd {
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.setArtworkTerminal(m.art.foot, terminalCellSize())
		m.clampCursor()
	case statusMsg:
		return tea.Batch(m.updateStatus(playbackStatus(msg)), waitForStatus(m.events))
	case libraryPageMsg:
		return m.receiveLibraryPage(msg)
	case detailFocusMsg:
		return m.startPrefetch(msg)
	case listMsg:
		m.receiveList(msg)
	case actionMsg:
		if msg.login {
			m.loginRequested = false
		}
		m.actionError = ""
		if msg.err != nil {
			m.actionError = msg.err.Error()
		}
	case albumSearchMsg:
		m.receiveAlbumSearch(msg)
	case artworkMsg:
		m.receiveArtwork(msg)
	case tea.ColorProfileMsg:
		m.art.color = msg.Profile > colorprofile.ASCII
	case tea.TerminalVersionMsg:
		m.setArtworkTerminal(strings.HasPrefix(strings.ToLower(msg.String()), "foot"), terminalCellSize())
	case paintBitmapMsg:
		return m.paintBitmap(msg)
	case tea.PasteMsg:
		if m.searchMode {
			m.searchQuery += strings.Join(strings.Fields(msg.Content), " ")
			return m.searchChanged()
		}
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return nil
}

func (m *model) updateStatus(next playbackStatus) tea.Cmd {
	var preload tea.Cmd
	wasSignedIn := m.status.SignedIn
	m.status, m.statusReady = next, true
	if next.SignedIn != wasSignedIn {
		m.pending, m.searchMode = false, false
		m.listError, m.actionError, m.searchQuery = "", "", ""
		m.history = nil
		m.cursor, m.offset = 0, 0
		if next.SignedIn {
			m.current = libraryScreen
			preload = m.startLibrary()
		} else {
			m.cancelLibrary()
			m.albumSearch.reset()
			m.art.cache = nil
			m.details = detailCache{}
			m.librarySession, m.cancelLibrary, m.library = nil, nil, nil
			m.current = loginScreen
			m.albums, m.tracks = nil, nil
		}
	}
	m.clampCursor()
	return preload
}

func (m *model) open(page screen) {
	m.history = append(m.history, pagePosition{m.current, m.cursor, m.offset, m.searchQuery})
	m.current, m.cursor, m.offset = page, 0, 0
	m.searchQuery, m.searchMode = "", false
	m.actionError = ""
}

func (m *model) goBack() {
	if len(m.history) == 0 {
		return
	}
	if m.current != helpScreen && m.current != queueScreen {
		m.pending, m.listError = false, ""
	}
	if m.current == albumsScreen {
		m.albumSearch.reset()
	}
	last := m.history[len(m.history)-1]
	m.history = m.history[:len(m.history)-1]
	m.current, m.cursor, m.offset = last.screen, last.cursor, last.offset
	m.searchQuery, m.searchMode = last.query, false
	m.actionError = ""
	m.clampCursor()
}

func (m *model) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if key == "ctrl+c" || (key == "Q" && !m.searchMode) {
		return tea.Quit
	}
	if m.searchMode {
		switch key {
		case "esc":
			m.searchQuery, m.searchMode = "", false
		case "enter":
			if m.itemCount() == 0 {
				return nil
			}
			m.searchMode = false
			return m.openSelected()
		case "up", "down":
			if key == "up" {
				m.cursor--
			} else {
				m.cursor++
			}
			m.clampCursor()
			return nil
		case "backspace":
			runes := []rune(m.searchQuery)
			m.searchQuery = string(runes[:max(0, len(runes)-1)])
		default:
			if msg.Text == "" {
				return nil
			}
			m.searchQuery += msg.Text
		}
		return m.searchChanged()
	}
	switch key {
	case "?":
		if m.current == helpScreen {
			m.goBack()
		} else {
			m.open(helpScreen)
		}
	case "esc", "backspace", "-", "h":
		if m.searchQuery != "" {
			m.searchQuery = ""
			return m.searchChanged()
		} else {
			m.goBack()
		}
	case "up", "k":
		m.cursor--
	case "down", "j":
		m.cursor++
	case "pgup":
		m.cursor -= m.listHeight()
	case "pgdown":
		m.cursor += m.listHeight()
	case "enter":
		return m.openSelected()
	case "q":
		if m.status.SignedIn && m.current != queueScreen && m.current != helpScreen {
			m.open(queueScreen)
		}
	case "tab", "shift+tab":
		if m.current == libraryScreen {
			step := 1
			if key == "shift+tab" {
				step = -1
			}
			m.cursor = (m.cursor + step + len(libraryChoices)) % len(libraryChoices)
		}
	case "/":
		if m.searchable() {
			m.searchMode = true
		}
	case "r":
		if list := m.library[m.current]; list != nil && list.err != "" {
			return m.loadLibraryPage(m.current)
		}
		if m.listError != "" && m.current != helpScreen && m.current != queueScreen {
			return m.loadPage()
		}
	default:
		if m.status.SignedIn && m.current != helpScreen {
			return m.playbackKey(key)
		}
	}
	m.clampCursor()
	return nil
}

func (m *model) openSelected() tea.Cmd {
	switch m.current {
	case loginScreen:
		if m.cursor == 1 {
			return tea.Quit
		}
		if !m.statusReady || m.status.CheckingSession || m.status.SigningIn || m.loginRequested {
			return nil
		}
		m.loginRequested, m.actionError = true, ""
		return m.postAction("/login", nil)
	case libraryScreen:
		m.open([]screen{artistsScreen, playlistsScreen, albumsScreen}[m.cursor])
		return nil
	case artistsScreen:
		items := m.visibleItems()
		if len(items) == 0 {
			return nil
		}
		m.artist = items[m.cursor]
		m.open(artistAlbumsScreen)
		m.albums = nil
	case albumsScreen, artistAlbumsScreen:
		items := m.visibleItems()
		if m.cursor == len(items) {
			if m.showMoreAlbums() {
				return m.loadLibraryPage(albumsScreen)
			}
			return nil
		}
		m.album = items[m.cursor]
		m.open(tracksScreen)
		m.tracks = nil
	case playlistsScreen:
		items := m.visibleItems()
		if len(items) == 0 {
			return nil
		}
		m.playlist = items[m.cursor]
		m.open(playlistTracksScreen)
		m.tracks = nil
	case tracksScreen, playlistTracksScreen:
		if indexes := m.visibleTracks(); m.cursor < len(indexes) {
			return m.playCollection(indexes[m.cursor], false)
		}
		return nil
	case queueScreen:
		if indexes := m.visibleTracks(); m.cursor < len(indexes) {
			return m.transport(map[string]any{"action": "playIndex", "index": indexes[m.cursor]})
		}
		return nil
	default:
		return nil
	}
	return m.loadPage()
}

func (m model) itemCount() int {
	switch m.current {
	case loginScreen:
		return 2
	case libraryScreen:
		return len(libraryChoices)
	case artistsScreen, albumsScreen, artistAlbumsScreen, playlistsScreen:
		count := len(m.visibleItems())
		if m.showMoreAlbums() {
			count++
		}
		return count
	case tracksScreen, playlistTracksScreen, queueScreen:
		return len(m.visibleTracks())
	case helpScreen:
		return len(shortcuts)
	}
	return 0
}

func (m *model) clampCursor() {
	m.cursor = min(max(0, m.cursor), max(0, m.itemCount()-1))
	m.offset = max(m.cursor-m.listHeight()+1, min(m.offset, m.cursor))
}

type statusMsg playbackStatus

func waitForStatus(events <-chan playbackStatus) tea.Cmd {
	if events == nil {
		return nil
	}
	return func() tea.Msg {
		state, ok := <-events
		if !ok {
			return nil
		}
		return statusMsg(state)
	}
}

//////////////////////////////////////////////////////////////////////////////
// Queue and transport commands
//
// Send the chosen tracks in library order and use the playback stream as the
// source of truth for the queue, session and now-playing information.
//////////////////////////////////////////////////////////////////////////////

type actionMsg struct {
	login bool
	err   error
}

func (m *model) playbackKey(key string) tea.Cmd {
	switch key {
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
			if indexes := m.visibleTracks(); m.cursor < len(indexes) {
				return m.playCollection(indexes[m.cursor], true)
			}
			return nil
		}
		return m.transport(map[string]any{"action": "shuffle", "shuffle": !m.status.Shuffle})
	case "[":
		return m.transport(map[string]any{"action": "seek", "positionMs": max(int64(0), m.status.PositionMS-10_000)})
	case "]":
		return m.transport(map[string]any{"action": "seek", "positionMs": min(m.status.DurationMS, m.status.PositionMS+10_000)})
	case "a":
		if m.current == tracksScreen || m.current == playlistTracksScreen {
			if indexes := m.visibleTracks(); m.cursor < len(indexes) {
				return m.postAction("/queue/append", map[string]any{"tracks": []musicTrack{m.tracks[indexes[m.cursor]]}})
			}
		}
	case "x":
		if m.current == queueScreen {
			if indexes := m.visibleTracks(); m.cursor < len(indexes) {
				return m.transport(map[string]any{"action": "remove", "from": indexes[m.cursor]})
			}
		}
	case "K", "shift+k":
		if m.current == queueScreen && m.cursor > 0 {
			indexes := m.visibleTracks()
			return m.moveQueue(indexes[m.cursor], indexes[m.cursor-1])
		}
	case "J", "shift+j":
		if m.current == queueScreen {
			if indexes := m.visibleTracks(); m.cursor+1 < len(indexes) {
				return m.moveQueue(indexes[m.cursor], indexes[m.cursor+1])
			}
		}
	}
	return nil
}

func (m model) playCollection(index int, shuffle bool) tea.Cmd {
	if index < 0 || index >= len(m.tracks) {
		return nil
	}
	return m.postAction("/queue", map[string]any{
		"tracks": m.tracks, "index": index, "shuffle": shuffle,
	})
}

func (m model) transport(body map[string]any) tea.Cmd {
	return m.postAction("/transport", body)
}

func (m model) moveQueue(from, to int) tea.Cmd {
	return m.transport(map[string]any{"action": "move", "from": from, "to": to})
}

func (m model) postAction(route string, body map[string]any) tea.Cmd {
	return func() tea.Msg {
		_, err := m.service.post(context.Background(), route, body)
		return actionMsg{login: route == "/login", err: err}
	}
}

var _ tea.Model = (*model)(nil)
