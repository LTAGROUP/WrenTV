package tmdb

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// TMDB marks adult titles and people, and leaves adult titles out of
// searches unless asked, but still returns them in credits, lists,
// collections and by id. Every answer passes through here, so a new call
// can't forget to leave them out. Answers are cached whole: changing the
// setting takes effect at once.

// ErrAdult is an adult title asked for while they're turned off.
var ErrAdult = fmt.Errorf("%w: adult content is turned off on this server", ErrNotFound)

type adultKey struct{}

// WithAdult overrides the server's setting for ctx's lookups. Matching files
// and saving lists need to know what is adult in order to hide it.
func WithAdult(ctx context.Context, allow bool) context.Context {
	return context.WithValue(ctx, adultKey{}, allow)
}

// AdultOverride is what WithAdult set on ctx, if anything.
func AdultOverride(ctx context.Context) (allow, set bool) {
	allow, set = ctx.Value(adultKey{}).(bool)
	return allow, set
}

func (c *Client) adultAllowed(ctx context.Context) bool {
	if v, ok := AdultOverride(ctx); ok {
		return v
	}
	return c.AllowAdult != nil && c.AllowAdult()
}

// includeAdult is the search parameter for ctx.
func (c *Client) includeAdult(ctx context.Context) string {
	return strconv.FormatBool(c.adultAllowed(ctx))
}

// withoutAdult is an answer to path with adult titles and people left out,
// or ErrAdult when it's about nothing else.
func withoutAdult(path string, body []byte) ([]byte, error) {
	if !bytes.Contains(body, []byte(`"adult":true`)) && !bytes.Contains(body, []byte(`"adult": true`)) {
		return body, nil
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	top, _ := v.(map[string]any)
	if top["adult"] == true && (strings.HasPrefix(path, "/movie/") || strings.HasPrefix(path, "/tv/")) {
		return nil, ErrAdult
	}
	v = dropAdult(v, "")
	if parts, ok := top["parts"].([]any); ok && len(parts) == 0 {
		return nil, ErrAdult // a collection of nothing else
	}
	return json.Marshal(v)
}

// dropAdult removes adult entries from every list in v. key is the field v is in.
func dropAdult(v any, key string) any {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			x[k] = dropAdult(child, k)
		}
	case []any:
		out := make([]any, 0, len(x))
		for _, e := range x {
			if m, ok := e.(map[string]any); ok && m["adult"] == true && !credited(m, key) {
				continue
			}
			out = append(out, dropAdult(e, ""))
		}
		return out
	}
	return v
}

// credited is a person in a title's credits. Someone who also makes adult
// films stays in the cast of an ordinary one.
func credited(m map[string]any, key string) bool {
	_, person := m["known_for_department"]
	return person && (key == "cast" || key == "crew" || key == "guest_stars")
}
