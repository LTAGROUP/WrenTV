// Command seed fills a data folder with made-up people and libraries, for
// trying the Windows app.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/LTAGROUP/wrentv/internal/auth"
	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	data, media, token := os.Args[1], os.Args[2], os.Args[3]
	cfg, err := config.Load(data)
	must(err)
	must(cfg.Update(func(c *config.Config) error {
		c.ServerName = "Living Room"
		c.Auth.Supabase.ServerID, c.Auth.Supabase.ServerSecret = "00000000-0000-4000-8000-000000000000", "demo"
		c.RemoteAccess.Enabled = false
		c.LiveTV.Enabled = true
		c.LiveTV.Sources = []config.LiveTVSource{{ID: "demo", Name: "Demo TV", Enabled: true, Kind: "m3u", URL: "http://127.0.0.1:32711/list.m3u", EPGURL: "http://127.0.0.1:32711/guide.xml"}}
		return nil
	}))
	d, err := db.Open(data)
	must(err)
	ctx := context.Background()
	hash, err := auth.HashPassword("screens-only")
	must(err)
	names := []string{"Robin", "Sam", "Alex", "Jo", "Casey"}
	var first *db.User
	for i, n := range names {
		u := &db.User{Username: fmt.Sprintf("demo%d", i), DisplayName: n, IsAdmin: i == 0, PasswordHash: hash}
		u.UserLimits.AllowStreaming = false
		must(d.CreateUser(ctx, u))
		if i == 0 {
			first = u
		}
	}
	tok, err := auth.NewLocal(d, cfg.Auth.SigningKey).Issue(first, "Demo")
	must(err)
	must(os.WriteFile(token, []byte(tok), 0o600))
	must(d.CreateLibrary(ctx, &db.Library{Name: "Movies", Type: "movies", Paths: []string{media + "/Movies"}}))
	must(d.CreateLibrary(ctx, &db.Library{Name: "TV Shows", Type: "shows", Paths: []string{media + "/Shows"}}))
	must(d.Close())
}
