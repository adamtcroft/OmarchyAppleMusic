package main

import (
	"context"
	"net/url"
	"time"

	tea "charm.land/bubbletea/v2"
)

//////////////////////////////////////////////////////////////////////////////
// Album and playlist contents
//
// Start loading the highlighted collection once the cursor pauses. Opening
// it reuses the result or the request already in flight. Cancel speculative
// work when the listener moves on, and keep completed lists for this session.
//////////////////////////////////////////////////////////////////////////////

type detailKey struct {
	page screen
	id   string
}

func (key detailKey) route() string {
	id := url.PathEscape(key.id)
	switch key.page {
	case artistAlbumsScreen:
		return "/artists/" + id + "/albums"
	case tracksScreen:
		return "/albums/" + id + "/tracks"
	case playlistTracksScreen:
		return "/playlists/" + id + "/tracks"
	}
	return ""
}

type detailCache struct {
	focus       detailKey
	focusChange uint64
	speculative detailKey
	requests    map[detailKey]*detailRequest
	saved       map[detailKey]listMsg
}

type detailRequest struct {
	cancel context.CancelFunc
}

type detailFocusMsg struct {
	session context.Context
	key     detailKey
	change  uint64
}

type listMsg struct {
	key     detailKey
	request *detailRequest
	items   []musicItem
	tracks  []musicTrack
	err     error
}

func (m model) activeDetail() detailKey {
	page := m.current
	if page == helpScreen || page == queueScreen {
		for i := len(m.history) - 1; i >= 0; i-- {
			page = m.history[i].screen
			if page != helpScreen && page != queueScreen {
				break
			}
		}
	}
	switch page {
	case artistAlbumsScreen:
		return detailKey{page, m.artist.ID}
	case tracksScreen:
		return detailKey{page, m.album.ID}
	case playlistTracksScreen:
		return detailKey{page, m.playlist.ID}
	}
	return detailKey{}
}

func (m model) highlightedDetail() detailKey {
	page, cursor := m.current, m.cursor
	var items []musicItem
	if page == libraryScreen {
		page = [...]screen{artistsScreen, playlistsScreen, albumsScreen}[cursor]
		cursor = 0
		if list := m.library[page]; list != nil {
			items = list.items
		}
	} else {
		switch page {
		case artistsScreen, albumsScreen, artistAlbumsScreen, playlistsScreen:
			items = m.visibleItems()
		default:
			return detailKey{}
		}
	}
	if cursor >= len(items) {
		return detailKey{}
	}
	switch page {
	case artistsScreen:
		return detailKey{artistAlbumsScreen, items[cursor].ID}
	case albumsScreen, artistAlbumsScreen:
		return detailKey{tracksScreen, items[cursor].ID}
	case playlistsScreen:
		return detailKey{playlistTracksScreen, items[cursor].ID}
	}
	return detailKey{}
}

func (m *model) prefetchDetail() tea.Cmd {
	key := m.highlightedDetail()
	if key == m.details.focus {
		return nil
	}
	m.details.focus = key
	m.details.focusChange++
	if previous := m.details.speculative; previous.id != "" && previous != key {
		m.details.speculative = detailKey{}
		if request := m.details.requests[previous]; request != nil && previous != m.activeDetail() {
			request.cancel()
			delete(m.details.requests, previous)
		}
	}
	if key.id == "" || m.service == nil {
		return nil
	}
	if _, ready := m.details.saved[key]; ready || m.details.requests[key] != nil {
		return nil
	}
	msg := detailFocusMsg{m.librarySession, key, m.details.focusChange}
	return tea.Tick(130*time.Millisecond, func(time.Time) tea.Msg { return msg })
}

func (m *model) startPrefetch(msg detailFocusMsg) tea.Cmd {
	if msg.session != m.librarySession || msg.change != m.details.focusChange || msg.key != m.details.focus {
		return nil
	}
	if _, ready := m.details.saved[msg.key]; ready || m.details.requests[msg.key] != nil {
		return nil
	}
	m.details.speculative = msg.key
	return m.fetchDetail(msg.key)
}

func (m *model) loadPage() tea.Cmd {
	key := m.activeDetail()
	if key.id == "" {
		return nil
	}
	m.pending, m.listError = true, ""
	if result, ready := m.details.saved[key]; ready {
		m.showDetail(result)
		return nil
	}
	if m.details.requests[key] != nil {
		return nil
	}
	return m.fetchDetail(key)
}

func (m *model) fetchDetail(key detailKey) tea.Cmd {
	if m.details.requests == nil {
		m.details.requests = make(map[detailKey]*detailRequest)
	}
	ctx, cancel := context.WithCancel(m.librarySession)
	request := &detailRequest{cancel}
	m.details.requests[key] = request
	client, route := m.service, key.route()
	return func() tea.Msg {
		result := listMsg{key: key, request: request}
		if key.page == artistAlbumsScreen {
			result.items, result.err = getJSON[[]musicItem](ctx, client, route)
		} else {
			result.tracks, result.err = getJSON[[]musicTrack](ctx, client, route)
		}
		return result
	}
}

func (m *model) receiveList(msg listMsg) {
	if request := m.details.requests[msg.key]; request == nil || request != msg.request {
		return
	}
	msg.request.cancel()
	delete(m.details.requests, msg.key)
	if m.details.speculative == msg.key {
		m.details.speculative = detailKey{}
	}
	if msg.err == nil {
		if m.details.saved == nil || len(m.details.saved) >= 64 {
			m.details.saved = make(map[detailKey]listMsg)
		}
		msg.request = nil
		m.details.saved[msg.key] = msg
	}
	if msg.key == m.activeDetail() {
		m.showDetail(msg)
	}
}

func (m *model) showDetail(msg listMsg) {
	m.pending = false
	if msg.err != nil {
		m.listError = msg.err.Error()
		return
	}
	m.listError = ""
	if msg.key.page == artistAlbumsScreen {
		m.albums = msg.items
	} else {
		m.tracks = msg.tracks
	}
	m.clampCursor()
}
