// Package redact keeps secrets in request URLs out of error messages.
package redact

import (
	"errors"
	"fmt"
	"net/url"
)

// URL reduces the address in a failed request's error to its host: API keys
// travel in query strings and paths, and these errors reach logs and viewers.
func URL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		host := "the server"
		if u, perr := url.Parse(ue.URL); perr == nil && u.Host != "" {
			host = u.Host
		}
		return fmt.Errorf("%s %s: %w", ue.Op, host, ue.Err)
	}
	return err
}
