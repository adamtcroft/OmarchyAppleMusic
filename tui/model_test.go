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
		case "GET /artists":
			_, _ = w.Write([]byte(`{"items":[{"id":"artist-id","name":"Test artist"}],"next":0}`))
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
	_, preload := m.Update(statusMsg{SignedIn: true})
	artistPage := preload().(tea.BatchMsg)[0]()
	m.Update(artistPage)
	if m.current != libraryScreen {
		t.Fatalf("opened on %q, want library", m.current)
	}
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	m.handleKey(enter)
	openArtist := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.current != artistAlbumsScreen || m.artist.Name != "Test artist" {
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
	m.handleKey(tea.KeyPressMsg{Code: '/'})
	m.Update(tea.PasteMsg{Content: "after"})
	if m.itemCount() != 1 {
		t.Fatalf("track filter should show one match, got %d", m.itemCount())
	}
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
	m.Update(statusMsg{SignedIn: true})
	m.handleKey(tea.KeyPressMsg{Code: 'j'})
	m.handleKey(tea.KeyPressMsg{Code: tea.KeyDown})
	m.handleKey(tea.KeyPressMsg{Code: 'k'})
	if m.cursor != 1 {
		t.Fatalf("playlist should be selected, cursor is %d", m.cursor)
	}
	m.current = playlistsScreen
	m.cursor = 0
	m.library[playlistsScreen].items = []musicItem{
		{ID: "other", Name: "Other Playlist"},
		{ID: "saved-mix", Name: "Saved Mix"},
	}
	m.handleKey(tea.KeyPressMsg{Code: '/'})
	m.Update(tea.PasteMsg{Content: "mix"})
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

func TestLoginUsesEnterAndSavedSessionOpensLibrary(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodPost || r.URL.Path != "/login" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"signingIn":true}`))
	}))
	defer server.Close()
	client, err := newServiceClient(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(client, nil)
	m.width, m.height = 70, 18
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	m.Update(statusMsg{CheckingSession: true})
	if m.current != loginScreen || !strings.Contains(m.View().Content, "Sign in to Apple Music") {
		t.Fatalf("expected the login menu while checking the saved session, got %q", m.current)
	}
	if m.handleKey(enter) != nil {
		t.Fatal("Enter must wait for the saved session check")
	}
	m.Update(statusMsg{})
	if m.handleKey(tea.KeyPressMsg{Code: 's'}) != nil {
		t.Fatal("sign-in should be a menu selection")
	}
	m.handleKey(tea.KeyPressMsg{Code: 'j'})
	if m.cursor != 1 {
		t.Fatal("j should select Quit")
	}
	m.handleKey(tea.KeyPressMsg{Code: tea.KeyUp})
	login := m.handleKey(enter)
	if login == nil || m.handleKey(enter) != nil {
		t.Fatal("Enter should send one login request")
	}
	result := login().(actionMsg)
	m.Update(result)
	if requests != 1 || result.err != nil {
		t.Fatalf("login requests %d, error %v", requests, result.err)
	}
	m.Update(statusMsg{SignedIn: true})
	if m.current != libraryScreen || !strings.Contains(m.View().Content, "Playlists") {
		t.Fatalf("sign-in should open the personal library, got %q", m.current)
	}
	restarted := newModel(client, nil)
	restarted.Update(statusMsg{SignedIn: true})
	if restarted.current != libraryScreen || requests != 1 {
		t.Fatal("a restored session should open the library without another login")
	}
}

func TestArtistFilterOpensTheHighlightedMatchOnEnter(t *testing.T) {
	var requested string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = r.URL.Path
		_, _ = w.Write([]byte(`[]`))
	}))
	defer server.Close()
	client, err := newServiceClient(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(client, nil)
	m.Update(statusMsg{SignedIn: true})
	m.open(artistsScreen)
	m.library[artistsScreen].items = []musicItem{
		{ID: "r.other", Name: "Night Train"},
		{ID: "r.first", Name: "Rage Against the Machine"},
		{ID: "r.second", Name: "Rage"},
	}

	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	m.handleKey(tea.KeyPressMsg{Code: '/'})
	m.handleKey(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if cmd := m.handleKey(enter); cmd != nil || !m.searchMode {
		t.Fatal("Enter with no matches should leave the search field active")
	}
	m.handleKey(tea.KeyPressMsg{Code: tea.KeyBackspace})
	for _, letter := range "rage" {
		if cmd := m.handleKey(tea.KeyPressMsg{Code: letter, Text: string(letter)}); cmd != nil {
			t.Fatal("typing should filter the loaded artists without a request")
		}
	}
	if artists := m.visibleItems(); len(artists) != 2 || m.cursor != 0 || artists[0].ID != "r.first" {
		t.Fatalf("first match should be highlighted while typing: %#v", artists)
	}
	m.handleKey(tea.KeyPressMsg{Code: tea.KeyDown})
	open := m.handleKey(enter)
	if open == nil || m.current != artistAlbumsScreen || m.searchMode {
		t.Fatal("Enter should open the highlighted artist in one step")
	}
	m.Update(open())
	if requested != "/artists/r.second/albums" {
		t.Fatalf("unexpected artist route: %q", requested)
	}

	escape := tea.KeyPressMsg{Code: tea.KeyEsc}
	m.handleKey(escape)
	if m.current != artistsScreen || m.cursor != 1 || m.searchQuery != "rage" {
		t.Fatal("returning should keep the filtered results and selected match")
	}
	m.handleKey(escape)
	if len(m.visibleItems()) != 3 {
		t.Fatal("Escape should clear the filter")
	}
}

func TestAlbumMenuLoadsMoreWithoutReplacingSavedAlbums(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/albums" {
			t.Errorf("unexpected album path %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("offset") {
		case "0":
			_, _ = w.Write([]byte(`{"items":[{"id":"l.first","name":"First album"}],"next":100}`))
		case "100":
			_, _ = w.Write([]byte(`{"items":[{"id":"l.second","name":"Second album"}],"next":0}`))
		default:
			t.Errorf("unexpected offset %s", r.URL.RawQuery)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := newServiceClient(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(client, nil)
	_, preload := m.Update(statusMsg{SignedIn: true})
	albumPage := preload().(tea.BatchMsg)[2]()
	m.Update(albumPage)
	m.cursor = 2
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	m.handleKey(enter)
	if m.current != albumsScreen || m.itemCount() != 2 || m.rows()[1].title != "Load more albums" {
		t.Fatalf("expected one saved album and a next page, got %#v", m.rows())
	}
	m.handleKey(tea.KeyPressMsg{Code: tea.KeyDown})
	m.Update(m.handleKey(enter)())
	albums := m.library[albumsScreen].items
	if m.itemCount() != 2 || len(albums) != 2 || albums[0].ID != "l.first" || albums[1].ID != "l.second" {
		t.Fatalf("unexpected albums after loading the final page: %#v", albums)
	}
	if m.cursor != 1 {
		t.Fatal("expected the first newly loaded album to be selected")
	}
}

func TestArtistPreloadPublishesEachPageAndKeepsLoadedArtistsOnRetry(t *testing.T) {
	secondPageRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path + "?" + r.URL.RawQuery {
		case "/artists?offset=0":
			_, _ = w.Write([]byte(`{"items":[{"id":"r.first","name":"First artist"}],"next":100}`))
		case "/artists?offset=100":
			secondPageRequests++
			if secondPageRequests == 1 {
				http.Error(w, "try again", http.StatusBadGateway)
				return
			}
			_, _ = w.Write([]byte(`{"items":[{"id":"r.second","name":"Second artist"}],"next":0}`))
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := newServiceClient(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(client, nil)
	m.width, m.height = 70, 18
	_, preload := m.Update(statusMsg{SignedIn: true})
	next := m.update(preload().(tea.BatchMsg)[0]())
	if m.current != libraryScreen || next == nil {
		t.Fatal("sign-in should fetch the first artist page from the library menu and schedule the next page")
	}
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	if cmd := m.handleKey(enter); cmd != nil || m.itemCount() != 1 {
		t.Fatal("opening Artists should show the fetched page without starting another request")
	}
	if view := m.View().Content; !strings.Contains(view, "First artist") || !strings.Contains(view, "Loading more artists") {
		t.Fatalf("first page should be visible while the second loads: %q", view)
	}
	if cmd := m.handleKey(enter); cmd == nil || m.current != artistAlbumsScreen {
		t.Fatal("the first artist should be selectable while more pages are loading")
	}
	m.Update(next())
	m.goBack()
	if m.itemCount() != 1 {
		t.Fatal("a failed page should leave the loaded artists in place")
	}
	retry := m.handleKey(tea.KeyPressMsg{Code: 'r'})
	if retry == nil {
		t.Fatal("r should retry the failed artist page")
	}
	secondPage := retry()
	_, more := m.Update(secondPage)
	if more != nil || m.itemCount() != 2 || m.visibleItems()[1].ID != "r.second" {
		t.Fatal("expected the retried page to append to the first")
	}

	m.Update(statusMsg{})
	m.Update(statusMsg{SignedIn: true})
	m.Update(secondPage)
	if list := m.library[artistsScreen]; len(list.items) != 0 {
		t.Fatal("a response from a previous session reached the new library")
	}
}

func TestAlbumFilterSearchesBeyondTheLoadedPage(t *testing.T) {
	var opened string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/albums/search":
			if r.URL.Query().Get("q") != "night" {
				t.Errorf("unexpected album search: %q", r.URL.Query().Get("q"))
			}
			_, _ = w.Write([]byte(`[{"id":"l.local","name":"Night Drive"},{"id":"l.remote","name":"Night Songs"}]`))
		case "/albums/l.remote/tracks":
			opened = r.URL.Path
			_, _ = w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := newServiceClient(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(client, nil)
	m.Update(statusMsg{SignedIn: true})
	m.open(albumsScreen)
	m.library[albumsScreen] = &libraryList{
		items: []musicItem{{ID: "l.local", Name: "Night Drive"}},
		next:  100,
	}
	m.handleKey(tea.KeyPressMsg{Code: '/'})
	search := m.update(tea.PasteMsg{Content: "night"})
	if search == nil || m.itemCount() != 1 {
		t.Fatal("local matches should be selectable before the library search completes")
	}
	m.Update(search())
	if m.itemCount() != 2 {
		t.Fatalf("expected the local match and one additional match, got %d", m.itemCount())
	}
	m.handleKey(tea.KeyPressMsg{Code: tea.KeyDown})
	open := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if open == nil {
		t.Fatal("Enter should open the album found by the library search")
	}
	m.Update(open())
	if opened == "" || m.album.ID != "l.remote" {
		t.Fatal("Enter did not open the saved album")
	}
}
