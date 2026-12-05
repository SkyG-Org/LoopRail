package render

import (
	"net/url"
	"testing"
)

// Every node of the Line view of the live page carries its node key and
// loop, finds its element back or the nearest one drawn, and opens with the
// right detail, as testdata/live-nodes.js checks.
func TestLiveNodes(t *testing.T) {
	browserTest(t)
	liveScenario(t, "rows.toml", "live-nodes.js")
}

// The page opened at ?node=<loop path>, as the simple page's "See … on the
// Line" links to it, opens that node's detail once the run's steps came,
// as testdata/live-node-param.js checks.
func TestLiveOpensTheNodeOfItsAddress(t *testing.T) {
	browserTest(t)
	file := liveFile(t, "rows.toml", "live-node-param.js")
	browse(t, "1440,1000", "file://"+file+"?node="+url.QueryEscape("region@1[0]/zones"))
}
