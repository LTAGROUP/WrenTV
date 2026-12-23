// Package notify tells the owner about outages and failures through the
// channels they set up: Discord, ntfy, email, a webhook or Telegram.
package notify

import (
	"context"
	"crypto/x509"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/netguard"
	"github.com/LTAGROUP/wrentv/internal/ops"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// EventKind is something a channel can be told about.
type EventKind struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	// Suggested ones are ticked for a new channel.
	Suggested bool `json:"suggested"`
}

var events = []EventKind{
	{ops.SourceDown, "A source stopped working", true},
	{ops.SourceUp, "A source is working again", true},
	{ops.PlayFailed, "A play failed", false},
	{ops.PlayRecovered, "A play recovered", false},
	{ops.StreamSwitched, "A stream was switched mid-play", false},
	{ops.ReleaseBad, "A release was marked bad", false},
	{ops.EncoderFailed, "The video encoder failed", true},
	{ops.DiskLow, "A disk is nearly full", true},
	{ops.DiskOK, "A disk has room again", true},
	{ops.BackupFailed, "A backup failed", true},
	{ops.BackupDone, "A backup was made", false},
	{ops.TaskFailed, "A maintenance task failed", true},
	{ops.Crash, "A background task crashed", true},
	{ops.UncleanStop, "The server stopped unexpectedly", true},
	{ops.Started, "The server started", false},
	{ops.SignIn, "Someone signed in on a new device", false},
	{ops.SignInFailed, "Repeated wrong passwords", false},
}

// Events lists what can be sent.
func Events() []EventKind { return events }

// KnownEvent says whether a kind can be chosen.
func KnownEvent(kind string) bool {
	return slices.ContainsFunc(events, func(e EventKind) bool { return e.Kind == kind })
}

func label(kind string) string {
	for _, e := range events {
		if e.Kind == kind {
			return e.Label
		}
	}
	return kind
}

// Kinds that only mean something after the bad news they answer.
var recoveries = map[string]bool{ops.SourceUp: true, ops.DiskOK: true, ops.PlayRecovered: true}

// Store keeps the channels and what was sent.
type Store interface {
	NotificationChannels(ctx context.Context) ([]*db.NotificationChannel, error)
	NotificationChannel(ctx context.Context, id string) (*db.NotificationChannel, error)
	LogNotification(ctx context.Context, e db.NotificationEntry) error
}

const (
	quietFor = 30 * time.Minute
	attempts = 3
)

// Service sends events to channels.
type Service struct {
	Store  Store
	Server func() string // the server's name

	client  *http.Client
	rootCAs *x509.CertPool // tests

	queue chan ops.Event
	mu    sync.Mutex
	// sent is when each channel was last told of a kind and key; open marks
	// bad news a channel has heard and not yet the end of.
	sent  map[string]time.Time
	open  map[string]bool
	now   func() time.Time
	pause []time.Duration // between tries
	slots chan struct{}
	wg    sync.WaitGroup
}

func New(store Store, server func() string) *Service {
	return &Service{Store: store, Server: server, client: netguard.Client(15 * time.Second), queue: make(chan ops.Event, 256),
		sent: map[string]time.Time{}, open: map[string]bool{}, now: time.Now,
		pause: []time.Duration{2 * time.Second, 10 * time.Second}, slots: make(chan struct{}, 4)}
}

// Handle takes an event from the log. It never blocks.
func (s *Service) Handle(e ops.Event) {
	select {
	case s.queue <- e:
	default:
		slog.Warn("notification queue is full", "kind", e.Kind)
	}
}

// Run sends queued events until ctx ends.
func (s *Service) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-s.queue:
			s.dispatch(ctx, e)
		}
	}
}

// wants decides whether a channel hears of an event, and remembers that it
// did.
func (s *Service) wants(c *db.NotificationChannel, e ops.Event) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	selected := slices.Contains(c.Events, e.Kind)
	// The end of something this channel was told about is news to it
	// whether or not the recovery was ticked.
	recovered := false
	if e.Resolves != "" {
		k := c.ID + "\x00" + e.Resolves + "\x00" + e.Key
		recovered = s.open[k]
		delete(s.open, k)
	}
	if recovered {
		return true
	}
	if !selected || recoveries[e.Kind] {
		return false
	}
	k := c.ID + "\x00" + e.Kind + "\x00" + e.Key
	now := s.now()
	if at, ok := s.sent[k]; ok && now.Sub(at) < quietFor {
		return false
	}
	for key, at := range s.sent {
		if now.Sub(at) >= quietFor {
			delete(s.sent, key)
		}
	}
	s.sent[k] = now
	// Only what stays wrong until something resolves it is remembered.
	if e.Level == ops.Warn || e.Level == ops.Error {
		s.open[k] = true
	}
	return true
}

func (s *Service) message(e ops.Event) Message {
	m := Message{Kind: e.Kind, Level: e.Level, Body: e.Message, At: e.At}
	if s.Server != nil {
		m.Server = s.Server()
	}
	m.Title = label(e.Kind)
	if e.Resolves != "" && !recoveries[e.Kind] && e.Kind != ops.BackupDone {
		m.Title = "Recovered: " + label(e.Resolves)
	}
	if m.Server != "" {
		m.Title = m.Server + ": " + m.Title
	}
	if e.Fix != "" {
		m.Body += "\n" + e.Fix
	}
	return m
}

func (s *Service) dispatch(ctx context.Context, e ops.Event) {
	// Info events nobody can choose are the server's everyday chatter.
	if !KnownEvent(e.Kind) && e.Resolves == "" {
		return
	}
	channels, err := s.Store.NotificationChannels(ctx)
	if err != nil {
		slog.Warn("couldn't read notification channels", "err", err)
		return
	}
	for _, c := range channels {
		if !c.Enabled || !s.wants(c, e) {
			continue
		}
		m := s.message(e)
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer safe.Recover("notification")
			select {
			case s.slots <- struct{}{}:
				defer func() { <-s.slots }()
			case <-ctx.Done():
				return
			}
			_ = s.deliver(ctx, c, m, attempts)
		}()
	}
}

func (s *Service) deliver(ctx context.Context, c *db.NotificationChannel, m Message, tries int) error {
	var err error
	for i := range tries {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(s.pause[min(i-1, len(s.pause)-1)]):
			}
		}
		sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = s.send(sendCtx, c.Kind, c.Config, m)
		cancel()
		if err == nil {
			break
		}
	}
	entry := db.NotificationEntry{ChannelID: c.ID, At: s.now().Unix(), Kind: m.Kind, Title: m.Title, OK: err == nil}
	if err != nil {
		entry.Error = clip(err.Error(), 300)
		// Not an ops event: a failing channel must not notify about itself.
		slog.Warn("notification failed", "channel", c.Name, "err", err)
	}
	logCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if lerr := s.Store.LogNotification(logCtx, entry); lerr != nil {
		slog.Warn("couldn't log a notification", "err", lerr)
	}
	return err
}

// Test sends one message now and says how it went.
func (s *Service) Test(ctx context.Context, id string) error {
	c, err := s.Store.NotificationChannel(ctx, id)
	if err != nil {
		return err
	}
	m := Message{Kind: "test", Level: ops.Info, Title: "Test notification", Body: "Notifications from your server are working.", At: s.now().Unix()}
	if s.Server != nil {
		m.Server = s.Server()
		m.Title = m.Server + ": " + m.Title
	}
	return s.deliver(ctx, c, m, 1)
}
