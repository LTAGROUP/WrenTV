package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // viewers' time zones work where the system has none

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/auth"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// Viewer rules are limits an owner sets on one viewer. The server enforces
// them, so every app obeys them. Owners and admins are never limited, so
// nobody can lock themselves out of their own server.

var weekdays = [7]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// ratingLimit is the rules' rating limit, if they set one.
func ratingLimit(r db.ViewerRules) (db.RatingLimit, bool) {
	age, ok := db.RatingAge(r.MaxRating)
	if !ok {
		return db.RatingLimit{}, false
	}
	return db.RatingLimit{MaxAge: age, AllowUnrated: r.Unrated == "allow"}, true
}

// rulesFor is the signed-in viewer's rules; none for owners and admins.
func (s *Server) rulesFor(ctx context.Context, p *auth.Principal) db.ViewerRules {
	if p == nil || p.IsAdmin() {
		return db.ViewerRules{}
	}
	return s.rulesOf(ctx, p.User)
}

// rulesOf is what limits a user: their own rules, and for a profile also its
// account's and what being a kids' profile means, whichever is stricter. A
// profile on an admin's account is limited like anyone's.
func (s *Server) rulesOf(ctx context.Context, u *db.User) db.ViewerRules {
	if u.IsAdmin {
		return db.ViewerRules{}
	}
	read := func(id string) db.ViewerRules {
		r, err := s.DB.ViewerRules(ctx, id)
		if err != nil {
			// Rules that can't be read limit everything rather than nothing.
			slog.Warn("viewer rules", "user", id, "err", err)
			off := false
			return db.ViewerRules{MaxRating: "0", AllowTranscode: &off}
		}
		return r
	}
	r := read(u.ID)
	if u.IsProfile() {
		if acct, err := s.DB.UserByID(ctx, u.AccountID); err != nil || !acct.IsAdmin {
			r = stricter(r, read(u.AccountID))
		}
	}
	if u.Kids {
		r = stricter(r, db.ViewerRules{MaxRating: firstNonEmpty(u.KidsRating, defaultKidsRating)})
	}
	return r
}

// stricter is both sets of rules at once.
func stricter(a, b db.ViewerRules) db.ViewerRules {
	out := a
	la, okA := ratingLimit(a)
	lb, okB := ratingLimit(b)
	switch {
	case okA && okB:
		if lb.MaxAge < la.MaxAge {
			out.MaxRating = b.MaxRating
		}
		out.Unrated = "block"
		if la.AllowUnrated && lb.AllowUnrated {
			out.Unrated = "allow"
		}
	case okB:
		out.MaxRating, out.Unrated = b.MaxRating, b.Unrated
	}
	switch {
	case len(b.AllowedHours) == 0:
	case len(a.AllowedHours) == 0:
		out.AllowedHours, out.Timezone = b.AllowedHours, b.Timezone
	default:
		out.AlsoHours = append(slices.Clone(a.AlsoHours), b)
	}
	out.MaxHeight, out.MaxKbpsRemote = lower(a.MaxHeight, b.MaxHeight), lower(a.MaxKbpsRemote, b.MaxKbpsRemote)
	if b.AllowTranscode != nil && !*b.AllowTranscode {
		out.AllowTranscode = b.AllowTranscode
	}
	out.LocalOnly = a.LocalOnly || b.LocalOnly
	return out
}

func (s *Server) limitsInWords(ctx context.Context, userID string) string {
	u, err := s.DB.UserByID(ctx, userID)
	if err != nil {
		return ""
	}
	return limitsSummary(s.rulesOf(ctx, u))
}

// restrict carries what the viewer may not see on the request, so every item
// read for it leaves that out: adult titles while they're off, for everyone,
// and what's over a limited viewer's rating.
func (s *Server) restrict(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l, ok := ratingLimit(s.rulesFor(r.Context(), principal(r))); ok {
			r = r.WithContext(db.WithRatingLimit(r.Context(), l))
		}
		if !s.Cfg.Snapshot().Metadata.AllowAdult {
			r = r.WithContext(db.WithoutAdult(r.Context()))
		}
		next.ServeHTTP(w, r)
	})
}

// allowedViews leaves out TMDB titles a limited viewer may not see. A title
// no library rates is looked up; one that can't be is treated as unrated.
func (s *Server) allowedViews(ctx context.Context, views []titleView) []titleView {
	l := db.RatingLimitFrom(ctx)
	if l == nil || len(views) == 0 {
		return views
	}
	keep := make([]bool, len(views))
	var wg sync.WaitGroup
	gate := make(chan struct{}, 8)
	for i, v := range views {
		rating := s.DB.RatingByTMDB(ctx, v.MediaType, v.TMDBID)
		if rating != "" || s.TMDB == nil || !s.TMDB.Enabled() {
			keep[i] = l.Allows(rating)
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer safe.Recover("title rating")
			gate <- struct{}{}
			defer func() { <-gate }()
			keep[i] = l.Allows(s.tmdbRating(ctx, v.MediaType, v.TMDBID))
		}()
	}
	wg.Wait()
	out := []titleView{}
	for i, v := range views {
		if keep[i] {
			out = append(out, v)
		}
	}
	return out
}

// allowedHours says whether viewing is allowed at a time.
func allowedHours(r db.ViewerRules, now time.Time) bool {
	for _, also := range r.AlsoHours {
		if !allowedHours(also, now) {
			return false
		}
	}
	if len(r.AllowedHours) == 0 {
		return true
	}
	if r.Timezone != "" {
		if loc, err := time.LoadLocation(r.Timezone); err == nil {
			now = now.In(loc)
		}
	}
	min := now.Hour()*60 + now.Minute()
	today := weekdays[now.Weekday()]
	yesterday := weekdays[(now.Weekday()+6)%7]
	for _, h := range r.AllowedHours[today] {
		from, to, ok := rangeMinutes(h)
		if ok && min >= from && (min < to || to <= from) {
			return true
		}
	}
	// A range that runs past midnight belongs to the day it started.
	for _, h := range r.AllowedHours[yesterday] {
		from, to, ok := rangeMinutes(h)
		if ok && to <= from && min < to {
			return true
		}
	}
	return false
}

func rangeMinutes(h db.HourRange) (from, to int, ok bool) {
	parse := func(v string) (int, bool) {
		if v == "24:00" {
			return 24 * 60, true
		}
		t, err := time.Parse("15:04", v)
		return t.Hour()*60 + t.Minute(), err == nil
	}
	from, ok1 := parse(h.From)
	to, ok2 := parse(h.To)
	return from, to, ok1 && ok2
}

// allowedNow explains why a viewer may not play right now from this address,
// or returns "".
func (s *Server) allowedNow(rules db.ViewerRules, ip string) string {
	if rules.LocalOnly && !isLocal(ip) {
		return "Your account can only watch on the home network."
	}
	now := time.Now()
	if allowedHours(rules, now) {
		return ""
	}
	at := now
	if loc, err := time.LoadLocation(rules.Timezone); err == nil && rules.Timezone != "" {
		at = now.In(loc)
	}
	for t := at.Truncate(time.Minute); t.Sub(at) < 7*24*time.Hour; t = t.Add(time.Minute) {
		if allowedHours(rules, t) {
			day := ""
			if t.Weekday() != at.Weekday() {
				day = " " + t.Weekday().String()
			}
			return fmt.Sprintf("It's outside your viewing hours. You can watch again%s at %s.", day, t.Format("15:04"))
		}
	}
	return "Your account has no viewing hours."
}

func validRules(r db.ViewerRules) error {
	if r.MaxRating != "" {
		if _, ok := db.RatingAge(r.MaxRating); !ok {
			return errors.New("unknown rating: use one like PG-13, 15 or 12")
		}
	}
	if r.Unrated != "" && r.Unrated != "allow" && r.Unrated != "block" {
		return errors.New(`unrated must be "allow" or "block"`)
	}
	if r.Timezone != "" {
		if _, err := time.LoadLocation(r.Timezone); err != nil {
			return errors.New("unknown time zone: use one like Europe/London")
		}
	}
	for day, ranges := range r.AllowedHours {
		if !slices.Contains(weekdays[:], day) {
			return fmt.Errorf("unknown weekday %q: use mon to sun", day)
		}
		for _, h := range ranges {
			if _, _, ok := rangeMinutes(h); !ok {
				return errors.New("hours are written like 07:00")
			}
		}
	}
	if r.MaxHeight < 0 || r.MaxKbpsRemote < 0 {
		return errors.New("limits can't be negative")
	}
	return nil
}

// limitsSummary is a viewer's rules in a few words, for the list.
func limitsSummary(r db.ViewerRules) string {
	var p []string
	if r.MaxRating != "" {
		p = append(p, "up to "+r.MaxRating)
	}
	if len(r.AllowedHours) > 0 {
		p = append(p, "set hours")
	}
	if r.MaxHeight > 0 {
		p = append(p, fmt.Sprintf("%dp", r.MaxHeight))
	}
	if r.MaxKbpsRemote > 0 {
		p = append(p, fmt.Sprintf("%.0f Mbps away", float64(r.MaxKbpsRemote)/1000))
	}
	if r.AllowTranscode != nil && !*r.AllowTranscode {
		p = append(p, "no converting")
	}
	if r.LocalOnly {
		p = append(p, "home only")
	}
	return strings.Join(p, " · ")
}

// ---------- admin ----------

type rulesView struct {
	Rules db.ViewerRules `json:"rules"`
	// Exempt: an owner or admin, whom the rules don't apply to.
	Exempt bool `json:"exempt"`
	MaxAge *int `json:"maxAge,omitempty"`
}

func rulesViewOf(u *db.User, r db.ViewerRules) rulesView {
	v := rulesView{Rules: r, Exempt: u.IsAdmin}
	if age, ok := db.RatingAge(r.MaxRating); ok {
		v.MaxAge = &age
	}
	return v
}

func (s *Server) handleGetRules(w http.ResponseWriter, r *http.Request) {
	u, err := s.DB.UserByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, 404, "viewer not found")
		return
	}
	rules, err := s.DB.ViewerRules(r.Context(), u.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, rulesViewOf(u, rules))
}

func (s *Server) handleSetRules(w http.ResponseWriter, r *http.Request) {
	u, err := s.DB.UserByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, 404, "viewer not found")
		return
	}
	var rules db.ViewerRules
	if err := decode(r, &rules); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := validRules(rules); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.DB.SetViewerRules(r.Context(), u.ID, rules); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, rulesViewOf(u, rules))
}

// tmdbRating is the US certificate TMDB lists for a title, or "".
func (s *Server) tmdbRating(ctx context.Context, mediaType string, id int) string {
	if mediaType == "show" {
		sh, err := s.TMDB.Show(ctx, id)
		if err != nil {
			return ""
		}
		return tmdb.ShowRatingUS(sh)
	}
	m, err := s.TMDB.Movie(ctx, id)
	if err != nil {
		return ""
	}
	return tmdb.ContentRatingUS(m)
}
