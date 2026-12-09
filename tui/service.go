package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type musicItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Artist   string `json:"artist"`
	Artwork  string `json:"artwork"`
	Subtitle string `json:"subtitle"`
}

type musicTrack struct {
	ID         string `json:"id"`
	CatalogID  string `json:"catalogId"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	Album      string `json:"album"`
	Artwork    string `json:"artwork"`
	DurationMS int64  `json:"durationMs"`
}

type playbackStatus struct {
	CheckingSession bool         `json:"checkingSession"`
	SignedIn        bool         `json:"signedIn"`
	SigningIn       bool         `json:"signingIn"`
	Playing         bool         `json:"playing"`
	Loading         bool         `json:"loading"`
	PositionMS      int64        `json:"positionMs"`
	DurationMS      int64        `json:"durationMs"`
	Shuffle         bool         `json:"shuffle"`
	Index           int          `json:"index"`
	Queue           []musicTrack `json:"queue"`
	Error           string       `json:"error"`
}

type serviceClient struct {
	base  string
	token string
	http  *http.Client
}

//////////////////////////////////////////////////////////////////////////////
// Loopback service client
//
// This client talks to the local native playback process. Its bearer token
// stays in memory and requests bypass environment proxies.
//////////////////////////////////////////////////////////////////////////////

func newServiceClient(address, token string) (*serviceClient, error) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" || parsed.Port() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") || token == "" {
		return nil, errors.New("playback service returned an invalid local connection")
	}
	return &serviceClient{
		base:  "http://" + net.JoinHostPort(parsed.Hostname(), parsed.Port()),
		token: token,
		http: &http.Client{
			Transport:     &http.Transport{Proxy: nil},
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (c *serviceClient) request(ctx context.Context, method, route string, body any) ([]byte, error) {
	if c.base == "" || c.token == "" {
		return nil, errors.New("playback service address is invalid")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+route, payload)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var problem struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &problem) == nil && problem.Error != "" {
			return nil, errors.New(problem.Error)
		}
		return nil, fmt.Errorf("playback service returned HTTP %d", response.StatusCode)
	}
	return data, nil
}

func getJSON[T any](ctx context.Context, c *serviceClient, route string) (T, error) {
	var result T
	data, err := c.request(ctx, http.MethodGet, route, nil)
	if err != nil {
		return result, err
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return result, err
	}
	return result, nil
}

func (c *serviceClient) post(ctx context.Context, route string, body any) (playbackStatus, error) {
	var result playbackStatus
	data, err := c.request(ctx, http.MethodPost, route, body)
	if err != nil {
		return result, err
	}
	if len(data) != 0 {
		err = json.Unmarshal(data, &result)
	}
	return result, err
}

func (c *serviceClient) stream(ctx context.Context, updates chan<- playbackStatus) {
	delay := 250 * time.Millisecond
	for ctx.Err() == nil {
		c.readEvents(ctx, updates)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if delay < 3*time.Second {
			delay *= 2
		}
	}
}

func (c *serviceClient) readEvents(ctx context.Context, updates chan<- playbackStatus) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/events", nil)
	if err != nil {
		return
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Accept", "text/event-stream")
	response, err := c.http.Do(request)
	if err != nil {
		return
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return
	}
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 4096), 4<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		var snapshot playbackStatus
		if json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &snapshot) != nil {
			continue
		}
		select {
		case updates <- snapshot:
		case <-ctx.Done():
			return
		}
	}
}
