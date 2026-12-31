package streaming

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/library"
	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/usenet"
)

// Server downloads save a stream as a real file in a library (download
// mode, or an admin's "Download to server"). The scanner then picks the file
// up and it replaces the stream.

type runningDownload struct {
	cancel context.CancelFunc
	// dropped is set when it was canceled by hand, not by the server stopping.
	dropped atomic.Bool
	// bytes is how much of the file is written, from its start.
	bytes atomic.Int64

	mu     sync.Mutex
	stream string // what's being downloaded, and to where
	path   string
	// lost are the articles written as zeros, and gaps where those are.
	lost []usenet.Article
	gaps [][2]int64
}

// lose notes an article that's gone; false when it was known.
func (r *runningDownload) lose(lay *usenet.Layout, a usenet.Article) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if slices.Contains(r.lost, a) {
		return false
	}
	r.lost = append(r.lost, a)
	r.gaps = append(r.gaps, lay.Ranges(a)...)
	return true
}

func (r *runningDownload) missing() []usenet.Article {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.lost)
}

// good is how many bytes can be read from off on.
func (r *runningDownload) good(off int64) int64 {
	end := r.bytes.Load()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, g := range r.gaps {
		if g[1] > off {
			end = min(end, g[0])
		}
	}
	return max(end-off, 0)
}

// copyTo writes what's downloaded of n bytes from off to w.
func (r *runningDownload) copyTo(ctx context.Context, w io.Writer, off, n int64) (int64, error) {
	r.mu.Lock()
	path := r.path
	r.mu.Unlock()
	if path == "" || r.good(off) == 0 {
		return 0, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, nil // finished and renamed: the network has it still
	}
	defer f.Close()
	var done int64
	for done < n && ctx.Err() == nil {
		c := min(n-done, r.good(off+done), 4<<20)
		if c == 0 {
			break
		}
		m, err := io.Copy(w, io.NewSectionReader(f, off+done, c))
		done += m
		if err != nil {
			return done, err
		}
		if m < c {
			break
		}
	}
	return done, ctx.Err()
}

// downloading is the download under way of a stream that's being watched, so
// what it has needn't be fetched twice; nil when there's none.
func (s *Service) downloading(stream string) *runningDownload {
	// An open file can't be renamed on Windows, which would fail the download.
	if runtime.GOOS == "windows" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.dlRunning {
		r.mu.Lock()
		same := r.stream == stream && r.path != ""
		r.mu.Unlock()
		if same {
			return r
		}
	}
	return nil
}

// watched reports whether a stream is open for someone.
func (s *Service) watched(stream string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range s.sources {
		switch src := h.(type) {
		case *usenetSource:
			if src.st.ID == stream {
				return true
			}
		case *debridSource:
			if src.streamID == stream {
				return true
			}
		}
	}
	return false
}

// DownloadLibrary is the real library a streamed item downloads into.
func (s *Service) DownloadLibrary(ctx context.Context, kind string) (*db.Library, error) {
	id := s.cfg().MovieLibrary
	if kind == "episode" {
		id = s.cfg().ShowLibrary
	}
	if id == "" {
		return nil, errors.New("choose a library for downloads in Settings → Streaming")
	}
	lib, err := s.DB.GetLibrary(ctx, id)
	if err != nil || lib.Source != "files" || len(lib.Paths) == 0 {
		return nil, errors.New("the download library is missing or has no folder")
	}
	return lib, nil
}

// QueueDownload queues a streamed movie or episode for download.
func (s *Service) QueueDownload(ctx context.Context, it *db.Item, by string) (*db.Download, error) {
	if it.Kind != "movie" && it.Kind != "episode" {
		return nil, errors.New("only movies and episodes can be downloaded")
	}
	if _, err := s.DownloadLibrary(ctx, it.Kind); err != nil {
		return nil, err
	}
	if dl, err := s.DB.ActiveDownloadFor(ctx, it.ID); err == nil {
		return dl, nil
	}
	if _, err := s.DB.FileEquivalent(ctx, it); err == nil {
		return nil, errors.New("this title is already in a library")
	}
	st, err := s.pickDownloadStream(ctx, it)
	if err != nil {
		return nil, err
	}
	title := it.Title
	if it.Kind == "episode" {
		if show, err := s.DB.GetItem(ctx, it.ShowID); err == nil {
			title = fmt.Sprintf("%s · S%02dE%02d", show.Title, it.SeasonNumber, it.EpisodeNumber)
		}
	}
	dl := &db.Download{ItemID: it.ID, StreamID: st.ID, Title: title, Quality: st.Quality, Status: "queued", Total: st.Size, RequestedBy: by}
	if err := s.DB.InsertDownload(ctx, dl); err != nil {
		return nil, err
	}
	s.kickDownloads()
	s.Hub.Publish(library.Event{Type: "download.updated", ItemID: it.ID})
	return dl, nil
}

// pickDownloadStream prefers the configured quality, else the best stored.
// Of several alike, the one someone is watching is fetched only once.
func (s *Service) pickDownloadStream(ctx context.Context, it *db.Item) (*db.Stream, error) {
	sts, err := s.Fit(ctx, it)
	if err != nil || len(sts) == 0 {
		return nil, ErrNoStreams
	}
	want := s.cfg().DownloadQuality
	best := sts[0]
	for _, st := range sts {
		if st.Quality == want && s.watched(st.ID) {
			return st, nil
		}
	}
	for _, st := range sts {
		if st.Quality == want {
			return st, nil
		}
		if HeightOf(st.Quality) > HeightOf(best.Quality) {
			best = st
		}
	}
	return best, nil
}

// CancelDownload stops a download and removes its partial file.
func (s *Service) CancelDownload(ctx context.Context, id string) error {
	dl, err := s.DB.GetDownload(ctx, id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	run := s.dlRunning[id]
	s.mu.Unlock()
	if run != nil {
		run.dropped.Store(true)
		run.cancel()
	} else if dl.Path != "" && dl.Status != "done" {
		removePartial(dl.Path)
	}
	switch dl.Status {
	case "queued", "downloading", "failed":
		dl.Status = "canceled"
		_ = s.DB.UpdateDownload(ctx, dl)
	default:
		return s.DB.DeleteDownload(ctx, id) // clears finished entries from the list
	}
	return nil
}

func removePartial(dest string) {
	_ = os.Remove(dest + ".partial")
	_ = os.Remove(dest + ".partial" + gapsExt)
}

// RetryDownload requeues a failed download.
func (s *Service) RetryDownload(ctx context.Context, id string) error {
	dl, err := s.DB.GetDownload(ctx, id)
	if err != nil {
		return err
	}
	if dl.Status != "failed" && dl.Status != "canceled" {
		return nil
	}
	dl.Status, dl.Error, dl.Bytes = "queued", "", 0
	if err := s.DB.UpdateDownload(ctx, dl); err != nil {
		return err
	}
	s.kickDownloads()
	return nil
}

// Downloads lists recent downloads with live progress.
func (s *Service) Downloads(ctx context.Context) ([]*db.Download, error) {
	list, err := s.DB.ListDownloads(ctx, "", 200)
	s.mu.Lock()
	for _, dl := range list {
		if run := s.dlRunning[dl.ID]; run != nil {
			dl.Bytes = run.bytes.Load()
		}
	}
	s.mu.Unlock()
	return list, err
}

func (s *Service) kickDownloads() {
	select {
	case s.dlKick <- struct{}{}:
	default:
	}
}

func (s *Service) downloadLoop(ctx context.Context) {
	_ = s.DB.ResetInterruptedDownloads(ctx)
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		s.startDownloads(ctx)
		select {
		case <-ctx.Done():
			return
		case <-s.dlKick:
		case <-t.C:
		}
	}
}

func (s *Service) startDownloads(ctx context.Context) {
	// New downloads wait for whoever is watching, unless they needn't; the
	// next tick looks again.
	if !s.Active() || !s.cfg().DownloadWhilePlaying && s.idleGate().Busy() {
		return
	}
	limit := max(s.cfg().Limits.MaxDownloads, 1)
	s.mu.Lock()
	running := len(s.dlRunning)
	s.mu.Unlock()
	if running >= limit {
		return
	}
	queued, err := s.DB.ListDownloads(ctx, "queued", 50)
	if err != nil {
		return
	}
	// Oldest first.
	for i := len(queued) - 1; i >= 0 && running < limit; i-- {
		dl := queued[i]
		if err := s.roomFor(ctx, dl.Total); err != nil {
			dl.Status, dl.Error = "failed", err.Error()
			_ = s.DB.UpdateDownload(ctx, dl)
			s.notify("download.failed", dl)
			continue
		}
		dctx, cancel := context.WithCancel(ctx)
		run := &runningDownload{cancel: cancel}
		s.mu.Lock()
		s.dlRunning[dl.ID] = run
		s.mu.Unlock()
		running++
		safe.Go("download", func() {
			defer func() {
				cancel()
				s.mu.Lock()
				delete(s.dlRunning, dl.ID)
				s.mu.Unlock()
				s.kickDownloads()
			}()
			s.runDownload(dctx, dl, run)
		})
	}
}

// roomFor enforces the download quota and the free-space reserve.
func (s *Service) roomFor(ctx context.Context, size int64) error {
	l := s.cfg().Limits
	if l.DownloadQuotaGB > 0 {
		used, _ := s.DB.DownloadedBytes(ctx)
		if float64(used+size) > l.DownloadQuotaGB*(1<<30) {
			return fmt.Errorf("download quota of %.0f GB reached", l.DownloadQuotaGB)
		}
	}
	return nil
}

func (s *Service) checkFree(dir string, size int64) error {
	reserve := s.cfg().Limits.MinFreeGB
	if reserve <= 0 {
		return nil
	}
	free, ok := diskFree(dir)
	if ok && float64(free-size) < reserve*(1<<30) {
		return fmt.Errorf("not enough disk space (keeping %.0f GB free)", reserve)
	}
	return nil
}

func (s *Service) runDownload(ctx context.Context, dl *db.Download, run *runningDownload) {
	fail := func(err error) {
		if ctx.Err() != nil {
			return // canceled: CancelDownload already updated it
		}
		dl.Status, dl.Error = "failed", err.Error()
		_ = s.DB.UpdateDownload(context.Background(), dl)
		s.Hub.Publish(library.Event{Type: "download.updated", ItemID: dl.ItemID})
		s.notify("download.failed", dl)
		slog.Warn("download failed", "title", dl.Title, "err", err)
	}
	it, err := s.DB.GetItem(ctx, dl.ItemID)
	if err != nil {
		fail(errors.New("the title was removed"))
		return
	}
	st, err := s.DB.GetStream(ctx, dl.StreamID)
	other := err != nil
	if other {
		if st, err = s.pickDownloadStream(ctx, it); err != nil {
			fail(err)
			return
		}
	}
	lib, err := s.DownloadLibrary(ctx, it.Kind)
	if err != nil {
		fail(err)
		return
	}
	root := lib.Paths[0]
	rel, err := s.downloadPath(ctx, it, st)
	if err != nil {
		fail(err)
		return
	}
	dest := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		fail(err)
		return
	}
	if err := s.checkFree(filepath.Dir(dest), st.Size); err != nil {
		fail(err)
		return
	}
	dl.Status, dl.Path, dl.Error = "downloading", dest, ""
	_ = s.DB.UpdateDownload(ctx, dl)
	s.Hub.Publish(library.Event{Type: "download.updated", ItemID: it.ID})
	slog.Info("download started", "title", dl.Title, "quality", st.Quality, "to", dest)

	part := dest + ".partial"
	if other {
		// What's there is of another file.
		removePartial(dest)
	}
	if err := s.fetch(ctx, st, part, run); err != nil {
		if run.dropped.Load() {
			removePartial(dest)
		}
		fail(err)
		return
	}
	if err := os.Rename(part, dest); err != nil {
		fail(err)
		return
	}
	_ = os.Remove(part + gapsExt)
	info, _ := os.Stat(dest)
	dl.Status, dl.Bytes = "done", info.Size()
	dl.Total = dl.Bytes
	_ = s.DB.UpdateDownload(context.Background(), dl)
	// Index it now rather than waiting for the watcher; the file replaces the stream.
	s.Scanner.ScanDir(context.Background(), lib, root, filepath.Dir(dest))
	s.Hub.Publish(library.Event{Type: "download.updated", ItemID: it.ID})
	s.notify("download.completed", dl)
	slog.Info("download finished", "title", dl.Title, "size", dl.Bytes)
}

// fetch copies a stream to path, resuming a partial file and refreshing
// expired links.
func (s *Service) fetch(ctx context.Context, st *db.Stream, path string, run *runningDownload) error {
	global, dlLimit := s.limiters()
	t := throttle{global, dlLimit}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	defer func() {
		run.mu.Lock()
		run.stream, run.path = "", ""
		run.mu.Unlock()
	}()
	for attempt := 0; ; attempt++ {
		off, _ := f.Seek(0, io.SeekEnd)
		run.bytes.Store(off)
		if st.Provider == usenetProvider {
			err := s.fetchPost(ctx, st, f, off, t, run)
			if err == nil || ctx.Err() != nil || attempt >= 4 || errors.Is(err, usenet.ErrBeyondRepair) {
				return err
			}
			slog.Info("download interrupted, resuming", "stream", st.ID, "err", err)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt+1) * 5 * time.Second):
			}
			continue
		}
		if st.Size > 0 && off >= st.Size {
			return nil
		}
		run.share(st.ID, path)
		u, _, err := s.linkFor(ctx, st.ID, attempt > 0)
		if err != nil {
			return err
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if off > 0 {
			req.Header.Set("Range", "bytes="+strconv.FormatInt(off, 10)+"-")
		}
		resp, err := upstream.Do(req)
		if err == nil && resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			resp.Body.Close()
			err = fmt.Errorf("debrid CDN: %s", resp.Status)
		}
		if err == nil && off > 0 && resp.StatusCode == http.StatusOK {
			// No range support: start over.
			run.bytes.Store(0)
			if err = f.Truncate(0); err == nil {
				_, err = f.Seek(0, io.SeekStart)
			}
			off = 0
		}
		if err == nil {
			_, err = io.Copy(f, &progressReader{r: &throttledReader{ctx: ctx, r: resp.Body, t: t}, n: &run.bytes, base: off})
			resp.Body.Close()
			if err == nil {
				return nil
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if attempt >= 4 {
			return err
		}
		slog.Info("download interrupted, resuming", "stream", st.ID, "err", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 5 * time.Second):
		}
	}
}

type progressReader struct {
	r    io.Reader
	n    *atomic.Int64
	base int64
	read int64
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.read += int64(n)
	p.n.Store(p.base + p.read)
	return n, err
}

// downloadPath names a file the way the scanner expects, tagged with the
// TMDB id so it matches the same title:
//
//	Title (Year) {tmdb-1}/Title (Year) - 2160p.mkv
//	Show (Year) {tmdb-2}/Season 01/Show (Year) - S01E02 - 1080p.mkv
func (s *Service) downloadPath(ctx context.Context, it *db.Item, st *db.Stream) (string, error) {
	ext := extOf(st.FileName)
	if ext == "" {
		ext = ".mkv"
	}
	name := func(title string, year int) string {
		n := safeName(title)
		if year > 0 {
			n = fmt.Sprintf("%s (%d)", n, year)
		}
		return n
	}
	if it.Kind == "movie" {
		base := name(it.Title, it.Year)
		return filepath.Join(fmt.Sprintf("%s {tmdb-%d}", base, it.TMDBID), fmt.Sprintf("%s - %s%s", base, st.Quality, ext)), nil
	}
	show, err := s.DB.GetItem(ctx, it.ShowID)
	if err != nil {
		return "", err
	}
	base := name(show.Title, show.Year)
	return filepath.Join(fmt.Sprintf("%s {tmdb-%d}", base, show.TMDBID), fmt.Sprintf("Season %02d", it.SeasonNumber),
		fmt.Sprintf("%s - S%02dE%02d - %s%s", base, it.SeasonNumber, it.EpisodeNumber, st.Quality, ext)), nil
}

func safeName(s string) string {
	r := strings.NewReplacer("/", "-", `\`, "-", ":", " -", "*", "", "?", "", `"`, "", "<", "", ">", "", "|", "-")
	return strings.TrimSpace(r.Replace(s))
}

// share lets players of the stream read what's downloaded.
func (r *runningDownload) share(stream, path string) {
	r.mu.Lock()
	r.stream, r.path = stream, path
	r.mu.Unlock()
}

// gapsExt is added to a partial file's name for the list of articles it's
// missing, so a download picked up after a restart still knows.
const gapsExt = ".gaps"

// fetchPost copies a Usenet stream from off to the end of f. Articles no news
// server has any more are left as zeros and worked out at the end from the
// post's PAR2 files.
func (s *Service) fetchPost(ctx context.Context, st *db.Stream, f *os.File, off int64, t throttle, run *runningDownload) error {
	post, err := s.openPost(ctx, st)
	if err != nil {
		return err
	}
	nzb, err := s.nzb(ctx, st.NZB)
	if err != nil {
		return err
	}
	list := f.Name() + gapsExt
	if off == 0 {
		_ = os.Remove(list)
	} else if b, err := os.ReadFile(list); err == nil {
		var known []usenet.Article
		if json.Unmarshal(b, &known) != nil {
			return errors.New("the partial download is damaged")
		}
		for _, a := range known {
			run.lose(post.Layout(), a)
		}
	}
	// A player waiting on an article goes first.
	bg := usenet.Background(ctx)
	bg, stop := context.WithCancelCause(bg)
	defer stop(nil)
	post.Ahead, post.Bulk = 16, true
	if nzb.HasRepair() {
		var mu sync.Mutex
		post.Lost = func(a usenet.Article) {
			mu.Lock()
			defer mu.Unlock()
			if !run.lose(post.Layout(), a) {
				return
			}
			lost := run.missing()
			b, _ := json.Marshal(lost)
			if err := os.WriteFile(list, b, 0o644); err != nil {
				stop(err)
				return
			}
			var gone int64
			for _, a := range lost {
				gone += nzb.ArticleBytes(a)
			}
			if gone > nzb.RepairBytes() {
				stop(usenet.ErrBeyondRepair)
			}
		}
	}
	run.share(st.ID, f.Name())
	if off < post.Size() {
		w := &progressWriter{w: &throttledWriter{ctx: bg, w: f, t: t}, n: &run.bytes, base: off}
		if _, err = post.WriteRange(bg, w, off, post.Size()-off); err != nil {
			if why := context.Cause(bg); why != nil && ctx.Err() == nil {
				return why
			}
			return err
		}
	}
	lost := run.missing()
	if len(lost) == 0 {
		return nil
	}
	slog.Info("repairing download", "stream", st.ID, "file", st.FileName, "articles", len(lost))
	work, err := os.Create(f.Name() + ".repair")
	if err != nil {
		return err
	}
	defer func() { work.Close(); _ = os.Remove(work.Name()) }()
	began := time.Now()
	if err := usenet.Repair(ctx, s.newsPool(), nzb, post.Layout(), f, work, lost); err != nil {
		return fmt.Errorf("%d articles are gone from the news servers and couldn't be repaired: %w", len(lost), err)
	}
	slog.Info("download repaired", "stream", st.ID, "file", st.FileName, "articles", len(lost), "took", time.Since(began).Round(time.Second))
	run.mu.Lock()
	run.lost, run.gaps = nil, nil
	run.mu.Unlock()
	_ = os.Remove(list)
	return nil
}

type progressWriter struct {
	w     io.Writer
	n     *atomic.Int64
	base  int64
	wrote int64
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.wrote += int64(n)
	p.n.Store(p.base + p.wrote)
	return n, err
}
