package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/simone-vibes/vibez/internal/auth"
	"github.com/simone-vibes/vibez/internal/config"
	"github.com/simone-vibes/vibez/internal/provider/apple"
)

//////////////////////////////////////////////////////////////////////////////
// Process and Apple Music sign-in
//
// Only the terminal app receives the random key for the local HTTP connection.
// The separate sign-in helper opens the authorization page on request.
//////////////////////////////////////////////////////////////////////////////

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	configDir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	// Both the player and the sign-in helper read the developer token under
	// os.UserCacheDir. Linux can keep that cache separate via XDG_CACHE_HOME.
	if runtime.GOOS == "linux" {
		cacheDir = filepath.Join(cacheDir, "needle")
		if err := os.MkdirAll(cacheDir, 0700); err != nil {
			return err
		}
		if err := os.Setenv("XDG_CACHE_HOME", cacheDir); err != nil {
			return err
		}
	}
	configPath := filepath.Join(configDir, "needle", "apple-music.json")

	helper := os.Getenv("NEEDLE_AUTH")
	if helper == "" {
		executable, err := os.Executable()
		if err != nil {
			return err
		}
		name := "needle-auth"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		helper = filepath.Join(filepath.Dir(executable), name)
	}

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()

	token := rand.Text()
	if err := json.NewEncoder(os.Stdout).Encode(map[string]string{
		"url": "http://" + listener.Addr().String(), "token": token,
	}); err != nil {
		return err
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	_, savedUserToken := cfg.GetAppleTokens()
	p := &playbackServer{
		ctx: ctx, cfg: cfg, catalog: apple.New(cfg), configPath: configPath, helper: helper,
		cacheToken: filepath.Join(cacheDir, "vibez", "devtoken.json"),
		listeners:  make(map[chan struct{}]struct{}), checkingSession: savedUserToken != "",
	}
	defer p.close()

	// A closed control pipe means the terminal client has exited, even when
	// its process was killed before it could stop playback itself.
	go func() {
		var input [1]byte
		for {
			if _, err := os.Stdin.Read(input[:]); err != nil {
				stop()
				return
			}
		}
	}()
	if p.checkingSession {
		go p.restoreSession()
	}

	server := &http.Server{
		Handler: p.routes(token, listener.Addr().String()), ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (p *playbackServer) helperCommand(ctx context.Context, action string) error {
	return exec.CommandContext(ctx, p.helper, "--config", p.configPath, "auth", action).Run()
}

func (p *playbackServer) loadDeveloperToken() bool {
	if expires, ok := auth.DeveloperTokenExpiry(p.cfg.DeveloperToken()); ok && time.Now().Before(expires) {
		return true
	}
	raw, err := os.ReadFile(p.cacheToken)
	if err != nil {
		return false
	}
	var cached struct {
		Token     string `json:"token"`
		ExpiresAt int64  `json:"expires_at"`
	}
	if json.Unmarshal(raw, &cached) != nil || cached.Token == "" || cached.ExpiresAt <= time.Now().Unix() {
		return false
	}
	p.cfg.SetRuntimeDeveloperToken(cached.Token)
	return true
}

func (p *playbackServer) ensureDeveloperToken(ctx context.Context) error {
	if p.loadDeveloperToken() {
		return nil
	}
	p.tokenMu.Lock()
	defer p.tokenMu.Unlock()
	if p.loadDeveloperToken() {
		return nil
	}
	if err := p.helperCommand(ctx, "status"); err != nil || !p.loadDeveloperToken() {
		return errors.New("could not connect to Apple Music for app authorization")
	}
	return nil
}

func (p *playbackServer) signIn() {
	defer func() {
		p.mu.Lock()
		p.signingIn = false
		p.mu.Unlock()
		p.notify()
	}()
	ctx, cancel := context.WithTimeout(p.ctx, 6*time.Minute)
	defer cancel()
	if err := p.ensureDeveloperToken(ctx); err != nil {
		p.setIssue(err.Error())
		return
	}
	if err := p.helperCommand(ctx, "login"); err != nil {
		p.setIssue("Apple Music sign-in did not finish. Open Sign in to try again.")
		return
	}
	fresh, err := config.Load(p.configPath)
	if err != nil {
		p.setIssue("Could not open the saved Apple Music session.")
		return
	}
	_, userToken := fresh.GetAppleTokens()
	if userToken == "" {
		p.setIssue("Apple Music did not return a session. Open Sign in to try again.")
		return
	}
	if outcome, storefront := auth.CheckTokens(p.cfg.DeveloperToken(), userToken); outcome == auth.UserTokenRejected {
		p.setIssue("Apple Music rejected the session. Open Sign in to try again.")
		return
	} else if storefront != "" {
		fresh.SetStorefront(storefront)
	}
	p.cfg.SetStorefront(fresh.Storefront())
	p.cfg.SetUserToken(userToken)
	p.catalog.InvalidateLibraryCache()
	p.mu.Lock()
	if p.player != nil {
		p.player.ResetSessionExpired()
	}
	p.mu.Unlock()
}

func (p *playbackServer) restoreSession() {
	ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
	defer cancel()
	if p.ensureDeveloperToken(ctx) == nil {
		p.checkSavedSession()
	}
	p.mu.Lock()
	p.checkingSession = false
	p.mu.Unlock()
	p.notify()
}

func (p *playbackServer) checkSavedSession() {
	developerToken, userToken := p.cfg.GetAppleTokens()
	if userToken == "" {
		return
	}
	outcome, storefront := auth.CheckTokens(developerToken, userToken)
	p.mu.Lock()
	_, current := p.cfg.GetAppleTokens()
	if !p.signingIn && current == userToken {
		if outcome == auth.UserTokenRejected {
			p.cfg.SetUserToken("")
			p.issue = "Your Apple Music session expired. Sign in again to continue."
		}
		if storefront != "" {
			p.cfg.SetStorefront(storefront)
		}
	}
	p.mu.Unlock()
	p.notify()
}
