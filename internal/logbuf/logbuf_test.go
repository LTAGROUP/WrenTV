package logbuf

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestRedact(t *testing.T) {
	for _, secret := range []string{
		"https://indexer.test/api?t=search&apikey=SECRETVALUE99",
		"Get \"https://api.test/x?token=SECRETVALUE99\": timeout",
		"http://user:SECRETVALUE99@host.test/a",
		"http://iptv.test/live/bob/SECRETVALUE99/12.ts",
		"https://hooks.test/api/webhooks/123456789/SECRETVALUE99",
		"https://api.test/botNN:SECRETVALUE99/sendMessage",
		"https://cdn.test/dl/0123456789abcdef0123456789SECRETVALUE99/file.mkv",
		"Authorization: Bearer SECRETVALUE99",
		"sent header bearer SECRETVALUE99",
		"password=SECRETVALUE99",
		"api_key: SECRETVALUE99",
		"key wtvk_SECRETVALUE99abc",
		"GET /stream/SECRETVALUE99/index.m3u8",
		"GET /download/SECRETVALUE99/a.mkv",
	} {
		if got := Redact(secret); strings.Contains(got, "SECRETVALUE99") {
			t.Errorf("Redact(%q) = %q", secret, got)
		}
	}
	for _, plain := range []string{"scan finished", "https://example.test/api/v3/system/status", "3 files under /media/films"} {
		if got := Redact(plain); got != plain {
			t.Errorf("Redact(%q) = %q", plain, got)
		}
	}
}

func TestBuffer(t *testing.T) {
	var out bytes.Buffer
	level := &slog.LevelVar{}
	b := New(level)
	log := slog.New(b.Handler(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: level})))
	log.Debug("quiet")
	log.With("area", "x").WithGroup("g").Info("hello", "apiKey", "abc123", "err", errors.New("get http://a.test/?token=zzz9"))
	log.Error("bad thing")
	es := b.Entries(Query{})
	if len(es) != 2 || es[0].Message != "bad thing" || es[1].Attrs["area"] != "x" || es[1].Attrs["g.apiKey"] != hidden || strings.Contains(es[1].Attrs["g.err"], "zzz9") {
		t.Fatalf("entries: %+v", es)
	}
	if got := b.Entries(Query{Level: "warn"}); len(got) != 1 {
		t.Fatalf("level filter: %+v", got)
	}
	if got := b.Entries(Query{Search: "HELLO"}); len(got) != 1 {
		t.Fatalf("search: %+v", got)
	}
	if got := b.Entries(Query{Before: es[0].ID}); len(got) != 1 || got[0].Message != "hello" {
		t.Fatalf("paging: %+v", got)
	}
	b.SetDebug(true)
	log.Debug("loud")
	if !strings.Contains(out.String(), "loud") || b.Entries(Query{Limit: 1})[0].Message != "loud" {
		t.Fatal("debug toggle didn't reach both")
	}
	b.SetDebug(false)
	for i := range Size + 10 {
		log.Info(fmt.Sprint("n", i))
	}
	all := b.Entries(Query{Limit: Size})
	if len(all) != Size || all[0].Message != fmt.Sprint("n", Size+9) {
		t.Fatalf("ring: %d %s", len(all), all[0].Message)
	}
}
