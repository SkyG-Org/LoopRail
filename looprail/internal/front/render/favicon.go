package render

import (
	_ "embed"
	"encoding/base64"
	"html/template"
)

// faviconSVG is the page's agent bot, as kit.js draws it in lists and
// chips.
//
//go:embed assets/favicon.svg
var faviconSVG []byte

// Favicon is the icon of every page looprail renders, as a data URL: the
// run page's content policy loads images from data: only.
var Favicon = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(faviconSVG)

// Favicon is the page's icon, typed so the template keeps the data URL.
func (*doc) Favicon() template.URL { return template.URL(Favicon) }
