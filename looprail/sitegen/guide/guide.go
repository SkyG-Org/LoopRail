// Package guide builds the body of the site's spec page, guide/index.html,
// which site/templates/guide/body.html shows as {{.Guide}}.
package guide

import "html/template"

// Body is the spec page's body. The site's build highlights its
// <pre><code class="language-x"> blocks.
func Body() (template.HTML, error) {
	return `<section class="stub"><h1>Spec</h1><p>The spec of the looprail file format goes here.</p></section>`, nil
}
