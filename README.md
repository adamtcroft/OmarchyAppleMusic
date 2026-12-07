# OmarchyAppleMusic

OmarchyAppleMusic is a terminal player for Apple Music on Omarchy. Open an artist, pick an album, and play from any track. Press Tab to browse your saved playlists. The browser opens for Apple sign-in. Playback uses the native Linux audio engine.

## Build and run

On Omarchy x86-64, the build needs Go 1.26.11 or newer, Git, curl, a C/C++ compiler, pkg-config, and GStreamer development files. The GStreamer good and libav plugins supply audio output and AAC decoding.

```sh
./bin/build
go -C tui test ./...
./build/omarchy-apple-music
```

To install it under your account and add it to Super+Space:

```sh
install -d ~/.local/bin ~/.local/share/licenses/omarchy-apple-music
install -m 0755 build/omarchy-apple-music build/needle-playback build/needle-auth ~/.local/bin/
install -m 0644 build/vibez-LICENSE ~/.local/share/licenses/omarchy-apple-music/
omarchy tui install OmarchyAppleMusic ~/.local/bin/omarchy-apple-music tile audio-x-generic
omarchy menu refresh
```

See [Playback on Omarchy](playback/README.md) for sign-in and audio details.

## Keys

| Key | Action |
| --- | --- |
| ↑ / ↓ | Move through a list |
| Enter | Open a selection or play the selected track |
| Tab | Saved playlists |
| Shift+Tab | Artists |
| / | Search catalog artists |
| s | Open Apple sign-in in the browser |
| Space | Play or pause |
| n / p | Next or previous track |
| z | Shuffle the selected album or playlist |
| a | Add the selected track to the queue |
| q | Open the queue |
| x | Remove a queued track |
| J / K | Move a queued track down or up |
| [ / ] | Seek back or forward 10 seconds |
| Esc | Go back |
| ? | Show help |
| Q / Ctrl+C | Quit |
