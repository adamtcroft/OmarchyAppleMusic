package browserless

import (
	"fmt"
	"math/rand/v2"
	"slices"

	"github.com/simone-vibes/vibez/internal/player"
	"github.com/simone-vibes/vibez/internal/provider"
)

//////////////////////////////////////////////////////////////////////////////
// Album and playlist playback
//
// Keep the chosen starting track and its metadata when replacing a queue.
//////////////////////////////////////////////////////////////////////////////

func (p *Player) NeedlePlayCollection(tracks []provider.Track, index int, shuffle bool) error {
	if index < 0 || index >= len(tracks) {
		return fmt.Errorf("choose a track in the collection")
	}
	tracks = slices.Clone(tracks)
	if shuffle {
		rand.Shuffle(len(tracks), func(i, j int) { tracks[i], tracks[j] = tracks[j], tracks[i] })
		index = 0
	}
	p.mu.Lock()
	p.queue = tracks
	p.idx = index
	p.state.ShuffleMode = false
	track := p.queue[index]
	p.mu.Unlock()
	p.playTrack(track)
	return nil
}

func (p *Player) NeedleAppend(tracks []provider.Track) {
	if len(tracks) == 0 {
		return
	}
	p.mu.Lock()
	shouldPlay := len(p.queue) == 0 || (p.ended && !p.state.Playing && !p.state.Loading)
	if shouldPlay {
		p.idx = len(p.queue)
	}
	p.queue = append(p.queue, tracks...)
	p.mu.Unlock()
	if shouldPlay {
		p.playTrack(tracks[0])
		return
	}
	p.scheduleNextPrefetch()
}

func (p *Player) NeedleSnapshot() (player.State, []provider.Track, int) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	index := p.idx
	if len(p.queue) == 0 {
		index = -1
	}
	return p.state, slices.Clone(p.queue), index
}
