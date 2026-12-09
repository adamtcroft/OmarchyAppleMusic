package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type bootstrap struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

//////////////////////////////////////////////////////////////////////////////
// Local playback process
//
// The native service prints a temporary loopback address and token on launch.
// Keep its control pipe open for the whole terminal session so playback belongs
// to this UI and shuts down cleanly when the user exits.
//////////////////////////////////////////////////////////////////////////////

func main() {
	service, process, control, err := startService()
	if err != nil {
		fmt.Fprintln(os.Stderr, "omarchy-apple-music:", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	updates := make(chan playbackStatus, 1)
	go service.stream(ctx, updates)

	program := tea.NewProgram(newModel(service, updates))
	_, runErr := program.Run()
	cancel()
	_ = control.Close()
	stopService(process)
	if runErr != nil {
		fmt.Fprintln(os.Stderr, "omarchy-apple-music:", runErr)
		os.Exit(1)
	}
}

func startService() (*serviceClient, *exec.Cmd, io.WriteCloser, error) {
	path := os.Getenv("NEEDLE_PLAYBACK")
	if path == "" {
		executable, err := os.Executable()
		if err != nil {
			return nil, nil, nil, err
		}
		name := "needle-playback"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		path = filepath.Join(filepath.Dir(executable), name)
		if _, err := os.Stat(path); err != nil {
			path, err = exec.LookPath(name)
			if err != nil {
				return nil, nil, nil, errors.New("needle-playback is missing; install the OmarchyAppleMusic playback companion")
			}
		}
	}

	command := exec.Command(path)
	control, err := command.StdinPipe()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("open playback control pipe: %w", err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		_ = control.Close()
		return nil, nil, nil, fmt.Errorf("open playback startup pipe: %w", err)
	}
	command.Stderr = os.Stderr
	if err := command.Start(); err != nil {
		_ = control.Close()
		return nil, nil, nil, fmt.Errorf("start playback service: %w", err)
	}

	reader := bufio.NewReader(stdout)
	line := make(chan struct {
		value string
		err   error
	}, 1)
	go func() {
		value, err := reader.ReadString('\n')
		line <- struct {
			value string
			err   error
		}{value, err}
	}()
	var message struct {
		value string
		err   error
	}
	select {
	case message = <-line:
	case <-time.After(8 * time.Second):
		_ = control.Close()
		_ = command.Process.Kill()
		_ = command.Wait()
		return nil, nil, nil, errors.New("playback service did not provide a local connection")
	}
	if message.err != nil {
		_ = control.Close()
		_ = command.Wait()
		return nil, nil, nil, fmt.Errorf("read playback service address: %w", message.err)
	}
	var info bootstrap
	if err := json.Unmarshal([]byte(strings.TrimSpace(message.value)), &info); err != nil || info.URL == "" || info.Token == "" {
		_ = control.Close()
		_ = command.Process.Kill()
		_ = command.Wait()
		return nil, nil, nil, errors.New("playback service returned an invalid local connection")
	}
	go func() { _, _ = io.Copy(io.Discard, reader) }()
	client, err := newServiceClient(info.URL, info.Token)
	if err != nil {
		_ = control.Close()
		_ = command.Process.Kill()
		_ = command.Wait()
		return nil, nil, nil, err
	}
	return client, command, control, nil
}

func stopService(command *exec.Cmd) {
	finished := make(chan error, 1)
	go func() { finished <- command.Wait() }()
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		_ = command.Process.Kill()
		<-finished
	}
}
