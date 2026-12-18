package render

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// themeBlock is one block of theme.css that sets colours, by its selector:
// each token's value in the light and the dark mode.
type themeBlock struct {
	selector string
	light    map[string]string
	dark     map[string]string
}

var (
	themeBlocks = regexp.MustCompile(`(?s)\n(:root(?:\[data-(?:palette|vision)="[a-z-]+"\])?) \{\n(.*?)\n\}`)
	lightDark   = regexp.MustCompile(`^light-dark\((.*), (.*)\)$`)
)

// readThemeBlocks are theme.css's :root block, the style autumn, and each
// block of another style or of a colour-vision correction, in order.
func readThemeBlocks(t *testing.T) []themeBlock {
	t.Helper()
	css, err := assetFiles.ReadFile("assets/css/theme.css")
	if err != nil {
		t.Fatal(err)
	}
	var out []themeBlock
	for _, m := range themeBlocks.FindAllStringSubmatch(string(css), -1) {
		b := themeBlock{selector: m[1], light: map[string]string{}, dark: map[string]string{}}
		for _, decl := range strings.Split(m[2], ";") {
			name, value, ok := strings.Cut(strings.TrimSpace(decl), ":")
			if !ok || !strings.HasPrefix(name, "--") {
				continue
			}
			value = strings.TrimSpace(value)
			if lm := lightDark.FindStringSubmatch(value); lm != nil {
				b.light[name], b.dark[name] = lm[1], lm[2]
			} else {
				b.light[name], b.dark[name] = value, value
			}
		}
		out = append(out, b)
	}
	return out
}

// The names the live page's sheets give autumn, which each other style
// sets in theme.css.
var liveTokens = []string{"--st-pending", "--st-running", "--st-asking", "--st-passed", "--st-failed", "--st-skipped", "--st-waiting",
	"--sat", "--on-sat", "--end-passed", "--end-cancelled", "--on-end", "--track-done"}

// The kinds, as their --k-* and --f-* name them.
var themeKinds = []string{"shell", "shell-gate", "agent", "agent-gate", "decision-model", "human", "api", "mcp", "looprail", "wait", "inputs", "script"}

// Each style sets every colour autumn has, and the state, end and track
// colours of the live page; each correction sets the kinds' colours and
// the three state colours, and aliases the rest to them.
func TestEachStyleSetsEveryColour(t *testing.T) {
	blocks := readThemeBlocks(t)
	if len(blocks) != 1+10+3 || blocks[0].selector != ":root" {
		t.Fatalf("theme.css has the blocks %v", selectors(blocks))
	}
	var want []string
	for name := range blocks[0].light {
		if name != "--mono" && name != "--sans" {
			want = append(want, name)
		}
	}
	want = append(want, liveTokens...)
	slices.Sort(want)
	for _, b := range blocks[1:11] {
		if !strings.HasPrefix(b.selector, ":root[data-palette=") {
			t.Fatalf("%s comes among the styles", b.selector)
		}
		var got []string
		for name := range b.light {
			got = append(got, name)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s sets %v, want %v", b.selector, got, want)
		}
	}
	for _, b := range blocks[11:] {
		if !strings.HasPrefix(b.selector, ":root[data-vision=") {
			t.Fatalf("%s comes among the corrections", b.selector)
		}
		for _, k := range themeKinds {
			if _, ok := b.light["--k-"+k]; !ok {
				t.Errorf("%s sets no --k-%s", b.selector, k)
			}
			if _, ok := b.light["--f-"+k]; !ok {
				t.Errorf("%s sets no --f-%s", b.selector, k)
			}
		}
		for name, alias := range map[string]string{"--fail": "var(--st-failed)", "--end-passed": "var(--st-running)", "--st-waiting": "var(--k-wait)", "--f-knob": "var(--f-shell)", "--sat": "var(--st-asking)"} {
			if b.light[name] != alias {
				t.Errorf("%s sets %s to %q, want %s", b.selector, name, b.light[name], alias)
			}
		}
	}
}

func selectors(blocks []themeBlock) []string {
	out := make([]string, len(blocks))
	for i, b := range blocks {
		out[i] = b.selector
	}
	return out
}

// Every style, in light and in dark, keeps the body text at 4.5:1 or more
// on the page, a panel and a card. With each colour-vision correction on,
// over every style in both modes, the closest pair of the kinds' fills, as
// that vision sees them (Machado 2009, severity 1), is at least 10 apart
// in OKLab (ΔE×100), and the closest pair of their text colours at least 7.
func TestTheStylesReadAndTheCorrectionsKeepTheKindsApart(t *testing.T) {
	blocks := readThemeBlocks(t)
	styles, visions := blocks[:11], blocks[11:]
	for _, s := range styles {
		for _, mode := range []string{"light", "dark"} {
			tokens := s.light
			if mode == "dark" {
				tokens = s.dark
			}
			fg := hexColour(t, s.selector, tokens["--fg"])
			for _, ground := range []string{"--bg", "--panel", "--card"} {
				if r := contrast(fg, hexColour(t, s.selector, tokens[ground])); r < 4.5 {
					t.Errorf("%s in %s: the text reads at %.2f:1 on %s", s.selector, mode, r, ground)
				}
			}
		}
	}
	for _, v := range visions {
		sim := visionMatrix[strings.TrimSuffix(strings.TrimPrefix(v.selector, `:root[data-vision="`), `"]`)]
		if sim == nil {
			t.Fatalf("%s is no colour vision the test simulates", v.selector)
		}
		for _, s := range styles {
			for _, mode := range []string{"light", "dark"} {
				over := func(name string) string {
					if mode == "light" {
						if c, ok := v.light[name]; ok {
							return c
						}
						return s.light[name]
					}
					if c, ok := v.dark[name]; ok {
						return c
					}
					return s.dark[name]
				}
				closest := func(prefix string) (float64, string) {
					best, pair := math.Inf(1), ""
					for i, a := range themeKinds {
						for _, b := range themeKinds[i+1:] {
							d := oklabDistance(sim, hexColour(t, v.selector, over(prefix+a)), hexColour(t, v.selector, over(prefix+b)))
							if d < best {
								best, pair = d, a+" and "+b
							}
						}
					}
					return best, pair
				}
				if d, pair := closest("--f-"); d < 10 {
					t.Errorf("%s over %s in %s: the fills of %s are %.1f apart", v.selector, s.selector, mode, pair, d)
				}
				if d, pair := closest("--k-"); d < 7 {
					t.Errorf("%s over %s in %s: the text colours of %s are %.1f apart", v.selector, s.selector, mode, pair, d)
				}
			}
		}
	}
}

// hexColour is the sRGB colour #rrggbb, each channel 0 to 1.
func hexColour(t *testing.T, where, hex string) [3]float64 {
	t.Helper()
	if len(hex) != 7 || hex[0] != '#' {
		t.Fatalf("%s: %q is no #rrggbb colour", where, hex)
	}
	var c [3]float64
	for i := range c {
		n, err := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		if err != nil {
			t.Fatalf("%s: %q: %v", where, hex, err)
		}
		c[i] = float64(n) / 255
	}
	return c
}

// linear is an sRGB channel without its gamma.
func linear(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

// contrast is the WCAG contrast ratio of a and b.
func contrast(a, b [3]float64) float64 {
	lum := func(c [3]float64) float64 { return 0.2126*linear(c[0]) + 0.7152*linear(c[1]) + 0.0722*linear(c[2]) }
	x, y := lum(a), lum(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// visionMatrix is how each colour vision sees linear sRGB: Machado,
// Oliveira and Fernandes 2009, at severity 1.
var visionMatrix = map[string]*[3][3]float64{
	"protanopia":   {{0.152286, 1.052583, -0.204868}, {0.114503, 0.786281, 0.099216}, {-0.003882, -0.048116, 1.051998}},
	"deuteranopia": {{0.367322, 0.860646, -0.227968}, {0.280085, 0.672501, 0.047413}, {-0.01182, 0.04294, 0.968881}},
	"tritanopia":   {{1.255528, -0.076749, -0.178779}, {-0.078411, 0.930809, 0.147602}, {0.004733, 0.691367, 0.3039}},
}

// oklabDistance is how far apart a and b are in OKLab, ×100, as the vision
// m sees them.
func oklabDistance(m *[3][3]float64, a, b [3]float64) float64 {
	x, y := oklab(m, a), oklab(m, b)
	return 100 * math.Sqrt((x[0]-y[0])*(x[0]-y[0])+(x[1]-y[1])*(x[1]-y[1])+(x[2]-y[2])*(x[2]-y[2]))
}

// oklab is c in OKLab, as the vision m sees it.
func oklab(m *[3][3]float64, c [3]float64) [3]float64 {
	var lin, seen [3]float64
	for i := range c {
		lin[i] = linear(c[i])
	}
	for i := range seen {
		seen[i] = min(1, max(0, m[i][0]*lin[0]+m[i][1]*lin[1]+m[i][2]*lin[2]))
	}
	r, g, b := seen[0], seen[1], seen[2]
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	mm := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return [3]float64{
		0.2104542553*l + 0.7936177850*mm - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*mm + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*mm - 0.8086757660*s,
	}
}
