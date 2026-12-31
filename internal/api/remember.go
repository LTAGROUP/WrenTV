package api

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/streaming"
)

// The server remembers which version each profile played of a title on each
// device. A title that's carried on with plays the same one again; one picked
// by hand is kept to until the viewer goes back to Auto. The next episode
// plays from the same kind of release when there is one.

// autoFile is the fileId of a player whose viewer chose Auto. Older servers
// don't know it and pick for themselves, which is what it means.
const autoFile = "auto"

// recalled is what's known about a title before one of its versions is chosen.
type recalled struct {
	s    *Server
	mem  *db.SourceMemory // of this title
	last *db.SourceMemory // of the show's last episode played
	pick *db.SourceMemory // of the show's last episode with a version picked
	refs map[string]db.SourceRef
	// asked is the limits the player put on this play, or anyLimits when a
	// version is only being got ready.
	asked string
}

const anyLimits = "*"

func (s *Server) recall(ctx context.Context, userID, device string, it *db.Item) *recalled {
	rc := &recalled{s: s, refs: map[string]db.SourceRef{}, asked: anyLimits}
	var err error
	if rc.mem, err = s.DB.SourceMemoryFor(ctx, userID, device, it.ID); err == nil && it.Kind == "episode" {
		rc.last, rc.pick, err = s.DB.ShowSourceMemory(ctx, userID, device, it.ShowID)
	}
	if err != nil {
		slog.Warn("remembered source", "item", it.ID, "err", err)
	}
	return rc
}

// ref names a version so it's known again once it's stored under another ID.
func (rc *recalled) ref(ctx context.Context, f *db.MediaFile) db.SourceRef {
	if r, ok := rc.refs[f.ID]; ok {
		return r
	}
	r := db.SourceRef{Key: "file:" + f.ID, Name: filepath.Base(f.Path)}
	if h := heightClass(f); h > 0 {
		r.Quality = fmt.Sprintf("%dp", h)
	}
	if f.StreamID != "" {
		if st, err := rc.s.DB.GetStream(ctx, f.StreamID); err == nil {
			r.Key, r.Name = streaming.StreamDigest(st), cmpOr(st.Release, st.FileName)
			if st.Quality != "" {
				r.Quality = st.Quality
			}
		}
	}
	rc.refs[f.ID] = r
	return r
}

func (rc *recalled) find(ctx context.Context, files []*db.MediaFile, want db.SourceRef) *db.MediaFile {
	if want.Key == "" {
		return nil
	}
	for _, f := range files {
		if rc.ref(ctx, f).Key == want.Key {
			return f
		}
	}
	for _, f := range files {
		if streaming.SameSource(rc.ref(ctx, f), want) {
			return f
		}
	}
	return nil
}

// picked is the version of this title the viewer chose by hand, if it's
// still offered.
func (rc *recalled) picked(ctx context.Context, files []*db.MediaFile) *db.MediaFile {
	if rc.mem == nil {
		return nil
	}
	return rc.find(ctx, files, rc.mem.Pick)
}

// resumed is the version that was playing when the viewer left the title
// partway, chosen by the server for the same limits as now.
func (rc *recalled) resumed(ctx context.Context, files []*db.MediaFile, userID, itemID string) *db.MediaFile {
	if rc.mem == nil || rc.asked != anyLimits && rc.mem.Asked != rc.asked {
		return nil
	}
	if ws, _ := rc.s.DB.GetWatchState(ctx, userID, itemID); ws == nil || ws.Position <= 0 {
		return nil
	}
	return rc.find(ctx, files, rc.mem.Last)
}

// followed are the versions most like the one the viewer picked for an
// earlier episode, when that's near enough: the same quality at least.
func (rc *recalled) followed(ctx context.Context, files []*db.MediaFile) []*db.MediaFile {
	if rc.pick == nil {
		return nil
	}
	best, out := 0, []*db.MediaFile(nil)
	for _, f := range files {
		switch n := streaming.Likeness(rc.ref(ctx, f), rc.pick.Pick); {
		case n == 0 || n < best:
		case n > best:
			best, out = n, []*db.MediaFile{f}
		default:
			out = append(out, f)
		}
	}
	return out
}

// alike ranks versions by how like the last episode's they are, which
// decides between ones that are otherwise as good.
func (rc *recalled) alike(ctx context.Context) func(*db.MediaFile) int {
	if rc.last == nil {
		return nil
	}
	return func(f *db.MediaFile) int {
		if n := streaming.Likeness(rc.ref(ctx, f), rc.last.Last); n >= streaming.LikeGroup {
			return n
		}
		return 0
	}
}

// choose picks the version to play. req.FileID is one the player named;
// otherwise what's remembered comes before the usual choice.
func (rc *recalled) choose(ctx context.Context, files []*db.MediaFile, req playRequest, userID, itemID string) *db.MediaFile {
	req.like = rc.alike(ctx)
	if !slices.ContainsFunc(files, func(f *db.MediaFile) bool { return f.ID == req.FileID }) {
		var usable []*db.MediaFile
		for _, f := range files {
			if req.avoid == nil || !req.avoid(f) {
				usable = append(usable, f)
			}
		}
		if f := rc.picked(ctx, usable); f != nil {
			return f
		}
		if f := rc.resumed(ctx, usable, userID, itemID); f != nil {
			return f
		}
		if fs := rc.followed(ctx, usable); len(fs) > 0 {
			return chooseFile(fs, req)
		}
	}
	return chooseFile(files, req)
}

// askedFor is the limits a player put on its request.
func askedFor(req playRequest) string {
	return fmt.Sprintf("%d|%d", req.MaxWidth, req.Caps.MaxKbps)
}

// handPicked reports whether naming f was the viewer's choice: players also
// name the version already playing when they start it again.
func (rc *recalled) handPicked(ctx context.Context, f *db.MediaFile, asked string) bool {
	if asked == "" || f.ID != asked {
		return false
	}
	return rc.mem == nil || !streaming.SameSource(rc.ref(ctx, f), rc.mem.Last)
}

// remember saves what a play used.
func (rc *recalled) remember(ctx context.Context, userID, device string, it *db.Item, f *db.MediaFile, picked bool) {
	m := db.SourceMemory{UserID: userID, DeviceID: device, ItemID: it.ID, ShowID: it.ShowID, Last: rc.ref(ctx, f), LastAt: db.Now(), Asked: rc.asked}
	if picked {
		m.Pick, m.PickAt = m.Last, m.LastAt
	}
	if err := rc.s.DB.RememberSource(ctx, m); err != nil {
		slog.Warn("remember source", "item", it.ID, "err", err)
	}
}
