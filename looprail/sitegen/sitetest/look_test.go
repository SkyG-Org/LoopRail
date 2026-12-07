package sitetest

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	rootBlock  = regexp.MustCompile(`(?s):root \{(.*?)\}`)
	customProp = regexp.MustCompile(`(--[\w-]+):\s*([^;]+);`)
	keyframes  = regexp.MustCompile(`@keyframes ([\w-]+) (\{(?:[^{}]|\{[^{}]*\})*\})`)
	iconSymbol = regexp.MustCompile(`(?s)<symbol id="(icon-[^"]+)"[^>]*>.*?</symbol>`)
	iconLink   = regexp.MustCompile(`<link\s+rel="icon"\s+href="data:image/svg\+xml;base64,([^"]+)"`)

	whitespace  = regexp.MustCompile(`\s+`)
	cssGap      = regexp.MustCompile(`\s*([{};(),])\s*`)
	leadingZero = regexp.MustCompile(`(^|[^\d.])0\.(\d)`)
	tagGap      = regexp.MustCompile(`>\s+<`)
	selfClose   = regexp.MustCompile(`\s*/>`)
)

// css is a piece of CSS as written in any of the ways the site's and
// render's formatters write it: the spaces around punctuation, the last
// semicolon of a block and the zero before a decimal point left out.
func css(s string) string {
	s = cssGap.ReplaceAllString(whitespace.ReplaceAllString(strings.TrimSpace(s), " "), "$1")
	return leadingZero.ReplaceAllString(strings.ReplaceAll(s, ";}", "}"), "$1.$2")
}

// markup is a piece of SVG as written in any of the ways the site's and
// render's formatters write it: the spaces between tags and before a /> left
// out.
func markup(s string) string {
	s = whitespace.ReplaceAllString(strings.TrimSpace(s), " ")
	return selfClose.ReplaceAllString(tagGap.ReplaceAllString(s, "><"), "/>")
}

// renderAsset is the text of render's assets/name, the compiled scripts of
// assets/gen/ included, which go generate writes.
func renderAsset(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(Root(t), "looprail", "internal", "front", "render", "assets", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// reusedKeyframes are the keyframes of render's each page still reuses.
var reusedKeyframes = map[string][]string{
	"index.html":            {"drift", "rl-pulse", "live-pulse", "rail-r", "rail-flash"},
	"docs/index.html":       {"drift", "rl-pulse", "live-pulse", "rail-r", "rail-flash"},
	"cheatsheet/index.html": {"rail-flash"},
}

// Every page shares its look with render, so the site cannot drift from a
// page looprail render wrote: every custom property it sets that render
// sets too has render's value, every keyframes it shares with render are
// render's, each icon it draws is render's, and its favicon is render's.
// Each page sets some of render's custom properties, and reuses the
// keyframes reusedKeyframes names.
func TestEveryPageSharesRendersLook(t *testing.T) {
	t.Parallel()
	props, frames := map[string]string{}, map[string]string{}
	files, err := filepath.Glob(filepath.Join(Root(t), "looprail", "internal", "front", "render", "assets", "css", "*.css"))
	if err != nil || len(files) == 0 {
		t.Fatalf("render has no styles: %v", err)
	}
	for _, file := range files {
		style := renderAsset(t, "css/"+filepath.Base(file))
		for _, block := range rootBlock.FindAllStringSubmatch(style, -1) {
			for _, m := range customProp.FindAllStringSubmatch(block[1], -1) {
				props[m[1]] = css(m[2])
			}
		}
		for _, m := range keyframes.FindAllStringSubmatch(style, -1) {
			frames[m[1]] = css(m[2])
		}
	}
	icons := map[string]string{}
	for _, m := range iconSymbol.FindAllStringSubmatch(renderAsset(t, "page.html.tmpl"), -1) {
		icons[m[1]] = markup(m[0])
	}
	favicon := renderAsset(t, "favicon.svg")

	out := Build(t, "")
	for _, name := range Pages {
		page := Page(t, out, name)
		t.Run(name, func(t *testing.T) {
			shared := 0
			for _, block := range rootBlock.FindAllStringSubmatch(page, -1) {
				for _, m := range customProp.FindAllStringSubmatch(block[1], -1) {
					if want, ok := props[m[1]]; ok {
						shared++
						if css(m[2]) != want {
							t.Errorf("the page sets %s to %s, render to %s", m[1], css(m[2]), want)
						}
					}
				}
			}
			if shared == 0 {
				t.Error("the page sets none of render's custom properties")
			}
			for _, m := range keyframes.FindAllStringSubmatch(page, -1) {
				if want, ok := frames[m[1]]; ok && css(m[2]) != want {
					t.Errorf("the page's @keyframes %s is %s, render's %s", m[1], css(m[2]), want)
				}
			}
			for _, frame := range reusedKeyframes[name] {
				if !strings.Contains(page, "@keyframes "+frame+" ") {
					t.Errorf("the page does not reuse render's @keyframes %s", frame)
				}
			}
			for _, m := range iconSymbol.FindAllStringSubmatch(page, -1) {
				if want, ok := icons[m[1]]; !ok || markup(m[0]) != want {
					t.Errorf("the page's %s is not render's: %s", m[1], markup(m[0]))
				}
			}
			m := iconLink.FindStringSubmatch(page)
			if m == nil {
				t.Fatal("the page has no data: favicon")
			}
			icon, err := base64.StdEncoding.DecodeString(m[1])
			if err != nil {
				t.Fatal(err)
			}
			if string(icon) != favicon {
				t.Error("the page's favicon is not render's assets/favicon.svg")
			}
		})
	}
}

// Home draws the step kinds with its own copy of render's kit, esc and mini
// in site/static/landing/landing.js, so a kind looks the same on Home as on
// a page looprail render wrote. testdata/kit.js, run by node, checks that the
// copy draws every kind either names, at each size, and escapes each text as
// render's compiled escape.js and kit.js do.
func TestHomeDrawsKindsAsRendersKit(t *testing.T) {
	t.Parallel()
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node not found; nix develop provides it")
		}
		t.Skip("node not found; run the test in nix develop")
	}
	gen := filepath.Join(Root(t), "looprail", "internal", "front", "render", "assets", "gen", "common")
	landing := filepath.Join(Root(t), "site", "static", "landing", "landing.js")
	out, err := exec.Command(node, filepath.Join("testdata", "kit.js"), filepath.Join(gen, "escape.js"), filepath.Join(gen, "kit.js"), landing).CombinedOutput()
	if err != nil {
		t.Fatalf("Home's kit is not render's: %v\n%s", err, out)
	}
}

// The mock on Home tags its Trail's records as the run page's Trail does.
func TestHomesTrailTagsAreTheRunPages(t *testing.T) {
	t.Parallel()
	table := regexp.MustCompile(`\bTAGS = \{([^}]*)\}`).FindStringSubmatch(renderAsset(t, "gen/expert/trail/live-trail.js"))
	if table == nil {
		t.Fatal("render's compiled live-trail.js has no TAGS")
	}
	tags := map[string]bool{"$": true, "tool": true}
	for _, m := range regexp.MustCompile(`\w+: '([^']+)'`).FindAllStringSubmatch(table[1], -1) {
		tags[m[1]] = true
	}
	used := regexp.MustCompile(`rec\('[\w-]+', '([^']+)'`).FindAllStringSubmatch(Page(t, Build(t, ""), "index.html"), -1)
	if len(used) == 0 {
		t.Fatal("Home's mock records nothing")
	}
	for _, m := range used {
		if !tags[m[1]] {
			t.Errorf("Home's mock tags a record %q, which the run page never shows", m[1])
		}
	}
}
