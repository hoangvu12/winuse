package cli

// wait's command line (desktop-parity ticket 03): the pause, the window
// wait and the element waits, beside the Page waits page_test.go covers.

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hoangvu12/winuse/internal/protocol"
)

func TestParseWaitCommand(t *testing.T) {
	five := 5
	cases := []struct {
		args []string
		want protocol.WaitArgs
	}{
		{[]string{"101", "change", "--until", "name:Stop", "gone", "--quiet", "500", "--timeout", "25"}, protocol.WaitArgs{Window: "101", For: "change", Until: "gone", Ref: "name:Stop", QuietMS: 500, TimeoutMS: 25000}},
		{[]string{"301:ab12", "change", "--quiet=120", "--until", "text", "Done", "now"}, protocol.WaitArgs{Window: "301:ab12", For: "change", Until: "text", Value: "Done now", QuietMS: 120}},
		{[]string{"500"}, protocol.WaitArgs{For: "ms", MS: 500}},
		{[]string{"window", "Notepad"}, protocol.WaitArgs{For: "window", Value: "Notepad"}},
		{[]string{"window", "Save", "As", "--timeout", "20"}, protocol.WaitArgs{For: "window", Value: "Save As", TimeoutMS: 20000}},
		{[]string{"window", "--gone", "Save As", "--timeout=2.5"}, protocol.WaitArgs{For: "window", Value: "Save As", Gone: true, TimeoutMS: 2500}},
		{[]string{"101", "text", "Saved"}, protocol.WaitArgs{Window: "101", For: "text", Value: "Saved"}},
		{[]string{"101", "5", "enabled"}, protocol.WaitArgs{Window: "101", For: "element", ElementIndex: &five, State: "enabled"}},
		{[]string{"101", "name:Save As", "Disabled", "--timeout", "3"}, protocol.WaitArgs{Window: "101", For: "element", Ref: "name:Save As", State: "disabled", TimeoutMS: 3000}},
		{[]string{"101", "id:status", "value", "Done", "now"}, protocol.WaitArgs{Window: "101", For: "element", Ref: "id:status", State: "value", Value: "Done now"}},
		{[]string{"101", "5", "value", ""}, protocol.WaitArgs{Window: "101", For: "element", ElementIndex: &five, State: "value"}},
		{[]string{"101", "5", "gone"}, protocol.WaitArgs{Window: "101", For: "element", ElementIndex: &five, State: "gone"}},
		{[]string{"notepad", "selector", "#a"}, protocol.WaitArgs{Window: "notepad", For: "selector", Value: "#a"}},
		// bladebro-ideas 07: idle, js and --gone.
		{[]string{"101", "idle"}, protocol.WaitArgs{Window: "101", For: "idle"}},
		{[]string{"101", "idle", "--timeout", "5"}, protocol.WaitArgs{Window: "101", For: "idle", TimeoutMS: 5000}},
		{[]string{"101", "js", "window.app", "&&", "app.ready"}, protocol.WaitArgs{Window: "101", For: "js", Value: "window.app && app.ready"}},
		{[]string{"101", "selector", ".spinner", "--gone"}, protocol.WaitArgs{Window: "101", For: "selector", Value: ".spinner", Gone: true}},
		{[]string{"101", "text", "--gone", "Loading", "now"}, protocol.WaitArgs{Window: "101", For: "text", Value: "Loading now", Gone: true}},
	}
	for _, c := range cases {
		got, err := parseWaitCommand(c.args)
		if err != nil {
			t.Errorf("%q: %v", c.args, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q = %+v, want %+v", c.args, got, c.want)
		}
	}
}

func TestParseWaitCommandErrors(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "wait takes a window reference"},
		{[]string{"101", "change", "--quiet", "0"}, "--quiet"},
		{[]string{"101", "change", "--until", "2", "gone"}, "an index can move"},
		{[]string{"101", "change", "--until", "text"}, "--until needs"},
		{[]string{"0"}, "above 0 and at most 300000"},
		{[]string{"300001"}, "at most 300000"},
		{[]string{"500", "--timeout", "2"}, "a pause takes no --timeout"},
		{[]string{"window"}, "wait window needs an App name or a title"},
		{[]string{"window", "--gone"}, "wait window needs an App name or a title"},
		{[]string{"window", "x", "--fast"}, "wait window takes --gone and --timeout"},
		{[]string{"window", "x", "--timeout", "301"}, "at most 300"},
		{[]string{"101", "5"}, "wait 5 needs a state"},
		{[]string{"101", "5", "visible"}, `not "visible"`},
		{[]string{"101", "5", "enabled", "now"}, "takes nothing after it"},
		{[]string{"101", "5", "value"}, "needs the value to wait for"},
		{[]string{"101", "name:Save", "As", "enabled"}, `quote it, e.g. "name:Save As"`},
		{[]string{"101", "networkidle"}, `not "networkidle"`},
		{[]string{"101", "idle", "now"}, "wait idle takes no value"},
		{[]string{"101", "js"}, "wait js needs a value"},
		{[]string{"101", "url", "x", "--gone"}, "--gone goes with wait selector and wait text"},
		{[]string{"101", "5", "enabled", "--gone"}, "--gone goes with wait selector and wait text"},
		{[]string{"101", "-3", "enabled"}, `not "-3"`},
	} {
		_, err := parseWaitCommand(c.args)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.args, err, c.want)
		}
	}
}

func TestWaitRequestBudget(t *testing.T) {
	if got := waitTimeout(protocol.WaitArgs{For: "ms", MS: 120000}); got != 120*time.Second+protocol.WaitMargin {
		t.Errorf("a 120 s pause asks for %s", got)
	}
	if got := waitTimeout(protocol.WaitArgs{For: "window", Value: "x", TimeoutMS: 30000}); got != 30*time.Second+protocol.WaitMargin {
		t.Errorf("a 30 s window wait asks for %s", got)
	}
	if got := waitTimeout(protocol.WaitArgs{For: "element", State: "enabled"}); got != 0 {
		t.Errorf("a wait without --timeout asks for %s, want the command's own budget", got)
	}
}

func TestBatchWaitStepTakesAnElement(t *testing.T) {
	_, steps, err := parseBatchArgs([]string{"101", "click", "3", "then", "wait", "id:status", "value", "Done", "--timeout", "20"})
	if err != nil {
		t.Fatal(err)
	}
	if steps[1].Kind != "wait" || string(steps[1].Args) != `{"window":"","for":"element","value":"Done","timeout_ms":20000,"ref":"id:status","state":"value"}` {
		t.Errorf("wait step %s %s", steps[1].Kind, steps[1].Args)
	}
}

// A Batch's wait step names no Window, so one number is a pause, on the
// command line and on a stdin line alike; the helper refuses one that is
// an open Window's ID.
func TestBatchWaitStepTakesAPause(t *testing.T) {
	const pause = `{"window":"","for":"ms","ms":1500}`
	_, steps, err := parseBatchArgs([]string{"101", "click", "3", "then", "wait", "1500", "then", "set-value", "4", "x"})
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 3 || steps[1].Kind != "wait" || string(steps[1].Args) != pause {
		t.Errorf("command-line steps %+v, want a pause second", steps)
	}
	_, steps, _, _, err = parseBatchScript("101\nclick 3\nwait 1500\nset-value 4 x\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 3 || steps[1].Kind != "wait" || string(steps[1].Args) != pause {
		t.Errorf("stdin steps %+v, want a pause second", steps)
	}
}

func TestBatchWaitPauseErrors(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"101", "wait", "0"}, "a batch wait Action: a pause is a number of milliseconds above 0"},
		{[]string{"101", "wait", "300001"}, "at most 300000"},
		{[]string{"101", "wait", "1500", "--timeout", "2"}, "a batch wait Action: a pause takes no --timeout"},
		{[]string{"101", "wait", "5", "enabled", "now"}, "takes nothing after it"}, // still an element wait
	} {
		if _, _, err := parseBatchArgs(c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.args, err, c.want)
		}
	}
	if _, _, _, _, err := parseBatchScript("101\nwait 0\n"); err == nil || !strings.Contains(err.Error(), "batch stdin line 2: a batch wait Action: a pause is") {
		t.Errorf("stdin wait 0: %v", err)
	}
}
