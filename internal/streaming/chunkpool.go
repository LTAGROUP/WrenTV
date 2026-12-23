package streaming

import (
	"context"
	"fmt"
	"net/http"
	"sync"
)

// One memory budget covers every stream's chunk cache, and viewers of the
// same file share one.

const (
	// chunkBudget is what all chunk caches together aim to keep.
	chunkBudget = 256 << 20
	// chunkFloor is what each file being played may always keep.
	chunkFloor = 32 << 20
)

// chunkPool is the caches now open. Its zero value is ready.
type chunkPool struct {
	mu    sync.Mutex
	files map[string]*sharedChunks
}

// sharedChunks is one file's cache and the streams reading through it.
type sharedChunks struct {
	cache   *chunkCache
	cancel  context.CancelFunc
	members []*debridSource
}

func chunkKey(s *debridSource) string {
	if s.streamID == "" {
		return fmt.Sprintf("%p", s)
	}
	return fmt.Sprintf("%s|%d", s.streamID, s.served)
}

// chunksFor joins s to its file's cache. s.mu is held, and ctx ends when s
// closes (the cache itself lasts as long as any reader of the file).
func (s *Service) chunksFor(_ context.Context, src *debridSource) *chunkCache {
	p := &s.chunkPool
	p.mu.Lock()
	defer p.mu.Unlock()
	key := chunkKey(src)
	f := p.files[key]
	if f == nil {
		if p.files == nil {
			p.files = map[string]*sharedChunks{}
		}
		ctx, cancel := context.WithCancel(context.Background())
		f = &sharedChunks{cancel: cancel}
		f.cache = newChunkCache(ctx, src.served, src.t, func(ctx context.Context, rng string) (*http.Response, error) {
			return p.reader(f).openResuming(ctx, http.MethodGet, rng)
		})
		p.files[key] = f
	}
	f.members = append(f.members, src)
	p.share()
	return f.cache
}

// reader is the stream whose link a shared cache fetches with: the newest,
// whose link is the freshest.
func (p *chunkPool) reader(f *sharedChunks) *debridSource {
	p.mu.Lock()
	defer p.mu.Unlock()
	return f.members[len(f.members)-1]
}

// leave takes a closing stream out, dropping the cache with its last reader.
func (p *chunkPool) leave(src *debridSource) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for key, f := range p.files {
		for i, m := range f.members {
			if m != src {
				continue
			}
			// The last one stays listed until the cache is cancelled, so a
			// fetch just starting still has someone to ask through.
			if len(f.members) == 1 {
				f.cancel()
				delete(p.files, key)
			} else {
				f.members = append(f.members[:i:i], f.members[i+1:]...)
			}
			p.share()
			return
		}
	}
}

// share splits the budget between the open files. p.mu is held.
func (p *chunkPool) share() {
	if len(p.files) == 0 {
		return
	}
	each := max(int64(chunkFloor), int64(chunkBudget)/int64(len(p.files)))
	n := int(min(each/chunkSize, chunksKept))
	for _, f := range p.files {
		f.cache.limit(n)
	}
}
