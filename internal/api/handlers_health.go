package api

import (
	"context"
	"net/http"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/health"
)

// handleHealth is what Docker and uptime monitors ask. It needs no sign-in,
// so it says nothing beyond whether the server can work at all.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if s.DB != nil && !s.ops().health.Usable(r.Context()) {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "degraded"})
		return
	}
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

func (s *Server) healthReport(ctx context.Context, fresh bool) health.Report {
	if fresh {
		return s.ops().health.Refresh(ctx)
	}
	return s.ops().health.Report(ctx)
}

func (s *Server) handleAdminHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.healthReport(r.Context(), r.URL.Query().Get("refresh") == "1"))
}

type overviewDay struct {
	Date  string  `json:"date"`
	Plays int     `json:"plays"`
	Hours float64 `json:"hours"`
}

type overviewActivity struct {
	Days          []overviewDay `json:"days"` // 30, oldest first
	Plays         int           `json:"plays"`
	Hours         float64       `json:"hours"`
	PreviousPlays int           `json:"previousPlays"`
	PreviousHours float64       `json:"previousHours"`
	BusiestDay    *overviewDay  `json:"busiestDay,omitempty"`
}

type nextStep struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Link   string `json:"link"`
}

const overviewDays = 30

func activityFrom(daily []db.DayStat) overviewActivity {
	a := overviewActivity{Days: []overviewDay{}}
	for i, d := range daily {
		if i < len(daily)-overviewDays {
			a.PreviousPlays += d.Plays
			a.PreviousHours += d.Hours
			continue
		}
		day := overviewDay{d.Date, d.Plays, d.Hours}
		a.Days = append(a.Days, day)
		a.Plays += d.Plays
		a.Hours += d.Hours
		if d.Plays > 0 && (a.BusiestDay == nil || d.Hours > a.BusiestDay.Hours) {
			a.BusiestDay = &day
		}
	}
	return a
}

// handleOverview is the console's front page. tz is the viewer's offset from
// UTC in seconds, so days break at their midnight.
func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	tz := max(-14*3600, min(14*3600, queryInt(r, "tz", 0)))
	now := time.Now().In(time.FixedZone("client", tz))
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	since := midnight.AddDate(0, 0, -(2*overviewDays - 1)).Unix()
	stats, err := s.DB.Stats(r.Context(), since, 2*overviewDays, tz)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	problems, err := s.DB.Problems(r.Context(), "open")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	open, err := s.DB.OpenProblemCount(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	report := s.healthReport(r.Context(), false)
	wrong := []health.Check{}
	for _, c := range report.Checks {
		if c.State == health.Down || c.State == health.Degraded {
			wrong = append(wrong, c)
		}
	}
	writeJSON(w, 200, map[string]any{
		"health":    map[string]any{"state": report.State, "checks": wrong},
		"problems":  map[string]any{"open": open, "top": problems[:min(5, len(problems))]},
		"activity":  activityFrom(stats.Daily),
		"nextSteps": s.nextSteps(r.Context()),
	})
}

// nextSteps suggests what is worth setting up and isn't yet.
func (s *Server) nextSteps(ctx context.Context) []nextStep {
	c := s.Cfg.Snapshot()
	out := []nextStep{}
	add := func(missing bool, id, title, detail, link string) {
		if missing {
			out = append(out, nextStep{id, title, detail, link})
		}
	}
	libs, err := s.DB.ListLibraries(ctx)
	add(c.Metadata.TMDBAPIKey == "", "tmdb", "Add a TMDB key", "It gives titles their artwork and descriptions.", "/settings")
	add(err == nil && len(libs) == 0, "library", "Add a library", "Point the server at your movies or shows.", "/libraries")
	add(!c.Streaming.Enabled, "streaming", "Set up streaming sources", "Play titles you don't have as files.", "/sources")
	add(!c.Backup.Enabled, "backup", "Turn on nightly backups", "A copy of your database and settings.", "/settings/backup")
	channels, err := s.DB.NotificationChannels(ctx)
	add(err == nil && len(channels) == 0, "notifications", "Get told when something breaks", "Add Discord, ntfy, email or another channel.", "/notifications")
	users, err := s.DB.CountUsers(ctx)
	add(err == nil && users < 2, "viewers", "Invite a viewer", "Share your libraries with someone.", "/viewers")
	add(!c.RemoteAccess.Enabled, "remote", "Turn on remote access", "Watch away from home.", "/settings/remote")
	add(c.HeartbeatURL == "", "heartbeat", "Watch the server from outside", "An uptime service tells you when it's down.", "/settings")
	return out
}
