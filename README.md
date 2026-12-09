# OmarchyAppleMusic

OmarchyAppleMusic is a terminal player that uses the active Omarchy theme. Choose **Sign in to Apple Music** and press Enter to authorize the app in your browser. The app restores that session on later launches and opens **Your library**.

The app starts loading your saved artists, playlists, and first page of albums as soon as your session is ready. You can browse the artists already loaded while the rest arrive. Open an artist to see their saved albums, or start an album or playlist at any track. The app preloads highlighted artists, albums, and playlists, then keeps their contents ready for the rest of the session. Playback uses the native Linux audio engine. The layout adapts to the terminal width and gives album covers more room in wide windows, including while you browse the tracks. Foot displays it as an image. Other terminals get a text preview that keeps the artwork’s proportions.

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

## Windows x86-64 preview

Download `OmarchyAppleMusic-windows-amd64` from a successful Windows build in
the repository's Actions tab. Extract the ZIP and keep the three executables
together. Open the folder in Windows Terminal and run
`.\omarchy-apple-music.exe`. The first sign-in opens your browser. Library
browsing and playback run in the terminal app, with a text preview for album art.

To build the Windows bundle on Linux, install the MinGW-w64 x86-64 C and C++
compilers and `unzip`, then run `./bin/build windows-amd64`. The bundle is
written to `build/windows-amd64/`.

## Keys

| Key | Action |
| --- | --- |
| ↑ / ↓ or j / k | Move through a list |
| Enter | Open a selection or play the selected track |
| / | Filter the current music list as you type |
| Space | Play or pause |
| n / p | Next or previous track |
| z | Shuffle the selected album or playlist |
| a | Add the selected track to the queue |
| q | Open the queue |
| x | Remove a queued track |
| J / K | Move a queued track down or up |
| [ / ] | Seek back or forward 10 seconds |
| - / Backspace / Esc / h | Go back |
| ? | Show help |
| Q / Ctrl+C | Quit |
