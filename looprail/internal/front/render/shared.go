package render

import (
	"html/template"
	"regexp"
	"strings"
)

// The simple page of a run, front/web/simple, draws with this page's palette,
// state colours, kind shapes, icon sprite and saved theme, so the two
// never drift apart.

// rootBlocks are the :root blocks of a style sheet, which hold its
// colours.
var rootBlocks = regexp.MustCompile(`(?s):root \{.*?\n\}`)

// Tokens are the colours of the pages: theme.css whole, the kind shapes of
// shapes.css, and the state and end colours of live.css.
func Tokens() template.CSS {
	read := func(name string) string {
		b, err := assetFiles.ReadFile("assets/css/" + name)
		if err != nil {
			panic(err)
		}
		return string(b)
	}
	parts := []string{read("theme.css"), read("shapes.css")}
	parts = append(parts, rootBlocks.FindAllString(read("live.css"), -1)...)
	return template.CSS(strings.Join(parts, "\n"))
}

// sprite is the page's sprite of kind icons, as its template holds it.
var sprite = regexp.MustCompile(`(?s)<svg class="sprite".*?</svg>`)

// Sprite is the sprite of kind icons the pages draw a kind's icon from, by
// #icon-<kind>.
func Sprite() template.HTML {
	return template.HTML(sprite.FindString(pageAssets.Template))
}

// ThemeHead is the script that applies a saved theme before a page paints.
func ThemeHead() template.JS { return template.JS(pageAssets.ThemeJS) }

// RunIcon is the run icon name, as front/icons names them, as a data URL.
func RunIcon(name string) string { return runIcons[name] }

// JSONStyle is json.css, which draws the values render.JSON and
// looprail.json draw, for a page that carries no other style of these.
func JSONStyle() template.CSS { return template.CSS(pageAssets.JSONCSS) }

// JSONScript is the scripts looprail.json needs, which wire the trees
// render.JSON draws and draw them on a page of its own, such as the MCP
// app.
func JSONScript() string { return pageAssets.JSONJS }

// headerStyles are the sheets of the run's one header, which both pages
// carry: the Expert page among its page and live sheets. pageswitch.css,
// the selector of the views, is a page sheet, which a page looprail
// render wrote carries too.
var headerStyles = []string{"live.css", "live-control.css", "live-retitle.css", "pageswitch.css", "live-header.css"}

// HeaderStyle is the style of the run's one header, as the Expert page
// draws it, for the Simple page: the run bar, the identity line and its
// chips, the controls, the title field, the selector of the views, the
// inputs and the status bar.
func HeaderStyle() template.CSS {
	parts := make([]string, len(headerStyles))
	for i, name := range headerStyles {
		b, err := assetFiles.ReadFile("assets/css/" + name)
		if err != nil {
			panic(err)
		}
		parts[i] = string(b)
	}
	return template.CSS(strings.Join(parts, "\n"))
}

// SimpleScript is what the Simple page carries of the live page's
// scripts, after the shared modules of ../ts/common/ it carries itself:
// markdown-it, and the scripts that draw the Expert page's requests,
// failures and the offer to update the files, its controls and Stop, the
// Release… and Fail… of a wait on until.signal, its
// Outputs and its Ask Operator view, from the run's events. One copy of
// each serves both pages.
func SimpleScript() string { return pageAssets.SimpleJS }

// SimpleStyle is the style of what SimpleScript draws on the Simple page:
// the modal shell, the requests and their modals, the Outputs modal and
// the Ask Operator view.
func SimpleStyle() template.CSS { return template.CSS(pageAssets.SimpleCSS) }
