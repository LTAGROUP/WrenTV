package usenet

import (
	"context"
	"slices"
	"time"
)

// A post is usually on a news server whole or not at all, and one that lacks
// it can take half a second to say so for each article. So what each server
// answered is kept by post, and one that has had none of it is asked last.
// It is still asked: this changes the order, never what counts as missing.

const (
	// tallyFor is how long a post's answers are kept.
	tallyFor = 6 * time.Hour
	// tallyKept bounds how many posts are remembered.
	tallyKept = 2000
	// bodyMisses is how many articles a server must have lacked before
	// another is asked for the data first: backups can be paid for by the
	// gigabyte, and a good post can have a gap. Checks cost nothing, so
	// one is enough for those.
	bodyMisses = 3
)

type postKey struct{}

// forPost marks requests as being about one post, named by its first article.
func forPost(ctx context.Context, first string) context.Context {
	return context.WithValue(ctx, postKey{}, first)
}

// tally is what each server answered about one post.
type tally struct {
	at     time.Time
	had    map[*server]bool
	lacked map[*server]int
}

// answered notes that a server has an article of ctx's post, or lacks some.
func (p *Pool) answered(ctx context.Context, s *server, had bool, lacked int) {
	post, _ := ctx.Value(postKey{}).(string)
	if post == "" || len(p.servers) < 2 {
		return
	}
	p.tallyMu.Lock()
	defer p.tallyMu.Unlock()
	t := p.tallies[post]
	if t == nil || time.Since(t.at) > tallyFor {
		if p.tallies == nil || len(p.tallies) >= tallyKept {
			p.tallies = map[string]*tally{}
		}
		t = &tally{at: time.Now(), had: map[*server]bool{}, lacked: map[*server]int{}}
		p.tallies[post] = t
	}
	if had {
		t.had[s] = true
	}
	t.lacked[s] += lacked
}

// order is the servers in the order to ask about ctx's post: as the owner
// put them, but those that lacked at least misses of its articles and had
// none go last.
func (p *Pool) order(ctx context.Context, misses int) []*server {
	post, _ := ctx.Value(postKey{}).(string)
	if post == "" || len(p.servers) < 2 {
		return p.servers
	}
	p.tallyMu.Lock()
	defer p.tallyMu.Unlock()
	t := p.tallies[post]
	if t == nil || time.Since(t.at) > tallyFor {
		return p.servers
	}
	last := func(s *server) int {
		if !t.had[s] && t.lacked[s] >= misses {
			return 1
		}
		return 0
	}
	out := slices.Clone(p.servers)
	slices.SortStableFunc(out, func(a, b *server) int { return last(a) - last(b) })
	return out
}
