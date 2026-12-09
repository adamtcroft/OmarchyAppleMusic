package main

import (
	"context"
	"strconv"

	tea "charm.land/bubbletea/v2"
)

//////////////////////////////////////////////////////////////////////////////
// Library preloading
//
// Start with the three choices on the library menu. Keep their results for
// this sign-in so leaving a list never restarts its network requests.
//////////////////////////////////////////////////////////////////////////////

type libraryList struct {
	items   []musicItem
	next    int
	loading bool
	err     string
}

type libraryPage struct {
	Items []musicItem `json:"items"`
	Next  int         `json:"next"`
}

type libraryPageMsg struct {
	session context.Context
	screen  screen
	page    libraryPage
	err     error
}

func (m *model) startLibrary() tea.Cmd {
	m.librarySession, m.cancelLibrary = context.WithCancel(context.Background())
	m.library = map[screen]*libraryList{
		artistsScreen: {}, playlistsScreen: {}, albumsScreen: {},
	}
	return tea.Batch(
		m.loadLibraryPage(artistsScreen),
		m.loadLibraryPage(playlistsScreen),
		m.loadLibraryPage(albumsScreen),
	)
}

func (m *model) loadLibraryPage(page screen) tea.Cmd {
	list := m.library[page]
	if list == nil || list.loading {
		return nil
	}
	list.loading, list.err = true, ""
	ctx, client, offset := m.librarySession, m.service, list.next
	return func() tea.Msg {
		result := libraryPageMsg{session: ctx, screen: page}
		if page == playlistsScreen {
			result.page.Items, result.err = getJSON[[]musicItem](ctx, client, "/playlists")
		} else {
			result.page, result.err = getJSON[libraryPage](ctx, client, "/"+string(page)+"?offset="+strconv.Itoa(offset))
		}
		return result
	}
}

func (m *model) receiveLibraryPage(msg libraryPageMsg) tea.Cmd {
	if msg.session != m.librarySession {
		return nil
	}
	list := m.library[msg.screen]
	list.loading = false
	if msg.err != nil {
		list.err = msg.err.Error()
		m.clampCursor()
		return nil
	}
	var selected string
	firstAlbumPage := msg.screen == albumsScreen && len(list.items) == 0
	if msg.screen == albumsScreen {
		selected = m.selectedAlbumID()
	}
	list.items = append(list.items, msg.page.Items...)
	m.restoreAlbumSelection(selected)
	list.next = msg.page.Next
	m.clampCursor()

	// Artists are quick to scan or filter once loaded. The much larger album
	// list keeps its Load more row so it only downloads what the listener opens.
	if msg.screen == artistsScreen && list.next > 0 {
		return m.loadLibraryPage(artistsScreen)
	}
	if firstAlbumPage && len(list.items) > 0 && m.service != nil {
		key := detailKey{tracksScreen, list.items[0].ID}
		if key.id != "" && m.details.requests[key] == nil {
			if _, ready := m.details.saved[key]; !ready {
				return m.fetchDetail(key)
			}
		}
	}
	return nil
}
