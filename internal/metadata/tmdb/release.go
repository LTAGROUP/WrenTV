package tmdb

import "time"

// CinemaWindow is how long after it opens a film with no home release date
// on TMDB is taken to still be only in cinemas.
const CinemaWindow = 120 * 24 * time.Hour

// HomeDate is the day a film first came or comes out to watch at home:
// digital, disc or TV, whichever is first, in any country, since a proper
// copy exists from then on. "" when TMDB lists none.
func (m *Movie) HomeDate() string {
	first := ""
	for _, r := range m.ReleaseDates.Results {
		for _, d := range r.ReleaseDates {
			if d.Type < 4 || d.Type > 6 || len(d.ReleaseDate) < 10 {
				continue
			}
			if day := d.ReleaseDate[:10]; first == "" || day < first {
				first = day
			}
		}
	}
	return first
}

// OutAtHome reports whether a film can be watched at home by now.
func (m *Movie) OutAtHome(now time.Time) bool {
	today := now.Format("2006-01-02")
	if home := m.HomeDate(); home != "" {
		return home <= today
	}
	// No home date: old films often have none listed, new ones aren't out.
	return m.ReleaseDate != "" && m.ReleaseDate < now.Add(-CinemaWindow).Format("2006-01-02")
}
