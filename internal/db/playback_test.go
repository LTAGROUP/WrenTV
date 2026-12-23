package db

import (
	"context"
	"testing"
)

func TestRatingAgeAcrossCountries(t *testing.T) {
	for rating, want := range map[string]int{"G": 0, "PG-13": 13, "R": 17} {
		if got, ok := RatingAge(rating); !ok || got != want {
			t.Errorf("%s: %d %v", rating, got, ok)
		}
	}
	if _, ok := RatingAge("nonsense"); ok {
		t.Error("an unknown rating got an age")
	}
}

func TestEpisodeAfterAndAttempts(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	u := &User{Username: "a"}
	if err := d.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	lib := &Library{Name: "Shows", Type: "shows"}
	if err := d.CreateLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	show := &Item{LibraryID: lib.ID, Kind: "show", Title: "S", MatchKey: "s", ContentRating: "TV-MA"}
	if err := d.InsertItem(ctx, show); err != nil {
		t.Fatal(err)
	}
	var eps []*Item
	for i := 1; i <= 2; i++ {
		e := &Item{LibraryID: lib.ID, Kind: "episode", ShowID: show.ID, SeasonNumber: 1, EpisodeNumber: i, Title: "E", MatchKey: string(rune('a' + i))}
		if err := d.InsertItem(ctx, e); err != nil {
			t.Fatal(err)
		}
		if err := d.InsertFile(ctx, &MediaFile{ItemID: e.ID, LibraryID: lib.ID, Path: "/x/" + e.ID, Size: 1}); err != nil {
			t.Fatal(err)
		}
		eps = append(eps, e)
	}
	if next, err := d.EpisodeAfter(ctx, eps[0]); err != nil || next.ID != eps[1].ID {
		t.Fatalf("next: %v %v", next, err)
	}
	// An episode takes its show's rating.
	if _, err := d.GetItem(WithRatingLimit(ctx, RatingLimit{MaxAge: 13}), eps[0].ID); err != ErrNotFound {
		t.Errorf("limited: %v", err)
	}

	// An attempt open when the server died is closed, unless its session is kept.
	lost := PlayAttempt{ID: "lost", UserID: u.ID, SessionID: "x", Outcome: "playing", StartedAt: Now()}
	kept := PlayAttempt{ID: "kept", UserID: u.ID, SessionID: "y", Outcome: "playing", StartedAt: Now()}
	gone := PlayAttempt{ID: "gone", UserID: "removed", Outcome: "playing", StartedAt: Now()}
	if err := d.SaveAttempts(ctx, []PlayAttempt{lost, kept, gone}); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveSession(ctx, SavedSession{ID: "y", UserID: u.ID, ItemID: eps[0].ID, State: "{}", LastSeenAt: Now()}); err != nil {
		t.Fatal(err)
	}
	if err := d.CloseAbandonedAttempts(ctx); err != nil {
		t.Fatal(err)
	}
	if a, err := d.Attempt(ctx, "lost"); err != nil || a.Outcome != "failed" || a.ErrorClass != "restart" {
		t.Errorf("lost: %+v %v", a, err)
	}
	if a, err := d.Attempt(ctx, "kept"); err != nil || a.Outcome != "playing" {
		t.Errorf("kept: %+v %v", a, err)
	}
}

// The console's history filters on how a play was sent.
func TestAttemptsByMethod(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	u := &User{Username: "a", DisplayName: "A"}
	if err := d.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveAttempts(ctx, []PlayAttempt{{ID: "1", UserID: u.ID, Method: "direct"}, {ID: "2", UserID: u.ID, Method: "transcode"}}); err != nil {
		t.Fatal(err)
	}
	list, total, err := d.Attempts(ctx, AttemptQuery{Method: "transcode"})
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != "2" {
		t.Fatalf("by method: %d %d %v", total, len(list), err)
	}
}
