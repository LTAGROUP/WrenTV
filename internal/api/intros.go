package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// A streamed episode often has no chapter for its intro while another stream
// of it does, and streams of the same length are the same cut. Those are
// believed over community times: on one server's library these were within
// five seconds of the chapters for only four episodes in five.

const (
	// sameCut is how far apart in seconds two streams' lengths may be for a
	// time in one to hold in the other.
	sameCut = 1.0
	// sameSpot is how far apart two streams' times for one part may be and
	// still agree.
	sameSpot = 5.0
)

// siblingMarkers are the parts that an item's other streams have chapters
// for, where they agree.
func siblingMarkers(files []*db.MediaFile, fileID string, duration float64) media.Markers {
	var recaps, intros, credits []media.Range
	add := func(to *[]media.Range, r *media.Range) {
		if r != nil {
			*to = append(*to, *r)
		}
	}
	for _, f := range files {
		if f.ID == fileID || f.Probe == "" {
			continue
		}
		var info media.Info
		if json.Unmarshal([]byte(f.Probe), &info) != nil || duration <= 0 || math.Abs(info.Duration-duration) > sameCut {
			continue
		}
		m := media.MarkersFromChapters(info.Chapters, info.Duration)
		add(&recaps, m.Recap)
		add(&intros, m.Intro)
		add(&credits, m.Credits)
	}
	return media.Markers{Recap: agreedRange(recaps), Intro: agreedRange(intros), Credits: agreedRange(credits)}
}

// agreedRange is the range most of them give, or nil when as many give
// another: then none of them is to be believed.
func agreedRange(rs []media.Range) *media.Range {
	near := func(a, b media.Range) bool {
		return math.Abs(a.Start-b.Start) <= sameSpot && math.Abs(a.End-b.End) <= sameSpot
	}
	var best *media.Range
	most, tied := 0, false
	for i, r := range rs {
		n := 0
		for _, x := range rs {
			if near(r, x) {
				n++
			}
		}
		switch {
		case n > most:
			best, most, tied = &rs[i], n, false
		case n == most && !near(r, *best):
			tied = true
		}
	}
	if tied {
		return nil
	}
	return best
}

// othersAgain is how long after reading an item's other streams they may be
// read again: those that couldn't be are seldom better at once.
const othersAgain = 10 * time.Minute

// othersRead holds the items whose other streams are being read for their
// chapters, or were lately.
var othersRead = struct {
	sync.Mutex
	m map[string]*measurement
}{m: map[string]*measurement{}}

// readOthers starts reading the chapters of an item's other streams, for a
// play that began before that was done. Players get what it finds from
// handleVersions.
func (s *Server) readOthers(it *db.Item, files []*db.MediaFile) {
	unread := false
	for _, f := range files {
		unread = unread || f.StreamID != "" && f.Probe == ""
	}
	if !unread || s.Streaming == nil || warms.busy(it.ID) {
		return // all known, or the title's page is having them read
	}
	othersRead.Lock()
	defer othersRead.Unlock()
	if m := othersRead.m[it.ID]; m != nil && (m.busy || time.Since(m.ended) < othersAgain) {
		return
	}
	for id, m := range othersRead.m {
		if !m.busy && time.Since(m.ended) > othersAgain {
			delete(othersRead.m, id)
		}
	}
	m := &measurement{busy: true}
	othersRead.m[it.ID] = m
	safe.Go("read other streams", func() {
		defer func() {
			othersRead.Lock()
			m.busy, m.ended = false, time.Now()
			othersRead.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		s.probeStreams(ctx, files)
		slog.Debug("read other streams", "item", it.ID)
	})
}

// readingOthers reports whether that's going on.
func readingOthers(itemID string) bool {
	if warms.busy(itemID) {
		return true
	}
	othersRead.Lock()
	defer othersRead.Unlock()
	m := othersRead.m[itemID]
	return m != nil && m.busy
}

// playingMarkers are the skippable parts of each file of an item the viewer
// is playing, which may be known better than when it started.
func (s *Server) playingMarkers(ctx context.Context, userID string, it *db.Item) map[string]media.Markers {
	out := map[string]media.Markers{}
	if s.Streams == nil {
		return out
	}
	for _, x := range s.Streams.List() {
		if x.UserID != userID || x.ItemID != it.ID {
			continue
		}
		id, info := currentFile(x), x.Original()
		if _, done := out[id]; done || info == nil {
			continue
		}
		f, err := s.DB.GetFile(ctx, id)
		if err != nil {
			continue
		}
		if m := s.markersFor(ctx, it, f, info); !m.Empty() {
			out[id] = m
		}
	}
	return out
}
