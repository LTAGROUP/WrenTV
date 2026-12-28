package streaming

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// Quality profiles say which stored version a viewer should get. Stored
// streams are shared by everyone, so a profile chooses among them rather
// than looking titles up separately.

// Networks a profile can apply to.
const (
	NetworkHome = "home"
	NetworkAway = "away"
	NetworkAny  = "any"
)

// ProfileApplies says who a profile is for. An empty list means everyone.
type ProfileApplies struct {
	Users   []string `json:"users"`
	Devices []string `json:"devices"`
	Network string   `json:"network"` // home, away or any
}

// ProfileSpec is what a profile wants. Zero values don't restrict.
type ProfileSpec struct {
	Qualities        []string `json:"qualities"` // best first
	MaxSizeGB        float64  `json:"maxSizeGB"`
	PreferWords      []string `json:"preferWords"`
	ExcludeWords     []string `json:"excludeWords"`
	MaxHeight        int      `json:"maxHeight"`
	PreferDirectPlay bool     `json:"preferDirectPlay"`
}

// Profile is a named choice of quality.
type Profile struct {
	ID       string         `json:"id"` // "" is the built-in default
	Name     string         `json:"name"`
	Position int            `json:"position"` // the lowest that applies wins
	Applies  ProfileApplies `json:"applies"`
	Spec     ProfileSpec    `json:"spec"`
}

// FileInfo is what a profile judges a version by. Unknown values are zero.
type FileInfo struct {
	Name    string
	Quality string // "2160p", "1080p", …; worked out from Name when ""
	Height  int
	Size    int64
}

func (f FileInfo) quality() string {
	if f.Quality != "" {
		return f.Quality
	}
	return QualityOf(f.Name)
}

// Allows reports whether the profile permits a version. When it permits none
// of a title's versions, playback should use any rather than refuse.
func (p Profile) Allows(f FileInfo) bool {
	sp := p.Spec
	if q := f.quality(); q != "" && len(sp.Qualities) > 0 && !slices.Contains(sp.Qualities, q) {
		return false
	}
	if sp.MaxSizeGB > 0 && float64(f.Size) > sp.MaxSizeGB*(1<<30) {
		return false
	}
	height := f.Height
	if height == 0 {
		height, _ = strconv.Atoi(strings.TrimSuffix(f.quality(), "p"))
	}
	if sp.MaxHeight > 0 && height > sp.MaxHeight {
		return false
	}
	if ex, _ := ExcludeMatcher(sp.ExcludeWords); ex != nil && ex(f.Name) {
		return false
	}
	return true
}

// Rank orders permitted versions; higher is better.
func (p Profile) Rank(f FileInfo) int {
	rank := 0
	if i := slices.Index(p.Spec.Qualities, f.quality()); i >= 0 {
		rank = (len(p.Spec.Qualities) - i) * 1000
	}
	if prefer, _ := PreferMatcher(p.Spec.PreferWords); prefer != nil {
		rank += prefer(f.Name)
	}
	return rank
}

// applies takes every ID the viewer goes by: their own and their account's.
func (p Profile) applies(userIDs []string, deviceID string, local bool) bool {
	a := p.Applies
	named := func(id string) bool { return slices.Contains(a.Users, id) }
	switch {
	case len(a.Users) > 0 && !slices.ContainsFunc(userIDs, named):
		return false
	case len(a.Devices) > 0 && !slices.Contains(a.Devices, deviceID):
		return false
	case a.Network == NetworkHome:
		return local
	case a.Network == NetworkAway:
		return !local
	}
	return true
}

type profileCache struct {
	mu   sync.Mutex
	at   time.Time
	list []Profile
}

func (c *profileCache) forget() {
	c.mu.Lock()
	c.at = time.Time{}
	c.mu.Unlock()
}

// Profiles lists the owner's profiles, in the order they're tried.
func (s *Service) Profiles(ctx context.Context) []Profile {
	c := &s.profiles
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && time.Since(c.at) < 30*time.Second || s.DB == nil {
		return c.list
	}
	rows, err := s.DB.ProfileRows(ctx)
	if err != nil {
		return c.list
	}
	list := []Profile{}
	for _, r := range rows {
		p := Profile{ID: r.ID, Name: r.Name, Position: r.Position}
		_ = json.Unmarshal([]byte(r.Applies), &p.Applies)
		_ = json.Unmarshal([]byte(r.Spec), &p.Spec)
		list = append(list, p)
	}
	c.list, c.at = list, time.Now()
	return list
}

// DefaultProfile is today's settings as a profile.
func (s *Service) DefaultProfile() Profile {
	c := s.cfg()
	qs := c.Qualities
	if len(qs) == 0 {
		qs = []string{"2160p", "1080p"}
	}
	return Profile{Name: "Default", Applies: ProfileApplies{Users: []string{}, Devices: []string{}, Network: NetworkAny},
		Spec: ProfileSpec{Qualities: slices.Clone(qs), PreferWords: append([]string{}, c.PreferWords...),
			ExcludeWords: append([]string{}, c.ExcludeWords...)}}
}

// ProfileFor returns the profile for a viewer; local is true on the home
// network.
func (s *Service) ProfileFor(ctx context.Context, userID, deviceID string, local bool) Profile {
	ids := []string{userID, s.DB.AccountOf(ctx, userID)}
	for _, p := range s.Profiles(ctx) {
		if p.applies(ids, deviceID, local) {
			return p
		}
	}
	return s.DefaultProfile()
}

// SaveProfile adds (ID "") or changes a profile.
func (s *Service) SaveProfile(ctx context.Context, p Profile) (Profile, error) {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || len(p.Name) > 100 {
		return p, errors.New("give the profile a name")
	}
	switch p.Applies.Network {
	case "":
		p.Applies.Network = NetworkAny
	case NetworkHome, NetworkAway, NetworkAny:
	default:
		return p, errors.New("network must be home, away or any")
	}
	for _, q := range p.Spec.Qualities {
		if !slices.Contains([]string{"2160p", "1080p", "720p", "480p"}, q) {
			return p, errors.New("qualities are 2160p, 1080p, 720p or 480p")
		}
	}
	for _, words := range [][]string{p.Spec.ExcludeWords, p.Spec.PreferWords} {
		if _, err := ExcludeMatcher(words); err != nil {
			return p, err
		}
	}
	p.Applies.Users, p.Applies.Devices = append([]string{}, p.Applies.Users...), append([]string{}, p.Applies.Devices...)
	p.Spec.Qualities = append([]string{}, p.Spec.Qualities...)
	p.Spec.PreferWords, p.Spec.ExcludeWords = append([]string{}, p.Spec.PreferWords...), append([]string{}, p.Spec.ExcludeWords...)
	if p.ID == "" {
		p.ID = db.NewID()
	}
	applies, _ := json.Marshal(p.Applies)
	spec, _ := json.Marshal(p.Spec)
	err := s.DB.PutProfileRow(ctx, db.ProfileRow{ID: p.ID, Name: p.Name, Position: p.Position, Applies: string(applies),
		Spec: string(spec), CreatedAt: db.Now()})
	s.profiles.forget()
	return p, err
}

// DeleteProfile removes a profile.
func (s *Service) DeleteProfile(ctx context.Context, id string) (bool, error) {
	ok, err := s.DB.DeleteProfileRow(ctx, id)
	s.profiles.forget()
	return ok, err
}

// withProfileQualities adds the qualities profiles ask for to those looked up.
func (s *Service) withProfileQualities(q []string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out := slices.Clone(q)
	for _, p := range s.Profiles(ctx) {
		for _, x := range p.Spec.Qualities {
			if !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
	}
	return out
}
