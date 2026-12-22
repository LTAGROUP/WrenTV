package db

import (
	"context"
	"testing"
)

// A layout saved before the TV channels row existed gets it right after the
// streaming services; one without that row is left alone.
func TestChannelsJoinSavedLayouts(t *testing.T) {
	ctx := context.Background()
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	services := LayoutEntry{Type: "category", Ref: ServicesCategoryID}
	hidden := LayoutEntry{Type: "category", Ref: ServicesCategoryID, Hidden: true}
	last := LayoutEntry{Type: "shelf", Ref: "trending"}
	for user, e := range map[string][]LayoutEntry{"a": {services, last}, "b": {hidden, last}, "c": {last}} {
		if err := d.SetLayout(ctx, "home", user, e); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 { // running it again changes nothing
		if _, err := d.ExecContext(ctx, seedChannelsSQL()); err != nil {
			t.Fatal(err)
		}
	}
	for user, want := range map[string][]LayoutEntry{
		"a": {services, {Type: "category", Ref: ChannelsCategoryID}, last},
		"b": {hidden, {Type: "category", Ref: ChannelsCategoryID, Hidden: true}, last},
		"c": {last},
	} {
		got, _, err := d.Layout(ctx, "home", user)
		if err != nil || len(got) != len(want) {
			t.Fatalf("%s: %v, %v", user, got, err)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s[%d] = %v, want %v", user, i, got[i], want[i])
			}
		}
	}
	h, err := d.GetHub(ctx, "channel-hgtv")
	if err != nil || h.Kind != "channel" || len(h.Shelves) == 0 || h.Shelves[0].Networks[0] != 210 {
		t.Fatalf("hgtv hub: %+v, %v", h, err)
	}
}
