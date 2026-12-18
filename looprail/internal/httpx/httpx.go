// Package httpx holds what looprail's HTTP clients share. It imports
// nothing of looprail.
package httpx

import (
	"net"
	"net/http"
)

// NoRedirects hands a redirect back as the answer: a request goes only
// where it was meant for. Following one would send its headers, which may
// hold secrets, and its body to another host.
func NoRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// Loopback reports whether host, an IP or a name, stays on this machine.
func Loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
