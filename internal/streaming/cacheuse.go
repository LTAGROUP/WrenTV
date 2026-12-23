package streaming

import (
	"context"
	"path/filepath"

	"github.com/LTAGROUP/wrentv/internal/usenet"
)

// What the console's Cache page needs to show and empty.

// ArticleDir is where Usenet articles are kept on disk.
func (s *Service) ArticleDir() string { return filepath.Join(s.Cfg.DataDir, "cache", "articles") }

// ArticleMemory is what the Usenet article cache holds in memory now.
func (s *Service) ArticleMemory() int64 {
	s.usenet.mu.Lock()
	c := s.usenet.cache
	s.usenet.mu.Unlock()
	return c.MemBytes()
}

// ClearArticles empties the article cache, in memory and on disk.
func (s *Service) ClearArticles() (freed int64, n int) {
	s.usenet.mu.Lock()
	c := s.usenet.cache
	s.usenet.mu.Unlock()
	// The files are counted first: Clear removes them without saying.
	freed, n = usenet.RemoveArticles(s.ArticleDir())
	c.Clear()
	return freed, n
}

// ClearNZBs removes every NZB no saved stream plays from.
func (s *Service) ClearNZBs(ctx context.Context) (freed int64, n int, err error) {
	return s.pruneNZBs(ctx, 0)
}
