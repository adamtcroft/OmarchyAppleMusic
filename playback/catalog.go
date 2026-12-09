package main

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/simone-vibes/vibez/internal/provider"
)

//////////////////////////////////////////////////////////////////////////////
// Artists, albums and playlists
//
// Use library IDs throughout browsing so collections contain the music the
// listener saved. Tracks still carry the catalog IDs needed for streaming.
//////////////////////////////////////////////////////////////////////////////

type item struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Artist   string `json:"artist,omitempty"`
	Artwork  string `json:"artwork,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`
}

type track struct {
	ID         string `json:"id"`
	CatalogID  string `json:"catalogId,omitempty"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	Album      string `json:"album"`
	Artwork    string `json:"artwork"`
	DurationMS int64  `json:"durationMs"`
}

func tracksForDisplay(tracks []provider.Track) []track {
	result := make([]track, 0, len(tracks))
	for _, song := range tracks {
		result = append(result, track{
			ID: song.ID, CatalogID: song.CatalogID, Title: song.Title, Artist: song.Artist,
			Album: song.Album, Artwork: song.ArtworkURL, DurationMS: song.Duration.Milliseconds(),
		})
	}
	return result
}

func sendList(w http.ResponseWriter, values any, err error) {
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, values)
}

func (p *playbackServer) artists(w http.ResponseWriter, r *http.Request) {
	offset, ok := libraryOffset(w, r)
	if !ok {
		return
	}
	artists, next, err := p.catalog.NeedleLibraryArtistPage(r.Context(), offset)
	result := make([]item, 0, len(artists))
	for _, artist := range artists {
		result = append(result, item{ID: artist.ID, Name: artist.Name, Artwork: artist.ArtworkURL})
	}
	sendList(w, libraryPage{Items: result, Next: next}, err)
}

func (p *playbackServer) artistAlbums(w http.ResponseWriter, r *http.Request) {
	albums, err := p.catalog.NeedleLibraryArtistAlbums(r.Context(), r.PathValue("id"))
	sendList(w, albumsForDisplay(albums), err)
}

func (p *playbackServer) albums(w http.ResponseWriter, r *http.Request) {
	offset, ok := libraryOffset(w, r)
	if !ok {
		return
	}
	albums, next, err := p.catalog.NeedleLibraryAlbumPage(r.Context(), offset)
	sendList(w, libraryPage{Items: albumsForDisplay(albums), Next: next}, err)
}

func (p *playbackServer) searchAlbums(w http.ResponseWriter, r *http.Request) {
	term := strings.TrimSpace(r.URL.Query().Get("q"))
	if term == "" {
		sendList(w, []item{}, nil)
		return
	}
	albums, err := p.catalog.NeedleSearchLibraryAlbums(r.Context(), term)
	sendList(w, albumsForDisplay(albums), err)
}

type libraryPage struct {
	Items []item `json:"items"`
	Next  int    `json:"next"`
}

func libraryOffset(w http.ResponseWriter, r *http.Request) (int, bool) {
	value := r.URL.Query().Get("offset")
	if value == "" {
		return 0, true
	}
	offset, err := strconv.Atoi(value)
	if err != nil || offset < 0 {
		writeError(w, http.StatusBadRequest, "Invalid library page.")
		return 0, false
	}
	return offset, true
}

func albumsForDisplay(albums []provider.Album) []item {
	result := make([]item, 0, len(albums))
	for _, album := range albums {
		result = append(result, item{
			ID: album.ID, Name: album.Title, Artist: album.Artist, Artwork: album.ArtworkURL,
			Subtitle: album.ReleaseDate[:min(4, len(album.ReleaseDate))],
		})
	}
	return result
}

func (p *playbackServer) playlists(w http.ResponseWriter, r *http.Request) {
	playlists, err := p.catalog.GetLibraryPlaylists(r.Context())
	result := make([]item, 0, len(playlists))
	for _, playlist := range playlists {
		result = append(result, item{ID: playlist.ID, Name: playlist.Name, Artwork: playlist.ArtworkURL})
	}
	sendList(w, result, err)
}

func (p *playbackServer) albumTracks(w http.ResponseWriter, r *http.Request) {
	p.collectionTracks(w, r, p.catalog.GetLibraryAlbumTracks)
}

func (p *playbackServer) playlistTracks(w http.ResponseWriter, r *http.Request) {
	p.collectionTracks(w, r, p.catalog.GetPlaylistTracks)
}

func (p *playbackServer) collectionTracks(w http.ResponseWriter, r *http.Request,
	fetch func(context.Context, string) ([]provider.Track, error)) {
	tracks, err := fetch(r.Context(), r.PathValue("id"))
	sendList(w, tracksForDisplay(tracks), err)
}
