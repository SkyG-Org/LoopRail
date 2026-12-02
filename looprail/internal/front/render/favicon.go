package render

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"html/template"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/icons"
)

// faviconSVG is the page's agent bot, as kit.js draws it in lists and
// chips.
//
//go:embed assets/favicon.svg
var faviconSVG []byte

// Favicon is the icon of every page looprail renders, as a data URL: the
// run page's content policy loads images from data: only.
var Favicon = dataURL(faviconSVG)

// Favicon is the page's icon, typed so the template keeps the data URL.
func (*doc) Favicon() template.URL { return template.URL(Favicon) }

// runIcons are the four run icons the live page shows in its tab, by name,
// as data URLs.
var runIcons = loadRunIcons()

// runIconsJS hands the live page its run icons, as window.looprailIcons,
// before live.js reads them.
var runIconsJS = func() string {
	b, err := json.Marshal(runIcons)
	if err != nil {
		panic(err)
	}
	return "window.looprailIcons = " + string(b) + ";\n"
}()

func loadRunIcons() map[string]string {
	run := map[string]string{}
	for _, name := range icons.Names {
		run[name] = dataURL(icons.SVG(name))
	}
	return run
}

func dataURL(svg []byte) string {
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(svg)
}
