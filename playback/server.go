package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/simone-vibes/vibez/internal/config"
	"github.com/simone-vibes/vibez/internal/player"
	"github.com/simone-vibes/vibez/internal/player/browserless"
	"github.com/simone-vibes/vibez/internal/provider"
	"github.com/simone-vibes/vibez/internal/provider/apple"
)

type playbackServer struct {
	ctx        context.Context
	cfg        *config.Config
	catalog    *apple.AppleProvider
	configPath string
	helper     string
	cacheToken string

	mu              sync.Mutex
	tokenMu         sync.Mutex
	transportMu     sync.Mutex
	player          *browserless.Player
	listeners       map[chan struct{}]struct{}
	issue           string
	signingIn       bool
	checkingSession bool
}

type status struct {
	CheckingSession bool    `json:"checkingSession"`
	SignedIn        bool    `json:"signedIn"`
	SigningIn       bool    `json:"signingIn"`
	Playing         bool    `json:"playing"`
	Loading         bool    `json:"loading"`
	PositionMS      int64   `json:"positionMs"`
	DurationMS      int64   `json:"durationMs"`
	Volume          float64 `json:"volume"`
	Shuffle         bool    `json:"shuffle"`
	Index           int     `json:"index"`
	Queue           []track `json:"queue"`
	Error           string  `json:"error"`
}

//////////////////////////////////////////////////////////////////////////////
// Local connection and state
//
// The terminal app gets live state from the native player and renders the same snapshot
// after an action or when it reconnects.
//////////////////////////////////////////////////////////////////////////////

func (p *playbackServer) routes(token, host string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", p.getStatus)
	mux.HandleFunc("GET /events", p.events)
	mux.HandleFunc("GET /artists", p.libraryRoute(p.artists))
	mux.HandleFunc("GET /artists/{id}/albums", p.libraryRoute(p.artistAlbums))
	mux.HandleFunc("GET /albums", p.libraryRoute(p.albums))
	mux.HandleFunc("GET /albums/search", p.libraryRoute(p.searchAlbums))
	mux.HandleFunc("GET /albums/{id}/tracks", p.libraryRoute(p.albumTracks))
	mux.HandleFunc("GET /playlists", p.libraryRoute(p.playlists))
	mux.HandleFunc("GET /playlists/{id}/tracks", p.libraryRoute(p.playlistTracks))
	mux.HandleFunc("POST /login", p.login)
	mux.HandleFunc("POST /queue", p.queue)
	mux.HandleFunc("POST /queue/append", p.queue)
	mux.HandleFunc("POST /transport", p.transport)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.Header.Get("Origin") != "" ||
			subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			writeError(w, http.StatusUnauthorized, "Only the OmarchyAppleMusic terminal app can use this connection.")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}

func (p *playbackServer) libraryRoute(action http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !p.signedIn() {
			writeError(w, http.StatusUnauthorized, "Sign in to browse your Apple Music library.")
			return
		}
		if err := p.ensureDeveloperToken(r.Context()); err != nil {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		action(w, r)
	}
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, map[string]string{"error": message})
}

func (p *playbackServer) signedIn() bool {
	_, userToken := p.cfg.GetAppleTokens()
	return userToken != ""
}

func (p *playbackServer) snapshot() status {
	p.mu.Lock()
	current := p.player
	snapshot := status{
		CheckingSession: p.checkingSession, SignedIn: !p.checkingSession && p.signedIn(), SigningIn: p.signingIn, Error: p.issue,
		Queue: []track{}, Index: -1, Volume: 1,
	}
	p.mu.Unlock()

	if current != nil {
		state, queue, index := current.NeedleSnapshot()
		snapshot.Queue, snapshot.Index = tracksForDisplay(queue), index
		snapshot.Playing, snapshot.Loading = state.Playing, state.Loading
		snapshot.Shuffle, snapshot.Volume = state.ShuffleMode, state.Volume
		snapshot.PositionMS = state.Position.Milliseconds()
		if state.Track != nil {
			snapshot.DurationMS = state.Track.Duration.Milliseconds()
		}
		if snapshot.DurationMS == 0 && index >= 0 && index < len(queue) {
			snapshot.DurationMS = queue[index].Duration.Milliseconds()
		}
		if state.Error != "" && snapshot.Error == "" {
			snapshot.Error = state.Error
		}
	}
	return snapshot
}

func (p *playbackServer) getStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, p.snapshot())
}

func (p *playbackServer) setIssue(message string) {
	p.mu.Lock()
	p.issue = message
	p.mu.Unlock()
	p.notify()
}

func (p *playbackServer) notify() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for listener := range p.listeners {
		select {
		case listener <- struct{}{}:
		default:
		}
	}
}

func (p *playbackServer) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "Live playback updates are unavailable.")
		return
	}
	updates := make(chan struct{}, 1)
	p.mu.Lock()
	p.listeners[updates] = struct{}{}
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.listeners, updates)
		p.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	for {
		body, err := json.Marshal(p.snapshot())
		if err != nil {
			return
		}
		if _, err = fmt.Fprintf(w, "data: %s\n\n", body); err != nil {
			return
		}
		flusher.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-updates:
		}
	}
}

//////////////////////////////////////////////////////////////////////////////
// Playback actions
//
// The native player starts when a signed-in listener chooses music. Route
// buttons and desktop media keys through that same player.
//////////////////////////////////////////////////////////////////////////////

type desktopMedia interface {
	Update(player.State)
	Close() error
}

func (p *playbackServer) login(w http.ResponseWriter, _ *http.Request) {
	p.mu.Lock()
	if !p.checkingSession && !p.signingIn && !p.signedIn() {
		p.signingIn = true
		p.issue = ""
		go p.signIn()
	}
	p.mu.Unlock()
	p.notify()
	writeJSON(w, http.StatusAccepted, p.snapshot())
}

func (p *playbackServer) getPlayer() *browserless.Player {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.player
}

func (p *playbackServer) startPlayer() (*browserless.Player, error) {
	if current := p.getPlayer(); current != nil {
		return current, nil
	}
	player, err := browserless.New(p.cfg, p.catalog)
	if err != nil {
		return nil, err
	}
	player.OnSessionExpired = p.checkSavedSession
	p.mu.Lock()
	p.player = player
	p.issue = ""
	p.mu.Unlock()
	media := openDesktopMedia(player)
	updates := player.Subscribe()
	go func() {
		if media != nil {
			defer media.Close()
		}
		for state := range updates {
			if media != nil {
				media.Update(state)
			}
			p.notify()
		}
	}()
	return player, nil
}

func (p *playbackServer) close() {
	p.transportMu.Lock()
	defer p.transportMu.Unlock()
	if player := p.getPlayer(); player != nil {
		_ = player.Close()
	}
}

var musicID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,140}$`)

func (p *playbackServer) queue(w http.ResponseWriter, r *http.Request) {
	if !p.signedIn() {
		writeError(w, http.StatusUnauthorized, "Sign in to play full Apple Music tracks.")
		return
	}
	var input struct {
		Tracks  []track `json:"tracks"`
		Index   int     `json:"index"`
		Shuffle bool    `json:"shuffle"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&input); err != nil ||
		len(input.Tracks) == 0 || input.Index < 0 || input.Index >= len(input.Tracks) {
		writeError(w, http.StatusBadRequest, "Choose a track in the collection.")
		return
	}
	tracks := make([]provider.Track, 0, len(input.Tracks))
	for _, song := range input.Tracks {
		if !musicID.MatchString(song.ID) || (song.CatalogID != "" && !musicID.MatchString(song.CatalogID)) {
			writeError(w, http.StatusBadRequest, "The collection contains an invalid track ID.")
			return
		}
		artwork := song.Artwork
		if !strings.HasPrefix(artwork, "https://") {
			artwork = ""
		}
		tracks = append(tracks, provider.Track{
			ID: song.ID, CatalogID: song.CatalogID, Title: song.Title, Artist: song.Artist,
			Album: song.Album, ArtworkURL: artwork,
			Duration: time.Duration(max(0, min(song.DurationMS, (48*time.Hour).Milliseconds()))) * time.Millisecond,
		})
	}

	if err := p.ensureDeveloperToken(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	p.transportMu.Lock()
	defer p.transportMu.Unlock()
	player, err := p.startPlayer()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if r.URL.Path == "/queue/append" {
		player.NeedleAppend(tracks)
	} else if err := player.NeedlePlayCollection(tracks, input.Index, input.Shuffle); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p.notify()
	writeJSON(w, http.StatusOK, p.snapshot())
}

type transportAction struct {
	Action     string  `json:"action"`
	PositionMS int64   `json:"positionMs"`
	From       int     `json:"from"`
	To         int     `json:"to"`
	Index      int     `json:"index"`
	Volume     float64 `json:"volume"`
	Shuffle    bool    `json:"shuffle"`
}

func (p *playbackServer) transport(w http.ResponseWriter, r *http.Request) {
	var action transportAction
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&action); err != nil {
		writeError(w, http.StatusBadRequest, "Choose a playback action.")
		return
	}
	p.transportMu.Lock()
	defer p.transportMu.Unlock()
	player := p.getPlayer()
	if player == nil {
		writeError(w, http.StatusConflict, "Choose a track or playlist first.")
		return
	}
	if err := action.apply(player); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p.notify()
	writeJSON(w, http.StatusOK, p.snapshot())
}

func (action transportAction) apply(player *browserless.Player) error {
	switch action.Action {
	case "play":
		return player.Play()
	case "pause":
		return player.Pause()
	case "next":
		return player.Next()
	case "previous":
		return player.Previous()
	case "seek":
		return player.Seek(time.Duration(max(0, min(action.PositionMS, (48*time.Hour).Milliseconds()))) * time.Millisecond)
	case "remove":
		return player.RemoveFromQueue(action.From)
	case "move":
		return player.MoveInQueue(action.From, action.To)
	case "playIndex":
		return player.PlayQueueIndex(action.Index)
	case "volume":
		return player.SetVolume(action.Volume)
	case "shuffle":
		return player.SetShuffle(action.Shuffle)
	default:
		return errors.New("unknown playback action")
	}
}
