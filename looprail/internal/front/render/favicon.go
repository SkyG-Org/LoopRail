package render

import (
	"embed"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"math"
	"regexp"
	"strconv"
	"strings"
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

// runFrameSVGs are the frames the live page steps its tab's icon through,
// by the icon they move: running while the run goes, the bot's pupil
// circling its eye, and waiting while a request is open, the bot looking
// out, shrinking twice and blinking. Each frame keeps its icon's outline
// and colour, so any one of them tells the state.
var runFrameSVGs = map[string][]string{
	"running": runningFrames(readRunIcon("running")),
	"waiting": waitingFrames(readRunIcon("waiting")),
}

// runIconsJS hands the live page its run icons, as window.looprailIcons,
// and their frames as data URLs, as window.looprailFrames, before live.js
// reads them.
var runIconsJS = func() string {
	icons, err := json.Marshal(runIcons)
	if err != nil {
		panic(err)
	}
	urls := map[string][]string{}
	for name, svgs := range runFrameSVGs {
		for _, svg := range svgs {
			urls[name] = append(urls[name], dataURL([]byte(svg)))
		}
	}
	frames, err := json.Marshal(urls)
	if err != nil {
		panic(err)
	}
	return "window.looprailIcons = " + string(icons) + ";\nwindow.looprailFrames = " + string(frames) + ";\n"
}()

func loadRunIcons() map[string]string {
	icons := map[string]string{}
	for _, name := range runIconNames {
		icons[name] = dataURL([]byte(readRunIcon(name)))
	}
	return icons
}

func readRunIcon(name string) string {
	b, err := runIconFiles.ReadFile("assets/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return string(b)
}

// eyeOf and pupilOf find a run icon's eye and its pupil.
var (
	eyeOf   = regexp.MustCompile(`<circle cx="([0-9.]+)" cy="([0-9.]+)" r="4.7" fill="#fffdf7"/>`)
	pupilOf = regexp.MustCompile(`<circle cx="[0-9.]+" cy="[0-9.]+" r="2.05" fill="#14100c"/>`)
)

// lookAt draws a run icon with its pupil at x, y of where its eye is.
func lookAt(svg string, x, y func(ex, ey float64) float64) string {
	svg = strings.TrimSpace(svg)
	eye, at := eyeOf.FindStringSubmatch(svg), pupilOf.FindStringIndex(svg)
	if eye == nil || at == nil {
		panic("a run icon has no eye or no pupil")
	}
	ex, _ := strconv.ParseFloat(eye[1], 64)
	ey, _ := strconv.ParseFloat(eye[2], 64)
	return svg[:at[0]] + pupil(x(ex, ey), y(ex, ey)) + svg[at[1]:]
}

func pupil(x, y float64) string {
	return `<circle cx="` + num(x) + `" cy="` + num(y) + `" r="2.05" fill="#14100c"/>`
}

// runningFrames are 8 frames of the running icon, its pupil an eighth
// turn further round its eye each frame, from the top, clockwise.
func runningFrames(svg string) []string {
	frames := make([]string, 8)
	for i := range frames {
		a := float64(i)/8*2*math.Pi - math.Pi/2
		frames[i] = lookAt(svg,
			func(ex, _ float64) float64 { return ex + 2.3*math.Cos(a) },
			func(_, ey float64) float64 { return ey + 2.3*math.Sin(a) })
	}
	return frames
}

// waitingFrames are 8 frames of the waiting icon, its pupil in the middle
// of its eye, looking out: the bot shrinks in frames 1 and 3, as a knock,
// and its eye closes in frame 6.
func waitingFrames(svg string) []string {
	look := lookAt(svg,
		func(ex, _ float64) float64 { return ex },
		func(_, ey float64) float64 { return ey })
	eye := eyeOf.FindStringSubmatch(look)
	shut := `<ellipse cx="` + eye[1] + `" cy="` + eye[2] + `" rx="4.7" ry="0.56" fill="#fffdf7"/>`
	blink := pupilOf.ReplaceAllString(strings.Replace(look, eye[0], shut, 1), "")
	body := strings.Index(look, "</defs>") + len("</defs>")
	knock := look[:body] + `<g transform="translate(16 16) scale(.82) translate(-16 -16)">` +
		strings.TrimSuffix(look[body:], "</svg>") + "</g></svg>"
	return []string{look, knock, look, knock, look, look, blink, look}
}

func num(x float64) string { return strconv.FormatFloat(math.Round(x*100)/100, 'f', -1, 64) }

func dataURL(svg []byte) string {
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(svg)
}
