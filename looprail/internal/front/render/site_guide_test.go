package render_test

import (
	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/guidedoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
)

// The site's tests check the landing page's links against the guide, which
// guidedoc builds. guidedoc imports render, so only an external test can
// hand it to them.
func init() { render.GuidePage = guidedoc.Page }
