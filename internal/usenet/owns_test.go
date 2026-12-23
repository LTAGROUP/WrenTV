package usenet

import "testing"

// The key is added to links an indexer owns, so only its own site counts.
func TestOwnsOnlyItsOwnHost(t *testing.T) {
	for _, c := range []struct {
		ix, link string
		want     bool
	}{
		{"https://api.indexer.test/api", "https://indexer.test/get?id=1", true},
		{"https://indexer.test/api", "https://www.indexer.test/get?id=1", true},
		{"https://indexer.test/api", "https://dl.indexer.test/get", true},
		{"https://indexer.test/api", "https://notindexer.test/get", false},
		{"https://api.test/api", "https://any.test/get", false},
		{"https://one.co.uk/api", "https://two.co.uk/get", false},
		{"http://192.168.1.5/api", "http://9.9.1.5/get", false},
		{"http://192.168.1.5/api", "http://192.168.1.5/get", true},
	} {
		if got := (Indexer{URL: c.ix}).Owns(c.link); got != c.want {
			t.Errorf("%s owns %s = %v, want %v", c.ix, c.link, got, c.want)
		}
	}
}
