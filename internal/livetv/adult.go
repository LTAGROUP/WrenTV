package livetv

import "regexp"

// Playlists have no one way to mark adult channels: some set an attribute,
// most put them in a group called something like "XXX" or "For Adults (18+)".

var (
	reAdult = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:xxx|adults?|porno?|erotica?|hentai|18\s?\+|\+\s?18)(?:[^a-z0-9]|$)`)
	// Ordinary names with "adult" in them.
	reNotAdult = regexp.MustCompile(`(?i)adult[\s_-]*(?:swim|animation|cartoons?|contemporary|hits|standards|alternative|education|learning)|young[\s_-]*adults?`)
	// Channels known by name, for playlists that file them with the rest.
	reAdultBrand = regexp.MustCompile(`(?i)\b(?:playboy(?:\s?tv)?|brazzers|hustler|penthouse|dorcel|redlight|private\s?tv|reality\s?kings|vivid\s?tv|babestation)\b`)
)

func adultName(s string) bool { return reAdult.MatchString(reNotAdult.ReplaceAllString(s, " ")) }

// isAdult reports whether a channel is marked, grouped or named as adult.
func (c *Channel) isAdult() bool {
	return c.adult || adultName(c.Group) || adultName(c.Name) || reAdultBrand.MatchString(c.Name)
}

// adultHidden reports whether adult channels are left out.
func (s *Service) adultHidden() bool { return !s.cfg.Snapshot().Metadata.AllowAdult }
