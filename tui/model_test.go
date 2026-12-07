package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestArtistAlbumTrackFlowPlaysTheSelectedTrack(t *testing.T) {
	var mu sync.Mutex
	var played map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer local-test-token" {
			t.Errorf("missing local bearer token")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /artists/artist-id/albums":
			_, _ = w.Write([]byte(`[{"id":"album-id","name":"Night Drive","artist":"Test artist"}]`))
		case "GET /albums/album-id/tracks":
			_, _ = w.Write([]byte(`[{"id":"first","title":"Opening","artist":"Test artist","album":"Night Drive","durationMs":120000},{"id":"second","title":"After Hours","artist":"Test artist","album":"Night Drive","durationMs":180000}]`))
		case "POST /queue":
			var request map[string]any
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode queue request: %v", err)
			}
			mu.Lock()
			played = request
			mu.Unlock()
			_, _ = w.Write([]byte(`{"signedIn":true,"playing":true,"index":1,"queue":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := newServiceClient(server.URL, "local-test-token")
	if err != nil {
		t.Fatal(err)
	}

	m := newModel(client, nil)
	if m.current != artistsScreen {
		t.Fatalf("opened on %q, want artists", m.current)
	}
	m.artists = []musicItem{{ID: "artist-id", Name: "Test artist"}}
	openArtist := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.current != albumsScreen || m.artist.Name != "Test artist" {
		t.Fatalf("artist selection did not open albums: screen=%q artist=%q", m.current, m.artist.Name)
	}
	albumResult := openArtist().(listMsg)
	m.Update(albumResult)
	if len(m.albums) != 1 || m.albums[0].Name != "Night Drive" {
		t.Fatalf("unexpected albums: %#v", m.albums)
	}

	openAlbum := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	trackResult := openAlbum().(listMsg)
	m.Update(trackResult)
	if m.current != tracksScreen || len(m.tracks) != 2 {
		t.Fatalf("album did not open its tracks: screen=%q tracks=%d", m.current, len(m.tracks))
	}
	m.cursor = 1
	playSelected := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if playSelected == nil {
		t.Fatal("selected track did not create a play command")
	}
	result := playSelected().(actionMsg)
	if result.err != nil {
		t.Fatalf("play selected track: %v", result.err)
	}
	mu.Lock()
	defer mu.Unlock()
	tracks, ok := played["tracks"].([]any)
	if !ok || len(tracks) != 2 {
		t.Fatalf("queue did not include the full album: %#v", played)
	}
	if played["index"] != float64(1) || played["shuffle"] != false {
		t.Fatalf("queue did not start at the selected track in order: %#v", played)
	}
}

func TestSavedPlaylistUsesItsOwnTrackRoute(t *testing.T) {
	var requested string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = r.URL.Path
		_, _ = w.Write([]byte(`[{"id":"playlist-track","title":"Saved Song","artist":"Artist","album":"Mix"}]`))
	}))
	defer server.Close()
	client, err := newServiceClient(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(client, nil)
	m.current = playlistsScreen
	m.playlists = []musicItem{{ID: "saved-mix", Name: "Saved Mix"}}
	load := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	result := load().(listMsg)
	m.Update(result)
	if requested != "/playlists/saved-mix/tracks" {
		t.Fatalf("used %q for saved playlist", requested)
	}
	if m.current != playlistTracksScreen || len(m.tracks) != 1 || m.tracks[0].Title != "Saved Song" {
		t.Fatalf("saved playlist tracks did not load: %#v", m.tracks)
	}
}

func TestSignedOutModelDoesNotLoadSavedLibrary(t *testing.T) {
	m := newModel(nil, nil)
	m.artists = []musicItem{}
	m.width, m.height = 100, 30
	if got := m.View().Content; !strings.Contains(got, "Sign in") {
		t.Fatal("signed-out view should explain how to sign in")
	}
	if m.current != artistsScreen {
		t.Fatalf("signed-out startup screen is %q, want artists", m.current)
	}
}
