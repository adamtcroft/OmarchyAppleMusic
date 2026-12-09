package main

import (
	"github.com/simone-vibes/vibez/internal/player/browserless"
	"github.com/simone-vibes/vibez/internal/player/mpris"
)

//////////////////////////////////////////////////////////////////////////////
// Linux desktop media controls
//
// Publish playback to the Linux desktop over MPRIS so media keys can control
// the same player as the terminal. Playback works without a desktop session.
//////////////////////////////////////////////////////////////////////////////

func openDesktopMedia(player *browserless.Player) desktopMedia {
	server, err := mpris.NewServer(player)
	if err != nil {
		return nil
	}
	return server
}
