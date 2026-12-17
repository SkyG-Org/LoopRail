// Package httpx holds what looprail's HTTP clients share. It imports
// nothing of looprail.
package httpx

import "net/http"

// NoRedirects hands a redirect back as the answer: a request goes only
// where it was meant for. Following one would send its headers, which may
// hold secrets, and its body to another host.
func NoRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
