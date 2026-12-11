package mcpserver

import (
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

// A run that waits on any of the six kinds of request is a task that needs
// input, whose message names the request, the step it is about and the
// call that answers it.
func TestATaskNamesEachKindOfRequest(t *testing.T) {
	for _, tc := range []struct {
		req  *model.Request
		want string
	}{
		{&model.Request{ID: model.KindMigrate, Kind: model.KindMigrate}, `waits for the offer to update its files to the current spec major (migrate): call provide_looprail_input {"run_id":"r-1","id":"migrate","action":"<update|cancel>"}`},
		{&model.Request{ID: model.KindConfirm, Kind: model.KindConfirm}, `waits for the confirmation to start (confirm): call provide_looprail_input {"run_id":"r-1","id":"confirm","confirm":{"start":<true|false>,"inputs":{...}}}`},
		{&model.Request{ID: model.KindInputs, Kind: model.KindInputs}, `waits for its inputs (inputs): call provide_looprail_input {"run_id":"r-1","inputs":{...}}`},
		{&model.Request{ID: "q2", Kind: model.KindQuestion, Step: "approve"}, `waits for question q2 about step approve: call provide_looprail_input {"run_id":"r-1","id":"q2","text":"..."}`},
		{&model.Request{ID: model.KindCheckpoint, Kind: model.KindCheckpoint}, `waits for whether to continue from its checkpoint (checkpoint): call provide_looprail_input {"continue":true,"id":"checkpoint","run_id":"r-1"}`},
		{&model.Request{ID: model.KindProceed, Kind: model.KindProceed}, `waits for whether to proceed although its checkpoint no longer matches (proceed): call provide_looprail_input {"continue":true,"id":"proceed","run_id":"r-1"}`},
	} {
		state := runNeedsInput
		if tc.req.Kind == model.KindInputs {
			state = runAwaitingInputs
		}
		rv := fixture(state, supervisor.Run{}, &model.Run{Requests: []*model.Request{tc.req}})
		task := taskOf(rv, rv.state, time.Now())
		if task.Status != "input_required" || task.StatusMessage != tc.want {
			t.Errorf("%s: %s %q\nwant %q", tc.req.Kind, task.Status, task.StatusMessage, tc.want)
		}
	}
}

// A run that failed is retryable when its model holds how to resume it or
// it was interrupted, and a live or passed run never is.
func TestATaskIsRetryableFromItsCheckpoint(t *testing.T) {
	resume := func() *model.Run { return &model.Run{Resume: "looprail run --resume /r"} }
	for _, tc := range []struct {
		rv     runView
		status string
		retry  bool
	}{
		{fixture(runFailed, supervisor.Run{}, resume()), "failed", true},
		{fixture(runFailed, supervisor.Run{}, nil), "failed", false},
		{fixture(runInterrupted, supervisor.Run{}, nil), "failed", true},
		{fixture(runCancelled, supervisor.Run{}, resume()), "cancelled", true},
		{fixture(runPassed, supervisor.Run{}, resume()), "completed", false},
		{fixture(runRunning, supervisor.Run{}, nil), "working", false},
	} {
		task := taskOf(tc.rv, tc.rv.state, time.Now())
		if task.Status != tc.status || task.Meta[MetaRetryable] != tc.retry {
			t.Errorf("%s: %s, retryable %v", tc.rv.state, task.Status, task.Meta[MetaRetryable])
		}
		if task.Meta[MetaURI] != RunURI+"r-1" || task.Meta[MetaState] != tc.rv.state || task.Meta[MetaRun] != nil {
			t.Errorf("%s: _meta %v", tc.rv.state, task.Meta)
		}
	}
	if got := taskMessage(fixture(runRunning, supervisor.Run{}, nil), runRunning); !strings.HasPrefix(got, runRunning) {
		t.Errorf("a running run says %q", got)
	}
}
