package apple

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/simone-vibes/vibez/internal/provider"
)

//////////////////////////////////////////////////////////////////////////////
// Saved artists and albums
//
// Follow Apple's library relationships so artists with the same name stay
// distinct and saved albums keep their library track IDs.
//////////////////////////////////////////////////////////////////////////////

type NeedleArtist struct {
	ID         string
	Name       string
	ArtworkURL string
}

type needleArtistResource struct {
	ID         string `json:"id"`
	Attributes struct {
		Name    string       `json:"name"`
		Artwork artworkAttrs `json:"artwork"`
	} `json:"attributes"`
}

func needleArtists(resources []needleArtistResource) []NeedleArtist {
	artists := make([]NeedleArtist, 0, len(resources))
	for _, artist := range resources {
		artists = append(artists, NeedleArtist{
			ID: artist.ID, Name: provider.Clean(artist.Attributes.Name),
			ArtworkURL: artist.Attributes.Artwork.formatted(400),
		})
	}
	return artists
}

func (a *AppleProvider) NeedleLibraryArtistPage(ctx context.Context, offset int) ([]NeedleArtist, int, error) {
	artists, next, err := needleLibraryPage[needleArtistResource](ctx, a, "/me/library/artists", offset)
	return needleArtists(artists), next, err
}

func (a *AppleProvider) NeedleLibraryArtistAlbums(ctx context.Context, id string) ([]provider.Album, error) {
	if err := validateResourceID(id); err != nil {
		return nil, err
	}
	endpoint := "/me/library/artists/" + url.PathEscape(id) + "/albums?limit=100"
	return a.needleAlbums(ctx, endpoint)
}

func (a *AppleProvider) NeedleSearchLibraryAlbums(ctx context.Context, term string) ([]provider.Album, error) {
	type albumSearchResponse struct {
		Results struct {
			Albums paginatedAlbums `json:"library-albums"`
		} `json:"results"`
	}
	query := url.Values{"types": {"library-albums"}, "term": {term}, "limit": {"25"}}
	return needleLibraryPages(ctx, a, "/me/library/search?"+query.Encode(),
		func(page albumSearchResponse) ([]provider.Album, string) {
			return needleAlbumItems(page.Results.Albums.Data), page.Results.Albums.Next
		})
}

func (a *AppleProvider) NeedleLibraryAlbumPage(ctx context.Context, offset int) ([]provider.Album, int, error) {
	albums, next, err := needleLibraryPage[albumResource](ctx, a, "/me/library/albums", offset)
	return needleAlbumItems(albums), next, err
}

func needleLibraryPage[Resource any](ctx context.Context, a *AppleProvider, endpoint string, offset int) ([]Resource, int, error) {
	req, err := a.newRequest(ctx, http.MethodGet, endpoint+"?limit=100&offset="+strconv.Itoa(offset))
	if err != nil {
		return nil, 0, err
	}
	var page struct {
		Data []Resource `json:"data"`
		Next string     `json:"next"`
	}
	if err := a.do(req, &page); err != nil {
		return nil, 0, err
	}

	next := 0
	if page.Next != "" {
		link, err := url.Parse(page.Next)
		if err != nil {
			return nil, 0, err
		}
		next, err = strconv.Atoi(link.Query().Get("offset"))
		if err != nil || next <= offset {
			return nil, 0, fmt.Errorf("Apple Music returned an invalid next library page")
		}
	}
	return page.Data, next, nil
}

func (a *AppleProvider) needleAlbums(ctx context.Context, endpoint string) ([]provider.Album, error) {
	return needleLibraryPages(ctx, a, endpoint,
		func(page paginatedAlbums) ([]provider.Album, string) {
			return needleAlbumItems(page.Data), page.Next
		})
}

func needleAlbumItems(resources []albumResource) []provider.Album {
	albums := make([]provider.Album, 0, len(resources))
	for _, album := range resources {
		albums = append(albums, toAlbum(album))
	}
	return albums
}

func needleLibraryPages[Page, Item any](ctx context.Context, a *AppleProvider, endpoint string,
	entries func(Page) ([]Item, string)) ([]Item, error) {
	var result []Item
	for pages := 0; endpoint != ""; pages++ {
		if pages == 500 {
			return nil, fmt.Errorf("the library returned too many pages")
		}
		req, err := a.newRequest(ctx, http.MethodGet, endpoint)
		if err != nil {
			return nil, err
		}
		var page Page
		if err := a.do(req, &page); err != nil {
			return nil, err
		}
		items, next := entries(page)
		result = append(result, items...)
		endpoint = next
	}
	return result, nil
}
