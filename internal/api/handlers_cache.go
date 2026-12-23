package api

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/diskspace"
)

// The console's Cache page: what takes up disk and memory, and emptying it.

// cacheFor is how long measured sizes are reused: measuring walks folders
// that can hold very many files.
const cacheFor = time.Minute

type cacheItem struct {
	ID    string `json:"id"`
	Bytes int64  `json:"bytes"`
	Files int    `json:"files"`
	// Memory is what it holds in memory, on top of the disk.
	Memory int64 `json:"memoryBytes,omitempty"`
	// Limit is the size it's kept under; 0 when it has none.
	Limit     int64 `json:"limitBytes"`
	Clearable bool  `json:"clearable"`
}

type cacheSizes struct {
	at    time.Time
	items []cacheItem
}

func dirSize(dir string) (bytes int64, files int) {
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				bytes, files = bytes+info.Size(), files+1
			}
		}
		return nil
	})
	return bytes, files
}

func gb(v, def float64) int64 {
	if v <= 0 {
		v = def
	}
	return int64(v * (1 << 30))
}

func (s *Server) dataPath(parts ...string) string {
	return filepath.Join(append([]string{s.Cfg.DataDir}, parts...)...)
}

// measureCaches walks the folders. The order is the order they're shown in.
func (s *Server) measureCaches(ctx context.Context) []cacheItem {
	c := s.Cfg.Snapshot()
	folder := func(id, dir string, limit int64, clearable bool) cacheItem {
		b, n := dirSize(dir)
		return cacheItem{ID: id, Bytes: b, Files: n, Limit: limit, Clearable: clearable}
	}
	var diskArticles int64
	if c.Streaming.UsenetDiskCacheGB > 0 {
		diskArticles = gb(c.Streaming.UsenetDiskCacheGB, 0)
	}
	out := []cacheItem{
		folder("images", s.dataPath("images"), gb(s.imageCapGB(), 20), s.Images != nil),
		folder("thumbs", s.dataPath("cache", "thumbs"), gb(s.thumbCapGB(), 5), s.Thumbs != nil),
		folder("nzb", s.dataPath("cache", "nzb"), gb(c.Storage.NZBMaxGB, 2), s.Streaming != nil),
		folder("articles", s.dataPath("cache", "articles"), diskArticles, s.Streaming != nil),
	}
	if s.Streams != nil {
		_, b, n := s.Streams.Scratch()
		out = append(out, cacheItem{ID: "transcode", Bytes: b, Files: n, Clearable: true})
	}
	rows, size, err := s.DB.LookupSize(ctx)
	if err == nil {
		out = append(out, cacheItem{ID: "lookups", Bytes: size, Files: rows, Clearable: true})
	}
	database := cacheItem{ID: "database"}
	for _, name := range []string{"wrentv.db", "wrentv.db-wal", "wrentv.db-shm"} {
		if st, err := os.Stat(s.dataPath(name)); err == nil {
			database.Bytes, database.Files = database.Bytes+st.Size(), database.Files+1
		}
	}
	backups := c.Backup.Dir
	if backups == "" {
		backups = s.dataPath("backups")
	}
	return append(out, database,
		folder("themes", s.dataPath("cache", "themes"), 0, true),
		folder("livetv", s.dataPath("cache", "livetv"), 0, false),
		folder("subtitles", s.dataPath("subtitles"), 0, false),
		folder("backups", backups, 0, false))
}

func (s *Server) handleCache(w http.ResponseWriter, r *http.Request) {
	con := &s.Console
	con.cacheMu.Lock()
	if con.cache.items == nil || time.Since(con.cache.at) > cacheFor {
		con.cache = cacheSizes{time.Now(), s.measureCaches(r.Context())}
	}
	measured := con.cache
	con.cacheMu.Unlock()

	// Memory and free space cost nothing to ask, so they're always current.
	items := append([]cacheItem{}, measured.items...)
	for i := range items {
		if items[i].ID == "articles" && s.Streaming != nil {
			items[i].Memory = s.Streaming.ArticleMemory()
		}
	}
	disk := func(path string) map[string]int64 {
		free, total, ok := diskspace.Free(path)
		if !ok {
			return nil
		}
		return map[string]int64{"free": free, "total": total, "floor": diskspace.Floor(s.Cfg.Snapshot().Storage, total)}
	}
	out := map[string]any{"measuredAt": measured.at.Unix(), "items": items, "disk": disk(s.Cfg.DataDir)}
	if s.Streams != nil {
		if dir, _, _ := s.Streams.Scratch(); dir != "" {
			out["scratchDisk"] = disk(dir)
		}
	}
	if s.Sys != nil {
		info := s.Sys.Info()
		if x, ok := s.Sys.Latest(); ok {
			total := info.MemTotal
			if info.MemLimit > 0 {
				total = info.MemLimit
			}
			out["memory"] = map[string]uint64{"process": x.ProcMem, "total": total}
		}
	}
	writeJSON(w, 200, out)
}

// handleClearCache empties one cache. Everything emptied here is fetched or
// made again when it's next wanted.
func (s *Server) handleClearCache(w http.ResponseWriter, r *http.Request) {
	var freed int64
	var n int
	var err error
	kind := chi.URLParam(r, "kind")
	switch {
	case kind == "images" && s.Images != nil:
		_, n = dirSize(s.dataPath("images"))
		freed = s.Images.Trim(1)
	case kind == "thumbs" && s.Thumbs != nil:
		_, before := dirSize(s.dataPath("cache", "thumbs"))
		freed = s.Thumbs.Trim(0)
		_, after := dirSize(s.dataPath("cache", "thumbs"))
		n = max(before-after, 0)
	case kind == "nzb" && s.Streaming != nil:
		freed, n, err = s.Streaming.ClearNZBs(r.Context())
	case kind == "articles" && s.Streaming != nil:
		freed, n = s.Streaming.ClearArticles()
	case kind == "transcode" && s.Streams != nil:
		freed, n = s.Streams.ClearScratch()
	case kind == "lookups":
		_, freed, err = s.DB.LookupSize(r.Context())
		if err == nil {
			var rows int64
			rows, err = s.DB.ClearLookups(r.Context())
			n = int(rows)
		}
	case kind == "themes":
		dir := s.dataPath("cache", "themes")
		freed, n = dirSize(dir)
		err = os.RemoveAll(dir)
	default:
		writeErr(w, 404, "there's nothing by that name to clear")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.Console.cacheMu.Lock()
	s.Console.cache = cacheSizes{}
	s.Console.cacheMu.Unlock()
	writeJSON(w, 200, map[string]any{"freed": freed, "removed": n})
}
