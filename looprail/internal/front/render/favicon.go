package render

import (
	"embed"
	"encoding/base64"
	"encoding/json"
	"html/template"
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

// runIconFiles are the icons the live page shows in its tab while the run
// goes or waits for a person, and once it passed, failed, was cancelled or
// was interrupted: the bot's cap and eye, in another outline and colour.
//
//go:embed assets/running.svg assets/waiting.svg assets/passed.svg assets/failed.svg assets/cancelled.svg assets/interrupted.svg
var runIconFiles embed.FS

// runIconNames are the run icons, by name.
var runIconNames = []string{"running", "waiting", "passed", "failed", "cancelled", "interrupted"}

// runIcons are the run icons by name, as data URLs.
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
	icons := map[string]string{}
	for _, name := range runIconNames {
		b, err := runIconFiles.ReadFile("assets/" + name + ".svg")
		if err != nil {
			panic(err)
		}
		icons[name] = dataURL(b)
	}
	return icons
}

func dataURL(svg []byte) string {
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(svg)
}
