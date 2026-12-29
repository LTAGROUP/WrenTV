package tmdb

import (
	"context"
	"net/url"
)

// PersonRef is a person as a search finds them.
type PersonRef struct {
	ID                 int    `json:"id"`
	Name               string `json:"name"`
	ProfilePath        string `json:"profile_path"`
	KnownForDepartment string `json:"known_for_department"`
}

// SearchPeople finds actors, directors and crew by name.
func (c *Client) SearchPeople(ctx context.Context, query string) ([]PersonRef, error) {
	var r struct {
		Results []PersonRef `json:"results"`
	}
	err := c.get(ctx, "/search/person", url.Values{"query": {query}, "include_adult": {c.includeAdult(ctx)}}, extrasTTL, &r)
	return r.Results, err
}
