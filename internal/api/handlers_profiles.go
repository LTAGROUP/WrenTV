package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/LTAGROUP/wrentv/internal/auth"
	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
)

// Profiles: several people on one account, each with their own history,
// watchlist, Simkl link and settings (see internal/db/profiles.go).
//
// An app lists them, opens one (with its PIN, if it has one) and from then on
// uses the token it got, which names that profile. A sign-in's own token is
// the main profile, so apps that know nothing of profiles keep working. An
// app that offers profiles should keep only the open profile's token.
//
// The main profile adds, changes and deletes the others. Everyone else can
// change their own name, avatar, color and PIN.

const (
	maxProfileName = 40
	defaultAvatar  = "egg"
	// defaultKidsRating is what a kids' profile sees up to unless told otherwise.
	defaultKidsRating = "TV-PG"
)

var (
	avatarName = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
	hexColor   = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	fourDigits = regexp.MustCompile(`^[0-9]{4}$`)
)

type profileView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Avatar     string `json:"avatar"`
	Color      string `json:"color,omitempty"`
	Main       bool   `json:"main"`
	Kids       bool   `json:"kids"`
	KidsRating string `json:"kidsRating,omitempty"`
	HasPIN     bool   `json:"hasPin"`
	Current    bool   `json:"current"`
}

func profileOf(u *db.User, current string) profileView {
	v := profileView{ID: u.ID, Name: u.ProfileTitle(), Avatar: firstNonEmpty(u.Avatar, defaultAvatar), Color: u.Color,
		Main: !u.IsProfile(), Kids: u.Kids, HasPIN: u.PINHash != "", Current: u.ID == current}
	if u.Kids {
		v.KidsRating = firstNonEmpty(u.KidsRating, defaultKidsRating)
	}
	return v
}

type profileList struct {
	Profiles []profileView `json:"profiles"`
	// CanManage: the open profile may add, change and delete the others.
	CanManage bool `json:"canManage"`
	// Setup: a new account that hasn't picked a name and avatar yet.
	Setup bool `json:"setup"`
}

func (s *Server) profileList(ctx context.Context, me *db.User) (*profileList, error) {
	us, err := s.DB.Profiles(ctx, me.AccountKey())
	if err != nil {
		return nil, err
	}
	out := &profileList{Profiles: []profileView{}, CanManage: !me.IsProfile()}
	for _, u := range us {
		out.Profiles = append(out.Profiles, profileOf(u, me.ID))
		if !u.IsProfile() {
			out.Setup = !u.ProfileReady
		}
	}
	return out, nil
}

// onlyPeople keeps API keys out: they have no account to have profiles.
func onlyPeople(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if byKey(r) {
			writeErr(w, http.StatusForbidden, "API keys don't have profiles")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// noKids keeps kids' profiles out of Live TV: channels carry no rating that
// can be relied on.
func noKids(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := principal(r); p != nil && p.User.Kids {
			writeErr(w, http.StatusForbidden, "Live TV isn't available on kids' profiles")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) routesProfiles(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(onlyPeople)
		r.Get("/api/me/profiles", s.handleMyProfiles)
		r.Post("/api/me/profiles", s.handleCreateProfile)
		r.Post("/api/me/profiles/reset-pin", s.handleResetMainPIN)
		r.Post("/api/me/profiles/{id}/open", s.handleOpenProfile)
		r.Patch("/api/me/profiles/{id}", s.handleUpdateProfile)
		r.Delete("/api/me/profiles/{id}", s.handleDeleteMyProfile)
	})
}

// profileGone answers a request from a profile that was deleted. Its token
// still lists the account's profiles and opens another; nothing else.
func (s *Server) profileGone(w http.ResponseWriter, r *http.Request, next http.Handler, gone *auth.ProfileGoneError) {
	path := r.URL.Path
	list := r.Method == http.MethodGet && path == "/api/me/profiles"
	open := r.Method == http.MethodPost && strings.HasPrefix(path, "/api/me/profiles/") && strings.HasSuffix(path, "/open")
	if !list && !open {
		writeJSON(w, http.StatusGone, map[string]any{"error": "This profile was deleted.", "profileGone": true})
		return
	}
	// The account must still be allowed here.
	if _, err := s.principalOf(r.Context(), gone.Account); err != nil {
		writeErr(w, http.StatusForbidden, "your account doesn't have access to this server")
		return
	}
	u := &db.User{ID: gone.ProfileID, ProfileFields: db.ProfileFields{AccountID: gone.Account.ID}}
	p := &auth.Principal{User: u, Role: "user", LibraryIDs: []string{}}
	next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
}

func (s *Server) handleMyProfiles(w http.ResponseWriter, r *http.Request) {
	l, err := s.profileList(r.Context(), principal(r).User)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, l)
}

// siblingProfile is the {id} profile, if it's on the caller's own account.
func (s *Server) siblingProfile(w http.ResponseWriter, r *http.Request) (*db.User, bool) {
	u, err := s.DB.UserByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		writeErr(w, 500, err.Error())
		return nil, false
	}
	if err != nil || u.AccountKey() != principal(r).User.AccountKey() {
		writeErr(w, 404, "profile not found")
		return nil, false
	}
	return u, true
}

// handleOpenProfile switches to a profile: {pin} if it has one. The token
// returned replaces the one the app has.
func (s *Server) handleOpenProfile(w http.ResponseWriter, r *http.Request) {
	u, ok := s.siblingProfile(w, r)
	if !ok {
		return
	}
	var req struct {
		PIN string `json:"pin"`
	}
	_ = decode(r, &req)
	// Asked for even when it's the profile already open: a TV asks who's
	// watching each time it starts.
	if u.PINHash != "" {
		if req.PIN == "" {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "This profile needs its PIN.", "pinRequired": true})
			return
		}
		// Counted before it's checked, so tries sent together all count.
		if wait := s.loginThrottle().tryPIN(u.ID); wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": pinWaitMessage(wait), "pinRequired": true, "retryAfter": int(wait.Seconds()) + 1})
			return
		}
		if bcrypt.CompareHashAndPassword([]byte(u.PINHash), []byte(req.PIN)) != nil {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "That's not the right PIN.", "pinRequired": true})
			return
		}
		s.loginThrottle().pinOK(u.ID)
	}
	s.writeProfileToken(w, r, u)
}

func (s *Server) writeProfileToken(w http.ResponseWriter, r *http.Request, u *db.User) {
	tok := s.reissue(r, u)
	if tok == "" && s.Devices != nil {
		// Signed in with the account's own token, which can't name a profile.
		tok, _ = s.Devices.Issue(u, clip(clientName(r), 60))
	}
	if tok == "" {
		writeErr(w, 500, "couldn't open the profile")
		return
	}
	writeJSON(w, 200, map[string]any{"token": tok, "profile": profileOf(u, u.ID)})
}

type profileReq struct {
	Name       *string `json:"name"`
	Avatar     *string `json:"avatar"`
	Color      *string `json:"color"` // "" for the avatar's own
	Kids       *bool   `json:"kids"`
	KidsRating *string `json:"kidsRating"`
	PIN        *string `json:"pin"` // four digits, or "" to remove it
}

// apply checks a request and puts it on a profile.
func (q *profileReq) apply(u *db.User) error {
	if q.Name != nil {
		n := strings.Join(strings.Fields(*q.Name), " ")
		if n == "" {
			return errors.New("give the profile a name")
		}
		if utf8.RuneCountInString(n) > maxProfileName || strings.ContainsFunc(n, unicode.IsControl) {
			return errors.New("that name is too long")
		}
		u.ProfileName = n
	}
	if q.Avatar != nil {
		if !avatarName.MatchString(*q.Avatar) {
			return errors.New("unknown avatar")
		}
		u.Avatar = *q.Avatar
	}
	if q.Color != nil {
		if *q.Color != "" && !hexColor.MatchString(*q.Color) {
			return errors.New("a color looks like #3B79F7")
		}
		u.Color = *q.Color
	}
	if q.Kids != nil {
		if *q.Kids && !u.IsProfile() {
			return errors.New("the main profile can't be a kids' profile")
		}
		u.Kids = *q.Kids
	}
	if q.KidsRating != nil {
		if _, ok := db.RatingAge(*q.KidsRating); !ok {
			return errors.New("unknown rating: use one like PG or TV-PG")
		}
		u.KidsRating = *q.KidsRating
	}
	if u.Kids && u.KidsRating == "" {
		u.KidsRating = defaultKidsRating
	}
	if q.PIN != nil {
		if *q.PIN == "" {
			u.PINHash = ""
			return nil
		}
		if !fourDigits.MatchString(*q.PIN) {
			return errors.New("a PIN is four digits")
		}
		h, err := bcrypt.GenerateFromPassword([]byte(*q.PIN), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		u.PINHash = string(h)
	}
	return nil
}

const mainOnly = "Only the main profile can do that."

func (s *Server) handleCreateProfile(w http.ResponseWriter, r *http.Request) {
	me := principal(r).User
	if me.IsProfile() {
		writeErr(w, http.StatusForbidden, mainOnly)
		return
	}
	var req profileReq
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.Name == nil {
		writeErr(w, 400, "give the profile a name")
		return
	}
	u := &db.User{ProfileFields: db.ProfileFields{AccountID: me.ID, Avatar: defaultAvatar}}
	if err := req.apply(u); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.DB.CreateProfile(r.Context(), u); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, profileOf(u, me.ID))
}

// handleUpdateProfile changes a profile. An empty body on the main profile
// skips its setup.
func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	u, ok := s.siblingProfile(w, r)
	if !ok {
		return
	}
	var req profileReq
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	me := principal(r).User
	if me.IsProfile() && (me.ID != u.ID || req.Kids != nil || req.KidsRating != nil) {
		writeErr(w, http.StatusForbidden, mainOnly)
		return
	}
	before := *u
	if err := req.apply(u); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.DB.SaveProfile(r.Context(), u); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if req.PIN != nil {
		s.loginThrottle().pinOK(u.ID)
	}
	if u.Kids && (!before.Kids || before.KidsRating != u.KidsRating) {
		// What's playing was allowed under the old limits.
		s.stopUserStreams(r.Context(), []string{u.ID}, "This profile's limits changed.")
	}
	writeJSON(w, 200, profileOf(u, me.ID))
}

// handleDeleteMyProfile removes a profile and everything kept for it here.
func (s *Server) handleDeleteMyProfile(w http.ResponseWriter, r *http.Request) {
	u, ok := s.siblingProfile(w, r)
	if !ok {
		return
	}
	if principal(r).User.IsProfile() {
		writeErr(w, http.StatusForbidden, mainOnly)
		return
	}
	if !u.IsProfile() {
		writeErr(w, 400, "the main profile can't be deleted")
		return
	}
	if err := s.removeUsers(r.Context(), u.ID, []string{u.ID}, "This profile was deleted."); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// removeUsers deletes a user after ending what they (and their profiles,
// listed in ids) are doing.
func (s *Server) removeUsers(ctx context.Context, id string, ids []string, why string) error {
	if s.Tracking != nil {
		for _, x := range ids {
			s.Tracking.CancelLinkFor(db.Simkl, x)
			s.Tracking.CancelLinkFor(db.Trakt, x)
		}
	}
	if err := s.DB.DeleteUser(ctx, id); err != nil {
		return err
	}
	s.stopUserStreams(ctx, ids, why)
	// Their priority streams are free to give to someone else.
	if s.Cfg.Snapshot().LiveTV.Priority[id] > 0 {
		if err := s.Cfg.Update(func(c *config.Config) error {
			delete(c.LiveTV.Priority, id)
			return nil
		}); err != nil {
			slog.Warn("live TV priority of a removed user", "err", err)
		}
	}
	return nil
}

// handleResetMainPIN removes a forgotten PIN from the main profile, for
// whoever can sign in to the account again: {ticket} from a fresh Wren TV
// sign-in, or {password} for a username made on this server. It opens the
// main profile. Other profiles' PINs are the main profile's to remove.
func (s *Server) handleResetMainPIN(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	acct, err := s.DB.UserByID(ctx, principal(r).User.AccountKey())
	if err != nil {
		writeErr(w, 404, "account not found")
		return
	}
	var req struct {
		Ticket   string `json:"ticket"`
		Password string `json:"password"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ip, th := s.clientIP(r), s.loginThrottle()
	name := acct.Username
	if acct.ExternalID != "" {
		name = "account:" + acct.ID
	}
	if wait := th.wait(name, ip); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeErr(w, http.StatusTooManyRequests, waitMessage(wait))
		return
	}
	switch {
	case acct.ExternalID != "":
		if s.Supa == nil {
			writeErr(w, http.StatusBadRequest, "this server uses local accounts")
			return
		}
		p, err := s.Supa.Redeem(ctx, strings.TrimSpace(req.Ticket))
		if err != nil && !errors.Is(err, auth.ErrBadTicket) && !errors.Is(err, auth.ErrForbidden) {
			slog.Warn("PIN reset ticket", "err", err)
			writeErr(w, http.StatusBadGateway, "couldn't check the sign-in with the account service; try again")
			return
		}
		if err != nil || p.User.ID != acct.ID {
			th.failed(name, ip)
			writeErr(w, http.StatusForbidden, "Sign in to this account again to remove the PIN.")
			return
		}
	case s.Local != nil && acct.Username != "":
		if u, err := s.Local.Login(ctx, acct.Username, req.Password); err != nil || u.ID != acct.ID {
			th.failed(name, ip)
			writeErr(w, http.StatusForbidden, "wrong password")
			return
		}
	default:
		writeErr(w, http.StatusForbidden, "this account has no sign-in")
		return
	}
	th.succeeded(name, ip)
	// Read again: the sign-in check may have updated the account.
	if acct, err = s.DB.UserByID(ctx, acct.ID); err == nil {
		acct.PINHash = ""
		err = s.DB.SaveProfile(ctx, acct)
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	th.pinOK(acct.ID)
	s.writeProfileToken(w, r, acct)
}

func pinWaitMessage(d time.Duration) string {
	return strings.Replace(waitMessage(d), "sign-in attempts", "wrong PINs", 1)
}
