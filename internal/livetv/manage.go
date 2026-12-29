package livetv

// What the owner arranges by hand: channels left out, channels put first,
// and channels matched to a guide entry the names didn't find.

import (
	"bufio"
	"compress/gzip"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
)

// parseGuide adds one guide file's programmes. A channel the owner matched by
// hand takes only that guide entry, and is read on its own so that it can't
// take the entry away from a channel matched by name.
func parseGuide(path string, all []*Channel, mapped map[string]string, from, to time.Time, into Guide, logos map[string]string) error {
	var byName, byHand []*Channel
	for _, c := range all {
		if id := mapped[c.ID]; id != "" {
			byHand = append(byHand, &Channel{ID: c.ID, TvgID: id})
		} else {
			byName = append(byName, c)
		}
	}
	for _, set := range [][]*Channel{byName, byHand} {
		if len(set) == 0 {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		err = ParseXMLTV(f, set, from, to, into, logos)
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// Arranged is a channel as the owner manages it, including the ones viewers
// don't see.
type Arranged struct {
	ChannelView
	Hidden      bool   `json:"hidden"`      // hidden by itself
	GroupHidden bool   `json:"groupHidden"` // its whole group is hidden
	Top         bool   `json:"top"`         // listed before the others
	GuideID     string `json:"guideId,omitempty"`
}

// Arrange lists every channel: the visible ones in the order viewers get
// them, then the hidden ones.
func (s *Service) Arrange() []Arranged {
	lc := s.cfg.Snapshot().LiveTV
	s.mu.RLock()
	defer s.mu.RUnlock()
	t := time.Now().Unix()
	row := func(c *Channel) Arranged {
		a := Arranged{ChannelView: s.view(c, t), Hidden: slices.Contains(lc.HiddenChannels, c.ID),
			GroupHidden: slices.Contains(lc.HiddenGroups, groupName(c)), Top: slices.Contains(lc.TopChannels, c.ID), GuideID: lc.GuideMap[c.ID]}
		if (a.Hidden || a.GroupHidden) && !c.numbered {
			a.Number = "" // only listed channels are numbered
		}
		return a
	}
	out := make([]Arranged, 0, len(s.all))
	shown := map[*Channel]bool{}
	for _, c := range s.visible {
		shown[c] = true
		out = append(out, row(c))
	}
	noAdult := s.adultHidden()
	for _, c := range s.all {
		if !shown[c] && !(noAdult && c.isAdult()) {
			out = append(out, row(c))
		}
	}
	return out
}

// GuideChannel is an entry in a guide that a channel can be matched to.
type GuideChannel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// GuideChannels searches the fetched guides' channel lists by name or id.
func (s *Service) GuideChannels(q string, limit int) []GuideChannel {
	files, _ := filepath.Glob(filepath.Join(s.dir, "guide-*.xml"))
	q = strings.ToLower(strings.TrimSpace(q))
	seen := map[string]bool{}
	out := []GuideChannel{}
	for _, file := range files {
		readGuideChannels(file, func(c GuideChannel) bool {
			if !seen[c.ID] && (strings.Contains(strings.ToLower(c.ID), q) || strings.Contains(strings.ToLower(c.Name), q)) {
				seen[c.ID] = true
				out = append(out, c)
			}
			return len(out) < limit
		})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// readGuideChannels calls each for the channels a guide file lists, which
// XMLTV puts before the programmes, until each says it has enough.
func readGuideChannels(file string, each func(GuideChannel) bool) {
	f, err := os.Open(file)
	if err != nil {
		return
	}
	defer f.Close()
	br := bufio.NewReader(f)
	var r io.Reader = br
	if magic, _ := br.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return
		}
		defer gz.Close()
		r = gz
	}
	dec := xml.NewDecoder(r)
	dec.Strict = false
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local == "tv" {
			continue
		}
		if se.Name.Local != "channel" {
			return
		}
		var ch struct {
			ID    string   `xml:"id,attr"`
			Names []string `xml:"display-name"`
		}
		if dec.DecodeElement(&ch, &se) != nil || ch.ID == "" {
			continue
		}
		name := ch.ID
		if len(ch.Names) > 0 {
			name = strings.TrimSpace(ch.Names[0])
		}
		if !each(GuideChannel{ID: ch.ID, Name: name}) {
			return
		}
	}
}

// sortTop moves the owner's top channels to the front, in their order.
// Channel numbers stay as they are.
func sortTop(vis []*Channel, lc config.LiveTVConfig) {
	if len(lc.TopChannels) == 0 {
		return
	}
	rank := map[string]int{}
	for i, id := range lc.TopChannels {
		rank[id] = i - len(lc.TopChannels) // below the zero everything else gets
	}
	sort.SliceStable(vis, func(i, j int) bool { return rank[vis[i].ID] < rank[vis[j].ID] })
}
