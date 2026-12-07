# Playback on Omarchy

OmarchyAppleMusic uses Vibez's native Linux player. GStreamer supplies audio to the Linux sound system, and Widevine handles protected Apple Music streams. The sign-in command opens Apple authorization once. Playback runs in a local process with a Widevine library and uses no browser window or browser process.

The playback build pins Vibez v2.3.7 by commit and verifies the release helper's SHA-256 checksum. The helper obtains a developer token from Vibez's service. Apple handles subscriber sign-in. The engine reuses an installed Widevine library or downloads the official standalone component when needed. This version streams AAC.

The browser authorization is stored in a private Needle configuration directory, normally `~/.config/needle`. The app keeps using this directory so your existing sign-in carries over.

To check full tracks, close the browser after signing in. Play a song longer than 30 seconds and wait for it to pass that mark. Skip to the next track, pause and resume with your media key, then start a saved playlist from a track in the middle.
