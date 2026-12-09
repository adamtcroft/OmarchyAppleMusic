package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestOpeningHighlightedAlbumReusesTheRequestAndKeepsItsCover(t *testing.T) {
	var requests atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/albums/l.1/tracks" || requests.Add(1) != 1 {
			t.Errorf("unexpected or repeated request: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		close(started)
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write([]byte(`[{"id":"i.1","title":"Opening track"}]`))
	}))
	defer server.Close()
	client, err := newServiceClient(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(client, nil)
	m.Update(statusMsg{SignedIn: true})
	defer m.cancelLibrary()
	m.width, m.height = 112, 32
	m.open(albumsScreen)
	m.library[albumsScreen].items = []musicItem{
		{ID: "l.1", Name: "Album", Artwork: "https://is1.mzstatic.com/cover"},
	}
	cover := m.artworkKey()
	prefetch := m.startPrefetch(m.prefetchDetail()().(detailFocusMsg))
	done := make(chan tea.Msg, 1)
	go func() { done <- prefetch() }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("the highlighted album did not preload")
	}

	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	if cmd := m.handleKey(enter); cmd != nil || m.current != tracksScreen || !m.pending {
		t.Fatal("opening the album should join its in-flight prefetch")
	}
	m.prefetchDetail()
	if m.artworkKey() != cover || cover.url == "" {
		t.Fatal("opening the album should keep the same cover and layout")
	}

	close(release)
	select {
	case msg := <-done:
		m.update(msg)
	case <-time.After(time.Second):
		t.Fatal("the track list did not arrive")
	}
	if m.pending || len(m.tracks) != 1 || m.tracks[0].Title != "Opening track" {
		t.Fatalf("unexpected track list after prefetch: %#v", m.tracks)
	}
	m.goBack()
	if cmd := m.handleKey(enter); cmd != nil || m.pending || len(m.tracks) != 1 {
		t.Fatal("reopening the album should immediately show the cached tracks")
	}
	if requests.Load() != 1 {
		t.Fatal("the collection should have been requested once")
	}
}
