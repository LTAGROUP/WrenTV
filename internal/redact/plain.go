package redact

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/url"
	"syscall"
)

// Plain says why a connection failed the way a person would. Anything that
// isn't a connection failure keeps its own words, without secrets.
func Plain(err error) string {
	if err == nil {
		return ""
	}
	host := "The other end"
	var ue *url.Error
	var he *hostError
	var op *net.OpError
	if errors.As(err, &he) {
		host = he.host
	} else if errors.As(err, &ue) {
		if u, perr := url.Parse(ue.URL); perr == nil && u.Host != "" {
			host = u.Host
		}
	} else if errors.As(err, &op) && op.Addr != nil {
		host = op.Addr.String()
	}
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var name x509.HostnameError
	var timeout net.Error
	switch {
	case errors.As(err, &dns) && dns.IsNotFound:
		return "Couldn't find " + dns.Name + ". Check the address for typos."
	case errors.As(err, &dns):
		return "Couldn't look up " + dns.Name + ". Check this server's internet connection."
	case errors.Is(err, syscall.ECONNREFUSED):
		return "Nothing is answering at " + host + ". Check the address and port, and that it's running."
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "Can't reach " + host + " from this server's network."
	case errors.As(err, &name):
		return "The security certificate at " + host + " is for a different address."
	case errors.As(err, &cert):
		return "The security certificate at " + host + " isn't trusted."
	case errors.As(err, &record):
		return host + " doesn't use a secure connection on that port. Try the other port, or turn encryption off."
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return host + " took too long to answer."
	case errors.Is(err, syscall.ECONNRESET):
		return host + " closed the connection."
	}
	return URL(err).Error()
}
