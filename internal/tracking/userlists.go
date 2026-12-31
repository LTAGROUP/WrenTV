package tracking

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/LTAGROUP/wrentv/internal/bingecat"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/mdblist"
)

// UserList is a list of a linked account that can be put on someone's pages.
// Ref names it: "watchlist", "watchlist/<status>" on Simkl, or "list:<id>".
type UserList struct {
	Ref   string `json:"ref"`
	Name  string `json:"name"`
	Count int    `json:"count,omitempty"`
}

// ListTitle is a title of one, in the list's order.
type ListTitle struct {
	Movie  bool
	TMDBID int
	IMDBID string
	Title  string
	Year   int
}

// Lists names what a user's linked account has to show.
func (s *Service) Lists(ctx context.Context, trackerID, userID string) ([]UserList, error) {
	call, err := s.account(ctx, trackerID, userID)
	if err != nil {
		return nil, err
	}
	out := []UserList{{Ref: "watchlist", Name: "Watchlist"}}
	switch trackerID {
	case db.Simkl:
		return []UserList{{Ref: "watchlist/plantowatch", Name: "Plan to Watch"}, {Ref: "watchlist/watching", Name: "Watching"},
			{Ref: "watchlist/completed", Name: "Completed"}, {Ref: "watchlist/hold", Name: "On Hold"}, {Ref: "watchlist/dropped", Name: "Dropped"}}, nil
	case db.MDBList:
		var ls []mdblist.List
		if err := call(func(access string) (err error) {
			ls, err = s.MDBList.Lists(ctx, access)
			return err
		}); err != nil {
			return nil, err
		}
		for _, l := range ls {
			out = append(out, UserList{Ref: "list:" + strconv.Itoa(l.ID), Name: l.Name, Count: l.Items})
		}
	case db.Bingecat:
		var ls []bingecat.List
		if err := call(func(access string) error {
			p, err := s.Bingecat.Main(ctx, access)
			if err != nil {
				return err
			}
			ls, err = s.Bingecat.Lists(ctx, access, p.ID)
			return err
		}); err != nil {
			return nil, err
		}
		for _, l := range ls {
			out = append(out, UserList{Ref: "list:" + l.Ref, Name: l.Name, Count: l.Items})
		}
	}
	return out, nil
}

// ListTitles reads an MDBList or BingeCat account's watchlist or list, up to
// limit titles.
func (s *Service) ListTitles(ctx context.Context, trackerID, userID, ref string, limit int) ([]ListTitle, error) {
	call, err := s.account(ctx, trackerID, userID)
	if err != nil {
		return nil, err
	}
	id, isList := strings.CutPrefix(ref, "list:")
	if !isList && ref != "watchlist" {
		return nil, errors.New("unknown " + s.Label(trackerID) + " list")
	}
	var out []ListTitle
	switch trackerID {
	case db.MDBList:
		var movies, shows []mdblist.ListItem
		if err := call(func(access string) (err error) {
			if isList {
				n, _ := strconv.Atoi(id)
				movies, shows, err = s.MDBList.ListItems(ctx, access, n)
			} else {
				movies, shows, err = s.MDBList.Watchlist(ctx, access)
			}
			return err
		}); err != nil {
			return nil, err
		}
		// Movies and shows come apart; their ranks put them back together.
		for len(movies)+len(shows) > 0 && len(out) < limit {
			movie := len(shows) == 0 || (len(movies) > 0 && movies[0].Rank <= shows[0].Rank)
			from := &shows
			if movie {
				from = &movies
			}
			li := (*from)[0]
			*from = (*from)[1:]
			out = append(out, ListTitle{Movie: movie, TMDBID: li.ID, IMDBID: li.IMDB, Title: li.Title, Year: li.Year})
		}
	case db.Bingecat:
		var ls []bingecat.Listed
		if err := call(func(access string) error {
			ls = nil
			if isList {
				var err error
				ls, err = s.Bingecat.ListItems(ctx, access, id, limit)
				return err
			}
			for _, kind := range []string{"movies", "shows"} {
				l, err := s.Bingecat.Watchlist(ctx, access, kind)
				if err != nil {
					return err
				}
				ls = append(ls, l...)
			}
			return nil
		}); err != nil {
			return nil, err
		}
		for _, l := range ls[:min(len(ls), limit)] {
			m := l.Show
			if l.Movie != nil {
				m = l.Movie
			}
			if m != nil {
				out = append(out, ListTitle{Movie: l.Movie != nil, TMDBID: m.IDs.TMDB, IMDBID: m.IDs.IMDB, Title: m.Title, Year: m.Year})
			}
		}
	default:
		return nil, errors.New(s.Label(trackerID) + " has no lists to read")
	}
	return out, nil
}
