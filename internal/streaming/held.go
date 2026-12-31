package streaming

import (
	"context"
	"log/slog"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// A stream is shared: two devices playing one title read the same row. What
// goes wrong on one of them mustn't take the stream from the other, so a
// stream that's open elsewhere is only set aside. New plays look past it, and
// it's deleted once the last player closes it.

// streamed is an open source that knows which stored stream it reads.
type streamed interface {
	reads() (streamID, token string)
}

func (s *debridSource) reads() (string, string) { return s.streamID, s.token }
func (s *usenetSource) reads() (string, string) { return s.st.ID, s.token }

// heldLocked reports whether a stream is open, other than by the source with
// token but. Callers hold s.mu.
func (s *Service) heldLocked(streamID, but string) bool {
	for _, h := range s.sources {
		if o, ok := h.(streamed); ok {
			if id, token := o.reads(); id == streamID && token != but {
				return true
			}
		}
	}
	return false
}

func (s *Service) held(streamID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.heldLocked(streamID, "")
}

// isLeaving reports whether a stream waits for its last player to close.
func (s *Service) isLeaving(streamID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.leaving[streamID]
}

// remove deletes a stored stream and lets its title be looked up again. One
// that's open, other than by the source with token but, goes when it closes.
func (s *Service) remove(ctx context.Context, st *db.Stream, but string) {
	ctx = context.WithoutCancel(ctx)
	s.mu.Lock()
	kept := s.heldLocked(st.ID, but)
	if kept {
		if s.leaving == nil {
			s.leaving = map[string]bool{}
		}
		s.leaving[st.ID] = true
	} else {
		delete(s.leaving, st.ID)
		delete(s.links, st.ID)
		delete(s.cdnFails, st.ID)
	}
	s.mu.Unlock()
	if kept {
		slog.Info("stream kept until its other player is done", "stream", st.ID, "file", st.FileName)
	} else {
		_ = s.DB.DeleteStream(ctx, st.ID)
	}
	_ = s.DB.PutStreamLookup(ctx, db.StreamLookup{ItemID: st.ItemID, LookedAt: 0})
}

// closed takes a source off the open ones, and with the last of them a
// stream that was waiting to go.
func (s *Service) closed(streamID, token string) {
	s.mu.Lock()
	delete(s.sources, token)
	gone := s.leaving[streamID] && !s.heldLocked(streamID, "")
	if gone {
		delete(s.leaving, streamID)
		delete(s.links, streamID)
		delete(s.cdnFails, streamID)
	}
	s.mu.Unlock()
	if !gone {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.DB.DeleteStream(ctx, streamID); err != nil {
		slog.Warn("delete stream", "stream", streamID, "err", err)
	}
}

// clear forgets an item's streams but those someone is playing, and when it
// was last looked up.
func (s *Service) clear(ctx context.Context, itemID string) error {
	sts, err := s.DB.StreamsForItem(ctx, itemID)
	if err != nil {
		return err
	}
	var keep []string
	for _, st := range sts {
		if s.held(st.ID) {
			keep = append(keep, st.ID)
		}
	}
	if err := s.DB.ClearStreams(ctx, itemID, keep...); err != nil || len(keep) == 0 {
		return err
	}
	return s.DB.PutStreamLookup(ctx, db.StreamLookup{ItemID: itemID}) // search again, though some stay
}
