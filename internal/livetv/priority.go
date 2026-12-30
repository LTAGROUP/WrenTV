package livetv

import (
	"cmp"
	"maps"
	"slices"
	"time"
)

// Some accounts are promised a number of channels at once. Anyone may use a
// connection a promise isn't using, and loses it when it's wanted: a priority
// viewer never waits for, or is stopped for, somebody else. That holds as long
// as no more is promised than the provider allows, which the settings check.

// Bumped is what a viewer is told when a priority viewer took their
// connection. The apps show a reason that starts with "The server owner".
const Bumped = "The server owner gave someone else priority on live TV, and every connection is in use. Try again when one is free."

const (
	// How long the player of a channel that was taken is told why, instead of
	// trying to get it back at the cost of the viewer's other screens.
	bumpedFor = time.Minute
	// How long a player that doesn't name its device gets to close the channel
	// it's leaving, before anyone else is disconnected for the new one.
	flipGrace = 500 * time.Millisecond
	// How long to wait for the provider connections being given up to close.
	hangUpWait = 2 * time.Second
)

// errBumped is ErrBusy, for a viewer whose connection was just taken.
type errBumped struct{}

func (errBumped) Error() string { return Bumped }
func (errBumped) Unwrap() error { return ErrBusy }

// Viewer is who wants a channel, and on what.
type Viewer struct {
	UserID string
	// Account is whose priority counts: a profile's is its account's. Empty
	// means the user's own.
	Account string
	// Device is the player's own id, when it sends one. Client describes the
	// player and where it is, for those that don't.
	Device, Client string
	// Preview is the guide's muted picture: it takes nobody's connection and
	// is the first to give its own up.
	Preview bool
}

func (v Viewer) account() string { return cmp.Or(v.Account, v.UserID) }

type bump struct {
	userID, channelID string
	at                time.Time
}

// channelsOf counts who is on each channel: what the providers see.
func channelsOf(all map[string]*Session) map[string][]*Session {
	out := map[string][]*Session{}
	for _, x := range all {
		out[x.ChannelID] = append(out[x.ChannelID], x)
	}
	return out
}

// promised works out which channels may not be stopped for anyone, and how
// many each account has of them: the ones it has had longest, up to its number.
func promised(all map[string]*Session, priority map[string]int) (channels map[string]bool, used map[string]int) {
	since := map[string]map[string]time.Time{} // account, channel
	for _, x := range all {
		acct := x.viewer.account()
		if x.viewer.Preview || priority[acct] <= 0 {
			continue
		}
		if since[acct] == nil {
			since[acct] = map[string]time.Time{}
		}
		if t, ok := since[acct][x.ChannelID]; !ok || x.Started.Before(t) {
			since[acct][x.ChannelID] = x.Started
		}
	}
	channels, used = map[string]bool{}, map[string]int{}
	for acct, m := range since {
		ids := slices.SortedFunc(maps.Keys(m), func(a, b string) int { return cmp.Or(m[a].Compare(m[b]), cmp.Compare(a, b)) })
		ids = ids[:min(len(ids), priority[acct])]
		used[acct] = len(ids)
		for _, id := range ids {
			channels[id] = true
		}
	}
	return channels, used
}

// leastMissed picks the channel to stop for a priority viewer: one that's only
// a preview, else the one with fewest watching, else the last one opened.
// "" when every channel is promised.
func leastMissed(all map[string]*Session, keep map[string]bool) string {
	best, bestWatching, bestStart := "", 0, time.Time{}
	for id, xs := range channelsOf(all) {
		if keep[id] {
			continue
		}
		watching, start := 0, xs[0].Started
		for _, x := range xs {
			if !x.viewer.Preview {
				watching++
			}
			if x.Started.Before(start) {
				start = x.Started
			}
		}
		if best == "" || cmp.Or(cmp.Compare(watching, bestWatching), bestStart.Compare(start), cmp.Compare(id, best)) < 0 {
			best, bestWatching, bestStart = id, watching, start
		}
	}
	return best
}

// roomLocked works out which sessions have to stop for v to watch a channel.
// Not ok means there is no room, and nothing should be stopped.
func (ss *sessions) roomLocked(v Viewer, channelID string, limit int, priority map[string]int) (stop []*Session, ok bool) {
	left := maps.Clone(ss.byID)
	fits := func() bool {
		chans := channelsOf(left)
		return limit <= 0 || len(chans[channelID]) > 0 || len(chans) < limit
	}
	take := func(x *Session) {
		delete(left, x.ID)
		stop = append(stop, x)
	}
	// takeOldest stops those that match, one at a time, until there's room.
	takeOldest := func(match func(*Session) bool) {
		var xs []*Session
		for _, x := range left {
			if match(x) {
				xs = append(xs, x)
			}
		}
		slices.SortFunc(xs, func(a, b *Session) int {
			if a.viewer.Preview != b.viewer.Preview {
				if a.viewer.Preview {
					return -1
				}
				return 1
			}
			return cmp.Or(cmp.Compare(a.last.Load(), b.last.Load()), a.Started.Compare(b.Started))
		})
		for _, x := range xs {
			if fits() {
				return
			}
			take(x)
		}
	}

	// The same screen changing channel gives up the one it's leaving.
	if v.Device != "" {
		takeOldest(func(x *Session) bool { return x.viewer.Device == v.Device && x.viewer.account() == v.account() })
	}
	// A priority stream takes a connection nobody was promised.
	if !v.Preview {
		keep, used := promised(left, priority)
		for !fits() && used[v.account()] < priority[v.account()] {
			id := leastMissed(left, keep)
			if id == "" {
				break
			}
			for _, x := range channelsOf(left)[id] {
				take(x)
			}
		}
	}
	// Otherwise the viewer's own other screens make room, though not one with
	// priority. That needs both to say which device they are: a player that
	// doesn't is most likely changing channel. The guide's picture isn't worth
	// stopping another screen for, and neither is a channel that was just
	// taken: two screens would take it from each other in turn.
	if !fits() && !(v.Preview && v.Device != "") && !ss.bumpedLocked(v.UserID, channelID) {
		keep, _ := promised(left, priority)
		takeOldest(func(x *Session) bool {
			return x.UserID == v.UserID && !(keep[x.ChannelID] && v.Device != "" && x.viewer.Device != "")
		})
	}
	if !fits() {
		return nil, false
	}
	return stop, true
}

// leavingLocked says whether a player that doesn't name its device has a
// channel open that it may be about to close.
func (ss *sessions) leavingLocked(v Viewer) bool {
	if v.Device != "" {
		return false
	}
	for _, x := range ss.byID {
		if x.viewer.Device == "" && x.viewer.Client == v.Client && x.viewer.account() == v.account() {
			return true
		}
	}
	return false
}

// claim makes room for v and takes the place at once, so nobody else gets it
// while the channel is being looked up.
func (s *Service) claim(v Viewer, hold *Session) (kind string, err error) {
	ss := &s.sessions
	ss.mu.Lock()
	if ss.byID == nil {
		ss.byID = map[string]*Session{}
		ss.kinds = map[string]string{}
	}
	var stop []*Session
	for deadline := time.Now().Add(flipGrace); ; {
		lc := s.cfg.Snapshot().LiveTV
		var ok bool
		stop, ok = ss.roomLocked(v, hold.ChannelID, lc.MaxStreams, lc.Priority)
		if (!ok || len(stop) > 0) && ss.leavingLocked(v) && time.Now().Before(deadline) {
			ss.mu.Unlock()
			time.Sleep(flipGrace / 20)
			ss.mu.Lock()
			continue
		}
		if !ok {
			defer ss.mu.Unlock()
			if ss.bumpedLocked(v.UserID, hold.ChannelID) {
				return "", errBumped{}
			}
			return "", busy(lc.MaxStreams)
		}
		break
	}
	for _, x := range stop {
		if x.viewer.account() != v.account() {
			ss.bumpLocked(x)
		}
		ss.stopLocked(x.ID)
	}
	closing := s.hangUpLocked(stop)
	ss.byID[hold.ID] = hold
	kind = ss.kinds[hold.ChannelID]
	ss.mu.Unlock()

	// A provider counts a connection until it's closed, and would refuse or
	// cut one if the new channel opened first.
	timeout := time.NewTimer(hangUpWait)
	defer timeout.Stop()
	for _, gone := range closing {
		select {
		case <-gone:
		case <-timeout.C:
			return kind, nil
		}
	}
	return kind, nil
}

// hangUpLocked closes the provider connections of stopped sessions that nobody
// else is on, and returns what closes when each is gone.
func (s *Service) hangUpLocked(stopped []*Session) (gone []chan struct{}) {
	still := channelsOf(s.sessions.byID)
	s.feeds.mu.Lock()
	defer s.feeds.mu.Unlock()
	for _, x := range stopped {
		if f := s.feeds.m[x.ChannelID]; f != nil && len(still[x.ChannelID]) == 0 {
			gone = append(gone, f.gone)
			f.closeLocked()
		}
	}
	return gone
}

func (ss *sessions) bumpLocked(x *Session) {
	if ss.bumps == nil {
		ss.bumps = map[string]bump{}
	}
	for id, b := range ss.bumps {
		if time.Since(b.at) > time.Hour {
			delete(ss.bumps, id)
		}
	}
	ss.bumps[x.ID] = bump{x.UserID, x.ChannelID, time.Now()}
}

func (ss *sessions) bumpedLocked(userID, channelID string) bool {
	for _, b := range ss.bumps {
		if b.userID == userID && b.channelID == channelID && time.Since(b.at) < bumpedFor {
			return true
		}
	}
	return false
}

// WasBumped says whether a session ended because a priority viewer needed its
// connection.
func (s *Service) WasBumped(id string) bool {
	ss := &s.sessions
	ss.mu.Lock()
	defer ss.mu.Unlock()
	_, ok := ss.bumps[id]
	return ok
}
