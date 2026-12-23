package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/version"
)

func okHelper() (*protocol.Response, error) { return &protocol.Response{OK: true}, nil }

func converse(t *testing.T, askHelper func() (*protocol.Response, error), requests ...string) []sessionResponse {
	t.Helper()
	oldSession, oldJSON := activeSession, activeJSON
	activeSession, activeJSON = "helper:0", true
	defer func() { activeSession, activeJSON = oldSession, oldJSON }()

	var out strings.Builder
	s := &session{askHelper: askHelper}
	if code := s.serve(strings.NewReader(strings.Join(requests, "\n")+"\n"), &out); code != 0 {
		t.Fatalf("the session exited %d at the end of its input, want 0", code)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != len(requests) {
		t.Fatalf("%d response lines for %d requests:\n%s", len(lines), len(requests), out.String())
	}
	responses := make([]sessionResponse, len(lines))
	for i, line := range lines {
		if err := json.Unmarshal([]byte(line), &responses[i]); err != nil {
			t.Fatalf("response %d is not JSON: %v\n%s", i, err, line)
		}
	}
	return responses
}

func wantVersionAnswer(t *testing.T, r sessionResponse, id string) {
	t.Helper()
	if string(r.ID) != id || r.Exit != 0 || !r.OK || r.Command != "version" || r.Out != version.Version+"\n" {
		t.Errorf("response = %+v, want id %s with the version", r, id)
	}
}

func TestSessionAnswersInOrderWithTheRequestsID(t *testing.T) {
	got := converse(t, okHelper,
		`{"id":1,"args":["version"]}`,
		`{"id":"hai ✓","args":["--json","version"]}`,
		`{"args":["version"]}`)
	wantVersionAnswer(t, got[0], `1`)
	wantVersionAnswer(t, got[1], `"hai ✓"`)
	wantVersionAnswer(t, got[2], `null`)
}

func TestSessionGoesOnAfterABadRequest(t *testing.T) {
	for _, bad := range []struct{ line, id string }{
		{`{"id":1,"args":["version"`, `null`},
		{``, `null`},
		{`{"id":2}`, `2`},
		{`{"id":3,"args":"version"}`, `3`},
		{`{"id":4,"args":["set-value","1","2",null]}`, `4`},
	} {
		got := converse(t, okHelper, bad.line, `{"id":9,"args":["version"]}`)
		if r := got[0]; string(r.ID) != bad.id || r.Exit != 2 || r.OK || r.Error == nil || r.Error.Code != protocol.CodeUsage {
			t.Errorf("%s: response = %+v, want a usage error with id %s", bad.line, r, bad.id)
		}
		wantVersionAnswer(t, got[1], `9`)
	}
}

func TestSessionRefusesCommandsThatWouldTakeItsStdin(t *testing.T) {
	old := stdinIsTerminal
	stdinIsTerminal = func() bool { return false }
	defer func() { stdinIsTerminal = old }()
	for _, args := range []string{
		`["batch","-"]`,
		`["eval","4242","--file","-"]`,
		`["type-text","4242","--stdin"]`,
		`["set-value","4242","1","--file","-"]`,
		`["note","add","notepad.exe","--stdin"]`,
	} {
		got := converse(t, okHelper, `{"id":1,"args":`+args+`}`, `{"id":2,"args":["version"]}`)
		if r := got[0]; r.Exit != 2 || r.Error == nil || !strings.Contains(r.Error.Message, "a winuse session reads its requests from stdin") {
			t.Errorf("%s: response = %+v, want a refusal that names the session's stdin", args, r)
		}
		wantVersionAnswer(t, got[1], `2`)
	}
}

func TestSessionRefusesANestedSession(t *testing.T) {
	got := converse(t, okHelper, `{"id":1,"args":["session"]}`, `{"id":2,"args":["version"]}`)
	if r := got[0]; r.Exit != 2 || r.Error == nil || r.Error.Code != protocol.CodeUsage {
		t.Errorf("response = %+v, want a usage error", r)
	}
	wantVersionAnswer(t, got[1], `2`)
}

func TestSessionTracesOnlyTheRequestThatAsks(t *testing.T) {
	t.Setenv(traceEnv, "")
	file := filepath.Join(t.TempDir(), "trace.jsonl")
	quoted, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	converse(t, okHelper, `{"id":1,"args":["--trace",`+string(quoted)+`,"version"]}`, `{"id":2,"args":["list-apps","extra"]}`)
	trace, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var line traceLine
	if err := json.Unmarshal(trace, &line); err != nil || line.Command != "version" {
		t.Errorf("trace = %s (%v), want the one traced command", trace, err)
	}
}

func TestStoppedSessionRefusesEveryLaterRequest(t *testing.T) {
	stop := &protocol.Response{Err: "winuse was stopped by the user with the physical Escape key", Hint: "ask the user", Exit: protocol.ExitEsc,
		Code: protocol.CodeStopped, Delivery: protocol.DeliveryNotDelivered, Retry: protocol.RetrySafe}
	answers := []*protocol.Response{{OK: true}, stop, {OK: true}}
	got := converse(t, func() (*protocol.Response, error) {
		next := answers[0]
		answers = answers[1:]
		return next, nil
	}, `{"id":1,"args":["version"]}`, `{"id":2,"args":["version"]}`, `{"id":3,"args":["no-such-command"]}`)
	wantVersionAnswer(t, got[0], `1`)
	want := jsonError{Code: stop.Code, Message: stop.Err, Hint: stop.Hint, Delivery: stop.Delivery, Retry: stop.Retry}
	for _, r := range got[1:] {
		if r.Exit != protocol.ExitEsc || r.OK || r.Out != "" || r.Error == nil || *r.Error != want {
			t.Errorf("response = %+v, want the stop", r)
		}
	}
}

func TestSessionRunsNothingWhileTheHelperCannotBeAsked(t *testing.T) {
	reachable := false
	got := converse(t, func() (*protocol.Response, error) {
		if !reachable {
			reachable = true
			return nil, errors.New("helper is not answering")
		}
		return okHelper()
	}, `{"id":1,"args":["version"]}`, `{"id":2,"args":["version"]}`)
	if r := got[0]; r.Exit != 1 || r.OK || r.Out != "" || r.Error == nil {
		t.Errorf("response = %+v, want a failure without the command's output", r)
	}
	wantVersionAnswer(t, got[1], `2`)
}
