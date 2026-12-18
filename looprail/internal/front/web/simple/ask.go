package simple

import (
	"slices"
	"strconv"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// The page answers no request on the server. Every request, agent
// question, failure, sign-in to MCP servers or agent harnesses and offer
// to update the files is answered in the
// Expert page's modals, which the page carries and builds from the run's
// events in the browser (../../ts/expert/requests/live-requests.ts and the
// scripts beside it): they draw the "needs you" rows in #requests, and the
// Steps panel's row of a pinned step's open request opens its modal, as a
// .lv-answer button of ../../ts/expert/detail/live-detail.ts does.

// Asking is the open request of a pinned step, as the Steps panel's row
// shows it: what it asks, or the failed step's error, and the path and
// item the row opens the request's modal by.
type Asking struct {
	Path, Item string
	Words      string
	Fail       bool
}

// asking is the row of the open request r, nil for none.
func asking(r *model.Request) *Asking {
	if r == nil {
		return nil
	}
	a := &Asking{Path: r.Path, Fail: r.Failure != nil, Words: text.Clip(firstPlain(r.Ask), 160)}
	if r.Item != nil {
		a.Item = strconv.Itoa(*r.Item)
	}
	if f := r.Failure; f != nil {
		a.Words = text.Clip(firstPlain(f.Error), 160)
		if a.Words == "" {
			a.Words = text.Clip(firstPlain(f.Summary), 160)
		}
	}
	return a
}

// find is the step of the tree whose event name is key, and the way down
// to it.
func (b *builder) find(key string) (*progress.Node, []progress.Link) {
	if key == "" {
		return nil, nil
	}
	var found *progress.Node
	var way []progress.Link
	var look func(f *progress.Frame, chain []progress.Link)
	look = func(f *progress.Frame, chain []progress.Link) {
		for _, n := range f.Nodes {
			if found != nil {
				return
			}
			if n.Key == key {
				found, way = n, chain
				return
			}
			if n.Frame != nil && (len(n.Items) <= 1) {
				var it *progress.Item
				if len(n.Items) == 1 {
					it = n.Items[0]
				}
				look(n.Frame, append(slices.Clone(chain), progress.Link{Node: n, Item: it}))
			}
			if len(n.Items) > 1 {
				for _, it := range n.Items {
					if it.Frame != nil {
						look(it.Frame, append(slices.Clone(chain), progress.Link{Node: n, Item: it}))
					}
				}
			}
		}
	}
	look(b.root, nil)
	return found, way
}
