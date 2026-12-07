package apple

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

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

func (a *AppleProvider) NeedleLibraryArtists(ctx context.Context) ([]NeedleArtist, error) {
	type artistPage struct {
		Data []needleArtistResource `json:"data"`
		Next string                 `json:"next"`
	}
	return needleLibraryPages(ctx, a, "/me/library/artists?limit=100",
		func(page artistPage) ([]NeedleArtist, string) {
			return needleArtists(page.Data), page.Next
		})
}

func (a *AppleProvider) NeedleLibraryArtistAlbums(ctx context.Context, id string) ([]provider.Album, error) {
	if err := validateResourceID(id); err != nil {
		return nil, err
	}
	endpoint := "/me/library/artists/" + url.PathEscape(id) + "/albums?limit=100"
	return needleLibraryPages(ctx, a, endpoint,
		func(page paginatedAlbums) ([]provider.Album, string) {
			albums := make([]provider.Album, 0, len(page.Data))
			for _, album := range page.Data {
				albums = append(albums, toAlbum(album))
			}
			return albums, page.Next
		})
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

// NeedleSearchArtists looks in the catalog without asking for subscriber data.
func (a *AppleProvider) NeedleSearchArtists(ctx context.Context, query string) ([]NeedleArtist, error) {
	storefront, err := a.storefront(ctx)
	if err != nil {
		return nil, err
	}
	endpoint := fmt.Sprintf("/catalog/%s/search?term=%s&types=artists&limit=25",
		storefront, url.QueryEscape(query))
	req, err := a.newRequest(ctx, http.MethodGet, endpoint)
	if err != nil {
		return nil, err
	}
	var found struct {
		Results struct {
			Artists struct {
				Data []needleArtistResource `json:"data"`
			} `json:"artists"`
		} `json:"results"`
	}
	if err := a.do(req, &found); err != nil {
		return nil, err
	}
	return needleArtists(found.Results.Artists.Data), nil
}
