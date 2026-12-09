package main

import (
	"github.com/simone-vibes/vibez/internal/player/browserless"
	"github.com/simone-vibes/vibez/internal/player/smtc"
)

//////////////////////////////////////////////////////////////////////////////
// Windows desktop media controls
//
// Publish playback to Windows System Media Transport Controls so media keys
// and the system's playback widget can control the terminal player's queue.
//////////////////////////////////////////////////////////////////////////////

func openDesktopMedia(player *browserless.Player) desktopMedia {
	server, err := smtc.NewServer(player, func(string) {})
	if err != nil {
		return nil
	}
	return server
}
