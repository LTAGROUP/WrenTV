package streaming

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// Every lookup records what it considered and why each release was or
// wasn't used, so "why this one?" has an answer.

// What became of a release.
const (
	outChosen   = "chosen"
	outKept     = "kept"
	outRejected = "rejected"
)

// maxCandidates bounds what one lookup stores.
const maxCandidates = 100

type historyKey struct{}

// lookupLog gathers one lookup's candidates.
type lookupLog struct {
	mu     sync.Mutex
	at     map[string]int // release digest -> index in list
	list   []db.Candidate
	winner string
}

func newLookupLog() *lookupLog { return &lookupLog{at: map[string]int{}} }

func logOf(ctx context.Context) *lookupLog {
	l, _ := ctx.Value(historyKey{}).(*lookupLog)
	return l
}

func sourceOf(r Release) string {
	switch {
	case r.Indexer != "":
		return r.Indexer
	case r.Addon != "":
		return r.Addon
	}
	return "torrent"
}

// note records what became of a release. A later word replaces an earlier
// one, except that a chosen release stays chosen.
func (l *lookupLog) note(r Release, outcome, reason string, score int) {
	if l == nil {
		return
	}
	key := ReleaseDigest(r)
	l.mu.Lock()
	defer l.mu.Unlock()
	c := db.Candidate{Key: key, Name: r.Name, Source: sourceOf(r), Size: r.Size, Quality: releaseQuality(r.Text), Score: score,
		Outcome: outcome, Reason: reason}
	i, ok := l.at[key]
	if !ok {
		l.at[key] = len(l.list)
		l.list = append(l.list, c)
		return
	}
	old := &l.list[i]
	if old.Outcome == outChosen {
		return
	}
	if score == 0 {
		c.Score = old.Score
	}
	*old = c
}

// why records that a release was turned down while being looked over.
func why(ctx context.Context, r Release, reason string) {
	logOf(ctx).note(r, outRejected, reason, 0)
}

// candidates are the chosen releases, then those kept, then the rejected.
func (l *lookupLog) candidates() []db.Candidate {
	l.mu.Lock()
	defer l.mu.Unlock()
	order := map[string]int{outChosen: 0, outKept: 1, outRejected: 2}
	out := slices.Clone(l.list)
	slices.SortStableFunc(out, func(a, b db.Candidate) int { return order[a.Outcome] - order[b.Outcome] })
	return out[:min(len(out), maxCandidates)]
}

// saveHistory stores a finished lookup.
func (s *Service) saveHistory(it *db.Item, urgent bool, began time.Time, found int, err error, l *lookupLog) {
	title := it.Title
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if it.Kind == "episode" {
		if show, serr := s.DB.GetItem(ctx, it.ShowID); serr == nil {
			title = episodeTitle(show.Title, it.SeasonNumber, it.EpisodeNumber)
		}
	}
	trigger := PurposeBackground
	if urgent {
		trigger = PurposePlay
	}
	l.mu.Lock()
	winner := l.winner
	l.mu.Unlock()
	if _, herr := s.DB.AddLookup(ctx, db.LookupRecord{At: db.Now(), ItemID: it.ID, Title: title, Trigger: trigger,
		MS: time.Since(began).Milliseconds(), Found: found, Winner: winner, Error: errString(err), Candidates: l.candidates()}); herr != nil {
		slog.Debug("lookup history", "err", herr)
	}
}

func episodeTitle(show string, season, episode int) string {
	return fmt.Sprintf("%s · S%02dE%02d", show, season, episode)
}
