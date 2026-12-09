package main

import (
	"context"
	"net/url"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

//////////////////////////////////////////////////////////////////////////////
// Live list search
//
// Filter the current list as the listener types. Track matches carry their
// original positions so playback starts at the right point in the collection.
//////////////////////////////////////////////////////////////////////////////

func (m model) searchable() bool {
	switch m.current {
	case artistsScreen, albumsScreen, artistAlbumsScreen, playlistsScreen, tracksScreen, playlistTracksScreen, queueScreen:
		return true
	}
	return false
}

func (m *model) searchChanged() tea.Cmd {
	m.cursor, m.offset = 0, 0
	if m.current == albumsScreen {
		return m.searchAlbums()
	}
	return nil
}

func (m model) showMoreAlbums() bool {
	return m.current == albumsScreen && strings.TrimSpace(m.searchQuery) == "" && m.library[albumsScreen].next > 0
}

func (m model) visibleItems() []musicItem {
	items := m.albums
	if list := m.library[m.current]; list != nil {
		items = list.items
	}
	query := strings.ToLower(strings.TrimSpace(m.searchQuery))
	if query == "" {
		return items
	}
	var matches []musicItem
	for _, item := range items {
		if strings.Contains(strings.ToLower(item.Name+" "+item.Artist), query) {
			matches = append(matches, item)
		}
	}
	if m.current == albumsScreen {
		seen := make(map[string]bool, len(matches))
		for _, item := range matches {
			seen[item.ID] = true
		}
		for _, item := range m.albumSearch.items {
			if !seen[item.ID] {
				seen[item.ID] = true
				matches = append(matches, item)
			}
		}
	}
	return matches
}

func (m model) trackList() []musicTrack {
	if m.current == queueScreen {
		return m.status.Queue
	}
	return m.tracks
}

func (m model) visibleTracks() []int {
	tracks := m.trackList()
	indexes := make([]int, 0, len(tracks))
	query := strings.ToLower(strings.TrimSpace(m.searchQuery))
	for i, track := range tracks {
		if query == "" || strings.Contains(strings.ToLower(track.Title+" "+track.Artist+" "+track.Album), query) {
			indexes = append(indexes, i)
		}
	}
	return indexes
}

//////////////////////////////////////////////////////////////////////////////
// Full library album search
//
// The Albums browser loads one page at a time. Keep its local matches visible
// and ask Apple for matches from the rest of the saved library after typing pauses.
//////////////////////////////////////////////////////////////////////////////

type albumSearch struct {
	ctx     context.Context
	cancel  context.CancelFunc
	items   []musicItem
	loading bool
	failed  bool
}

func (s *albumSearch) reset() {
	if s.cancel != nil {
		s.cancel()
	}
	*s = albumSearch{}
}

type albumSearchMsg struct {
	ctx   context.Context
	items []musicItem
	err   error
}

func (m *model) searchAlbums() tea.Cmd {
	m.albumSearch.reset()
	term := strings.TrimSpace(m.searchQuery)
	list := m.library[albumsScreen]
	if term == "" || (!list.loading && list.err == "" && list.next == 0) {
		return nil
	}
	ctx, cancel := context.WithCancel(m.librarySession)
	m.albumSearch = albumSearch{ctx: ctx, cancel: cancel, loading: true}
	client := m.service
	return func() tea.Msg {
		timer := time.NewTimer(180 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
		items, err := getJSON[[]musicItem](ctx, client, "/albums/search?q="+url.QueryEscape(term))
		return albumSearchMsg{ctx, items, err}
	}
}

func (m *model) receiveAlbumSearch(msg albumSearchMsg) {
	if msg.ctx != m.albumSearch.ctx {
		return
	}
	selected := m.selectedAlbumID()
	m.albumSearch.items = msg.items
	m.restoreAlbumSelection(selected)
	m.albumSearch.loading, m.albumSearch.failed = false, msg.err != nil
	m.clampCursor()
}

func (m model) selectedAlbumID() string {
	if m.current == albumsScreen && m.searchQuery != "" {
		items := m.visibleItems()
		if m.cursor < len(items) {
			return items[m.cursor].ID
		}
	}
	return ""
}

func (m *model) restoreAlbumSelection(id string) {
	if id == "" {
		return
	}
	for index, item := range m.visibleItems() {
		if item.ID == id {
			m.cursor = index
			return
		}
	}
}
