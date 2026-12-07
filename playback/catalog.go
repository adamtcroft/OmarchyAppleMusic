package main

import (
	"context"
	"net/http"
	"strings"

	"github.com/simone-vibes/vibez/internal/provider"
	"github.com/simone-vibes/vibez/internal/provider/apple"
)

//////////////////////////////////////////////////////////////////////////////
// Artists, albums and playlists
//
// Browse saved music through library IDs and use catalog IDs for search
// results. Keep the track records needed to play the selected collection.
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

func (p *playbackServer) browse(w http.ResponseWriter, r *http.Request, fromLibrary bool,
	respond func(http.ResponseWriter, *http.Request)) {
	if fromLibrary && !p.signedIn() {
		writeError(w, http.StatusUnauthorized, "Sign in to browse your Apple Music library.")
		return
	}
	if err := p.ensureDeveloperToken(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	respond(w, r)
}

func (p *playbackServer) artists(w http.ResponseWriter, r *http.Request) {
	artists, err := p.catalog.NeedleLibraryArtists(r.Context())
	sendArtists(w, artists, err)
}

func (p *playbackServer) search(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		writeJSON(w, http.StatusOK, []item{})
		return
	}
	artists, err := p.catalog.NeedleSearchArtists(r.Context(), query)
	sendArtists(w, artists, err)
}

func sendArtists(w http.ResponseWriter, artists []apple.NeedleArtist, err error) {
	result := make([]item, 0, len(artists))
	for _, artist := range artists {
		result = append(result, item{ID: artist.ID, Name: artist.Name, Artwork: artist.ArtworkURL})
	}
	sendList(w, result, err)
}

func (p *playbackServer) artistAlbums(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	fetch := p.catalog.GetArtistAlbums
	if strings.HasPrefix(id, "r.") {
		fetch = p.catalog.NeedleLibraryArtistAlbums
	}
	albums, err := fetch(r.Context(), id)
	result := make([]item, 0, len(albums))
	for _, album := range albums {
		id := album.ID
		if album.CatalogID != "" {
			id = album.CatalogID
		}
		result = append(result, item{
			ID: id, Name: album.Title, Artist: album.Artist, Artwork: album.ArtworkURL,
			Subtitle: album.ReleaseDate[:min(4, len(album.ReleaseDate))],
		})
	}
	sendList(w, result, err)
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
	id := r.PathValue("id")
	fetch := p.catalog.GetAlbumTracks
	if strings.HasPrefix(id, "l.") {
		fetch = p.catalog.GetLibraryAlbumTracks
	}
	p.collectionTracks(w, r, fetch)
}

func (p *playbackServer) playlistTracks(w http.ResponseWriter, r *http.Request) {
	p.collectionTracks(w, r, p.catalog.GetPlaylistTracks)
}

func (p *playbackServer) collectionTracks(w http.ResponseWriter, r *http.Request,
	fetch func(context.Context, string) ([]provider.Track, error)) {
	tracks, err := fetch(r.Context(), r.PathValue("id"))
	sendList(w, tracksForDisplay(tracks), err)
}
