package api

import (
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/netguard"
)

// The settings for upkeep and playback, in the settings response and patch.

// fieldError is a setting that can't be saved, and which one.
type fieldError struct{ Field, Message string }

func (e *fieldError) Error() string { return e.Message }

// writeSettingsErr answers a refused change, naming the field when known.
func writeSettingsErr(w http.ResponseWriter, err error) {
	var fe *fieldError
	if errors.As(err, &fe) {
		writeJSON(w, 400, map[string]string{"error": fe.Message, "field": fe.Field})
		return
	}
	writeErr(w, 400, err.Error())
}

type storageView struct {
	NZBMaxGB    float64 `json:"nzbMaxGB"`
	ImageMaxGB  float64 `json:"imageMaxGB"`
	ThumbMaxGB  float64 `json:"thumbMaxGB"`
	MinFreeGB   float64 `json:"minFreeGB"`
	HistoryDays int     `json:"historyDays"`
	MemoryMB    int     `json:"memoryMB"`
}

type backupView struct {
	Enabled bool   `json:"enabled"`
	Keep    int    `json:"keep"`
	Dir     string `json:"dir"`
}

type maintenanceView struct {
	StartHour   int  `json:"startHour"`
	EndHour     int  `json:"endHour"`
	WaitForIdle bool `json:"waitForIdle"`
}

type playbackView struct {
	AudioLanguage    string `json:"audioLanguage"`
	SubtitleLanguage string `json:"subtitleLanguage"`
	MaxSwitches      int    `json:"maxSwitches"`
}

type transcodeView struct {
	MaxTranscodes int `json:"maxTranscodes"`
	AheadSec      int `json:"aheadSec"`
	KeepBehindSec int `json:"keepBehindSec"`
}

// opsSettings is embedded in the settings response. The zeros mean "the
// server's default".
type opsSettings struct {
	// MetadataLanguage is what titles and descriptions are fetched in.
	MetadataLanguage string `json:"metadataLanguage"`
	AllowAdult       bool   `json:"allowAdult"`

	Storage     storageView     `json:"storage"`
	Backup      backupView      `json:"backup"`
	Maintenance maintenanceView `json:"maintenance"`
	Playback    playbackView    `json:"playback"`
	Transcode   transcodeView   `json:"transcode"`
	// The heartbeat address holds a key, so only its host is shown.
	HeartbeatSet  bool   `json:"heartbeatSet"`
	HeartbeatHost string `json:"heartbeatHost,omitempty"`
}

func opsSettingsFrom(c *config.Config) opsSettings {
	st, m, p, t := c.Storage, c.Maintenance, c.Playback, c.Transcode
	v := opsSettings{
		MetadataLanguage: c.Metadata.Language,
		AllowAdult:       c.Metadata.AllowAdult,

		Storage:      storageView{st.NZBMaxGB, st.ImageMaxGB, st.ThumbMaxGB, st.MinFreeGB, st.HistoryDays, st.MemoryMB},
		Backup:       backupView{c.Backup.Enabled, c.Backup.Keep, c.Backup.Dir},
		Maintenance:  maintenanceView{m.StartHour, m.EndHour, m.WaitForIdle},
		Playback:     playbackView{p.AudioLanguage, p.SubtitleLanguage, p.MaxSwitches},
		Transcode:    transcodeView{t.MaxTranscodes, t.AheadSec, t.KeepBehindSec},
		HeartbeatSet: c.HeartbeatURL != "",
	}
	if u, err := url.Parse(c.HeartbeatURL); err == nil {
		v.HeartbeatHost = u.Host
	}
	return v
}

type storagePatch struct {
	NZBMaxGB    *float64 `json:"nzbMaxGB"`
	ImageMaxGB  *float64 `json:"imageMaxGB"`
	ThumbMaxGB  *float64 `json:"thumbMaxGB"`
	MinFreeGB   *float64 `json:"minFreeGB"`
	HistoryDays *int     `json:"historyDays"`
	MemoryMB    *int     `json:"memoryMB"`
}

type backupPatch struct {
	Enabled *bool   `json:"enabled"`
	Keep    *int    `json:"keep"`
	Dir     *string `json:"dir"`
}

type maintenancePatch struct {
	StartHour   *int  `json:"startHour"`
	EndHour     *int  `json:"endHour"`
	WaitForIdle *bool `json:"waitForIdle"`
}

type playbackPatch struct {
	AudioLanguage    *string `json:"audioLanguage"`
	SubtitleLanguage *string `json:"subtitleLanguage"`
	MaxSwitches      *int    `json:"maxSwitches"`
}

type transcodePatch struct {
	MaxTranscodes *int `json:"maxTranscodes"`
	AheadSec      *int `json:"aheadSec"`
	KeepBehindSec *int `json:"keepBehindSec"`
}

type opsPatch struct {
	MetadataLanguage *string `json:"metadataLanguage"`
	AllowAdult       *bool   `json:"allowAdult"`

	Storage      *storagePatch     `json:"storage"`
	Backup       *backupPatch      `json:"backup"`
	Maintenance  *maintenancePatch `json:"maintenance"`
	Playback     *playbackPatch    `json:"playback"`
	Transcode    *transcodePatch   `json:"transcode"`
	HeartbeatURL *string           `json:"heartbeatUrl"`
}

// inRange sets *dst from a patch value when one was sent, if it's allowed.
func inRange[T int | float64](dst, v *T, lo, hi T, field, message string) error {
	if v == nil {
		return nil
	}
	if *v < lo || *v > hi {
		return &fieldError{field, message}
	}
	*dst = *v
	return nil
}

func (p *maintenancePatch) apply(c *config.MaintenanceConfig) error {
	const hour = "Hours run from 0 to 23."
	if err := errors.Join(
		inRange(&c.StartHour, p.StartHour, 0, 23, "maintenance.startHour", hour),
		inRange(&c.EndHour, p.EndHour, 0, 23, "maintenance.endHour", hour),
	); err != nil {
		return err
	}
	if p.WaitForIdle != nil {
		c.WaitForIdle = *p.WaitForIdle
	}
	return nil
}

var languageCode = regexp.MustCompile(`^([a-z]{2,3}(-[A-Za-z0-9]{2,4})?|off|original)?$`)

var titleLanguage = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)

func (p *opsPatch) apply(c *config.Config) error {
	var errs []error
	check := func(err error) { errs = append(errs, err) }
	if p.MetadataLanguage != nil {
		if v := strings.TrimSpace(*p.MetadataLanguage); titleLanguage.MatchString(v) {
			c.Metadata.Language = v
		} else {
			check(&fieldError{"metadataLanguage", "Use a language such as en-US or fr-FR."})
		}
	}
	if p.AllowAdult != nil {
		c.Metadata.AllowAdult = *p.AllowAdult
	}
	if x := p.Storage; x != nil {
		const size = "Sizes are in GB, from 0 (the default) to 100000."
		st := &c.Storage
		check(inRange(&st.NZBMaxGB, x.NZBMaxGB, 0, 100000, "storage.nzbMaxGB", size))
		check(inRange(&st.ImageMaxGB, x.ImageMaxGB, 0, 100000, "storage.imageMaxGB", size))
		check(inRange(&st.ThumbMaxGB, x.ThumbMaxGB, 0, 100000, "storage.thumbMaxGB", size))
		check(inRange(&st.MinFreeGB, x.MinFreeGB, 0, 100000, "storage.minFreeGB", size))
		check(inRange(&st.HistoryDays, x.HistoryDays, 0, 3650, "storage.historyDays", "History is kept from 1 to 3650 days (0 for 90)."))
		if x.MemoryMB != nil && *x.MemoryMB != 0 && *x.MemoryMB < 64 {
			check(&fieldError{"storage.memoryMB", "Give the server at least 64 MB (0 works it out)."})
		} else {
			check(inRange(&st.MemoryMB, x.MemoryMB, 0, 1<<20, "storage.memoryMB", "That is more memory than a server has."))
		}
	}
	if x := p.Backup; x != nil {
		if x.Enabled != nil {
			c.Backup.Enabled = *x.Enabled
		}
		check(inRange(&c.Backup.Keep, x.Keep, 1, 365, "backup.keep", "Keep from 1 to 365 backups."))
		if x.Dir != nil {
			dir := strings.TrimSpace(*x.Dir)
			if dir != "" && !filepath.IsAbs(dir) {
				check(&fieldError{"backup.dir", "Give the backup folder's full path."})
			} else {
				c.Backup.Dir = dir
			}
		}
	}
	if x := p.Maintenance; x != nil {
		check(x.apply(&c.Maintenance))
	}
	if x := p.Playback; x != nil {
		for _, l := range []struct {
			v, dst *string
			field  string
		}{{x.AudioLanguage, &c.Playback.AudioLanguage, "playback.audioLanguage"}, {x.SubtitleLanguage, &c.Playback.SubtitleLanguage, "playback.subtitleLanguage"}} {
			if l.v == nil {
				continue
			}
			if v := strings.TrimSpace(*l.v); languageCode.MatchString(v) {
				*l.dst = v
			} else {
				check(&fieldError{l.field, "Use a language code such as en or es."})
			}
		}
		check(inRange(&c.Playback.MaxSwitches, x.MaxSwitches, 0, 50, "playback.maxSwitches", "Allow up to 50 switches (0 for the default of 6)."))
	}
	if x := p.Transcode; x != nil {
		t := &c.Transcode
		check(inRange(&t.MaxTranscodes, x.MaxTranscodes, 0, 64, "transcode.maxTranscodes", "From 0 (work it out) to 64 at once."))
		check(inRange(&t.AheadSec, x.AheadSec, 0, 3600, "transcode.aheadSec", "Up to an hour (0 for the default)."))
		check(inRange(&t.KeepBehindSec, x.KeepBehindSec, 0, 3600, "transcode.keepBehindSec", "Up to an hour (0 for the default)."))
	}
	if p.HeartbeatURL != nil {
		address := strings.TrimSpace(*p.HeartbeatURL)
		if _, err := netguard.CheckURL(address); address != "" && err != nil {
			check(&fieldError{"heartbeatUrl", err.Error()})
		} else {
			c.HeartbeatURL = address
		}
	}
	// The first problem is reported, against its field.
	if i := slices.IndexFunc(errs, func(e error) bool { return e != nil }); i >= 0 {
		return errs[i]
	}
	return nil
}
