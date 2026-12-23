package streaming

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/breaker"
	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/usenet"
)

// A lookup asks every indexer and addon at once, and mustn't be as slow as
// the slowest of them.

// searchGrace is how long a lookup waits for stragglers once another source
// has answered with something.
var searchGrace = 5 * time.Second

const (
	// lateLimit is how many times running a source may miss the grace before
	// it isn't waited for at all.
	lateLimit = 5
	// stragglerTime bounds a search carried on after its lookup moved on. It's
	// longer than the clients' own timeouts, so a hung source is counted.
	stragglerTime = 45 * time.Second
	// lateFor is how long a straggler's results are kept for the next lookup.
	lateFor = time.Hour
)

// sourceJob is one source's part of a search.
type sourceJob struct {
	id, name string
	addon    bool
	run      func(ctx context.Context) ([]Release, error)
}

type lateResult struct {
	rels []Release
	at   time.Time
}

// stragglers remembers which sources are slow and what they sent late.
type stragglers struct {
	mu      sync.Mutex
	late    map[string]int
	results map[string]lateResult // source id and query
}

type answer struct {
	job  sourceJob
	rels []Release
	err  error
}

// gather runs the jobs and returns what came in while it was worth waiting.
// query tells searches apart, for keeping what arrives late.
func (s *Service) gather(ctx context.Context, query string, jobs []sourceJob) []answer {
	st := &s.stragglers
	began, wait := time.Now(), searchGrace
	ch := make(chan answer, len(jobs))
	var mu sync.Mutex // guards abandoned
	abandoned := false
	var out []answer
	waiting := map[string]bool{} // ids of jobs still running
	chronic := map[string]bool{}
	for _, j := range jobs {
		key := j.id + "|" + query
		st.mu.Lock()
		kept, ok := st.results[key]
		isLate := st.late[j.id] >= lateLimit
		st.mu.Unlock()
		if ok && time.Since(kept.at) < lateFor {
			out = append(out, answer{job: j, rels: kept.rels})
			continue
		}
		waiting[j.id], chronic[j.id] = true, isLate
		jctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stragglerTime)
		safe.Go("source search", func() {
			defer cancel()
			a := answer{job: j, err: errors.New(j.name + ": the search crashed")}
			defer func() {
				mu.Lock()
				defer mu.Unlock()
				st.mu.Lock()
				defer st.mu.Unlock()
				if st.late == nil {
					st.late, st.results = map[string]int{}, map[string]lateResult{}
				}
				if time.Since(began) > wait {
					st.late[j.id]++
				} else {
					delete(st.late, j.id)
				}
				if !abandoned {
					ch <- a
					return
				}
				for k, r := range st.results {
					if time.Since(r.at) >= lateFor {
						delete(st.results, k)
					}
				}
				if a.err == nil {
					st.results[key] = lateResult{a.rels, time.Now()}
				}
			}()
			a.rels, a.err = j.run(jctx)
		})
	}
	have := func() bool {
		for _, a := range out {
			if len(a.rels) > 0 {
				return true
			}
		}
		return false
	}
	onlyChronic := func() bool {
		for id := range waiting {
			if !chronic[id] {
				return false
			}
		}
		return true
	}
	grace := time.NewTimer(wait)
	defer grace.Stop()
	over := false
	for len(waiting) > 0 {
		if have() && (over || onlyChronic()) {
			break
		}
		select {
		case a := <-ch:
			delete(waiting, a.job.id)
			out = append(out, a)
			continue
		case <-grace.C:
			over = true
			continue
		case <-ctx.Done():
		}
		break
	}
	mu.Lock()
	abandoned = true
	mu.Unlock()
	// Any that answered just before we stopped listening.
	for {
		select {
		case a := <-ch:
			delete(waiting, a.job.id)
			out = append(out, a)
			continue
		default:
		}
		break
	}
	if len(waiting) > 0 {
		var names []string
		for _, j := range jobs {
			if waiting[j.id] {
				names = append(names, j.name)
			}
		}
		slog.Info("search not waiting for slow sources", "sources", strings.Join(names, ", "), "after", time.Since(began).Round(time.Millisecond))
	}
	return out
}

// usable keeps the jobs whose source may be asked: not paused, and not put
// aside. When that leaves nothing and a viewer is waiting, the ones put aside
// are asked after all.
func (s *Service) usable(ctx context.Context, jobs []sourceJob) []sourceJob {
	var ready, down []sourceJob
	for _, j := range jobs {
		switch {
		case s.health.isPaused(j.id):
		case s.health.breaker(j.id, j.name).Allow():
			ready = append(ready, j)
		default:
			down = append(down, j)
		}
	}
	if len(ready) == 0 && userWaiting(ctx) {
		return down
	}
	return ready
}

func (s *Service) indexerJobs(q usenet.Query) []sourceJob {
	var jobs []sourceJob
	for _, ix := range s.indexers() {
		id := SourceID(KindIndexer, ix.Name)
		jobs = append(jobs, sourceJob{id: id, name: ix.Name, run: func(ctx context.Context) ([]Release, error) {
			return s.searchOneIndexer(ctx, ix, q)
		}})
	}
	return jobs
}

func (s *Service) addonJobs(q usenet.Query) []sourceJob {
	kind, id := "movie", q.IMDB
	if q.Season > 0 || q.Episode > 0 {
		kind, id = "series", seriesID(q.IMDB, q.Season, q.Episode)
	}
	var jobs []sourceJob
	for _, a := range s.addons() {
		sid := SourceID(KindAddon, a.Name)
		jobs = append(jobs, sourceJob{id: sid, name: a.Name, addon: true, run: func(ctx context.Context) ([]Release, error) {
			began := time.Now()
			rows, err := searchAddon(ctx, a, kind, id)
			var cd *CooldownError
			if errors.As(err, &cd) && cd.Waiting {
				s.health.breaker(sid, a.Name).Cancel() // nothing was sent
			} else {
				s.report(ctx, sid, a.Name, addonFailure(err), began)
			}
			return rows, err
		}})
	}
	return jobs
}

// addonFailure says whether a search error is the addon's fault. A title it
// has nothing for is not.
func addonFailure(err error) *breaker.Failure {
	var st *addonStatus
	var cd *CooldownError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &cd):
		return &breaker.Failure{Message: "asked too often", RetryAfter: cd.RetryAfter}
	case errors.As(err, &st):
		switch {
		case st.status == 401 || st.status == 403:
			return &breaker.Failure{Message: st.msg, Auth: true}
		case st.status >= 500:
			return &breaker.Failure{Message: st.msg}
		}
		return nil
	}
	return &breaker.Failure{Message: redactURL(err).Error()}
}

// indexerFailure is addonFailure for an indexer.
func indexerFailure(err error) *breaker.Failure {
	var st *usenet.StatusError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &st):
		switch {
		case st.Limited():
			after := st.RetryAfter
			if after <= 0 {
				after = 15 * time.Minute
			}
			return &breaker.Failure{Message: st.Error(), RetryAfter: after}
		case st.BadKey():
			return &breaker.Failure{Message: st.Error(), Auth: true}
		case st.Broken():
			return &breaker.Failure{Message: st.Error()}
		}
		return nil
	}
	return &breaker.Failure{Message: redactURL(err).Error()}
}
