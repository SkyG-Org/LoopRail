package web2

import (
	"encoding/json"
	"fmt"
	"html/template"
	"regexp"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/icons"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
)

// mini is the small picture of a step kind, as the current page's
// looprail.kit.mini draws it, in the kind's fill from theme.css.
func mini(kind string, px int) template.HTML {
	k := template.HTMLEscapeString(kind)
	f := "var(--f-" + k + ")"
	var g string
	switch kind {
	case "agent":
		g = `<rect x="3" y="3" width="26" height="26" rx="4" fill="` + f + `"/><path d="M5 3H27Q29 3 29 5V10L3 7V5Q3 3 5 3z" fill="var(--f-cap)"/><circle cx="20" cy="20" r="5" fill="var(--f-eye)"/><circle cx="19.2" cy="20.8" r="2.1" fill="var(--f-pupil)"/>`
	case "shell-gate":
		g = `<path d="M6 3H26Q29 3 29 6V16C29 23 21 26 16 29C11 26 3 23 3 16V6Q3 3 6 3z" fill="` + f + `" stroke="color-mix(in srgb, ` + f + ` 55%, var(--ink))" stroke-width="1.5" stroke-linejoin="round"/><path d="M11 14.5l3.5 3.5 6.5-7" fill="none" stroke="var(--ink)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>`
	case "looprail":
		g = `<rect x="3" y="6" width="26" height="20" rx="9" fill="color-mix(in srgb, ` + f + ` 16%, var(--panel))" stroke="` + f + `" stroke-width="2" stroke-dasharray="2.5 4.5" stroke-linecap="round"/><use class="ic" href="#icon-looprail" x="9" y="9" width="14" height="14"/>`
	default:
		g = `<rect x="2" y="7" width="28" height="18" rx="9" fill="` + f + `"/><use class="ic" href="#icon-` + k + `" x="9" y="9" width="14" height="14"/>`
	}
	return template.HTML(fmt.Sprintf(`<svg class="mini k-%s" width="%d" height="%d" viewBox="0 0 32 32" aria-hidden="true">%s</svg>`, k, px, px, g))
}

var (
	clipID = regexp.MustCompile(`id="c"`)
	pupil  = regexp.MustCompile(`<circle cx="[0-9.]+" cy="[0-9.]+" r="2.05" fill="#14100c"/>`)
	eye    = regexp.MustCompile(`<circle cx="([0-9.]+)" cy="([0-9.]+)" r="4.7" fill="#fffdf7"/>`)
)

// inlineIcon is the run icon name, drawn in the page: the running bot's
// pupil circles its eye.
func inlineIcon(name string) template.HTML {
	svg := string(icons.SVG(name))
	if svg == "" {
		return ""
	}
	svg = clipID.ReplaceAllString(svg, `id="run-icon-clip"`)
	svg = strings.ReplaceAll(svg, "url(#c)", "url(#run-icon-clip)")
	svg = strings.Replace(svg, "<svg ", `<svg class="runicon" width="44" height="44" aria-hidden="true" `, 1)
	if name == icons.Running {
		if m := eye.FindStringSubmatch(svg); m != nil {
			spin := fmt.Sprintf(`<animateTransform attributeName="transform" type="rotate" from="0 %s %s" to="360 %s %s" dur="2.4s" repeatCount="indefinite"/>`, m[1], m[2], m[1], m[2])
			svg = pupil.ReplaceAllStringFunc(svg, func(c string) string { return strings.TrimSuffix(c, "/>") + ">" + spin + "</circle>" })
		}
	}
	return template.HTML(svg)
}

// runIcon is the run icon name as a data URL, for the tab.
func runIcon(name string) string { return render.RunIcon(name) }

// textOf is a value as a line of text: a string as it is, anything else
// as JSON.
func textOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
