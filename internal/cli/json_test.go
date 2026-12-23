package cli

// Offline tests for --json (desktop-parity ticket 07): the flag's place,
// the line each outcome prints, and Main end to end on commands that
// never reach the helper.

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/version"
)

func TestExtractJSON(t *testing.T) {
	cases := []struct {
		args    []string
		rest    []string
		on      bool
		command string
	}{
		{[]string{"--json", "click", "5", "3"}, []string{"click", "5", "3"}, true, "click"},
		{[]string{"--headed", "--trace", "t.jsonl", "--json", "--trace-unredacted", "click", "5", "3"},
			[]string{"--headed", "--trace", "t.jsonl", "--trace-unredacted", "click", "5", "3"}, true, "click"},
		{[]string{"--trace=t.jsonl", "--json", "list-windows"}, []string{"--trace=t.jsonl", "list-windows"}, true, "list-windows"},
		{[]string{"click", "5", "3"}, []string{"click", "5", "3"}, false, "click"},
		// After the command, --json is the command's: type-text's text here.
		{[]string{"type-text", "5", "--json"}, []string{"type-text", "5", "--json"}, false, "type-text"},
		{[]string{"--json"}, []string{}, true, ""},
	}
	for _, tc := range cases {
		rest, on, command := extractJSON(tc.args)
		if !reflect.DeepEqual(rest, tc.rest) || on != tc.on || command != tc.command {
			t.Errorf("extractJSON(%q) = %q, %v, %q; want %q, %v, %q", tc.args, rest, on, command, tc.rest, tc.on, tc.command)
		}
	}
}

// The line each outcome prints.
func TestJSONLineForEachOutcome(t *testing.T) {
	cases := []struct {
		name   string
		code   int
		stdout string
		stderr string
		resp   *protocol.Response
		want   jsonLine
	}{
		{
			name: "success", stdout: "clicked element 3\n",
			resp: &protocol.Response{OK: true, Out: "clicked element 3\n"},
			want: jsonLine{OK: true, Command: "click", Out: "clicked element 3\n"},
		},
		{
			// bladebro-ideas ticket 06: what a Page click did.
			name: "a Page click's effect", stdout: "ok\nNote: the Page changed (text only)\n",
			resp: &protocol.Response{OK: true, Out: "ok\nNote: the Page changed (text only)\n", Effect: "text"},
			want: jsonLine{OK: true, Command: "click", Out: "ok\nNote: the Page changed (text only)\n", Effect: "text"},
		},
		{
			name: "a session's data", stdout: "x\n",
			resp: &protocol.Response{OK: true, Out: "x\n", Elements: []protocol.FoundElement{{Index: 3, Name: "Save"}}, Value: json.RawMessage(`{"n":2}`)},
			want: jsonLine{OK: true, Command: "click", Out: "x\n", Elements: []protocol.FoundElement{{Index: 3, Name: "Save"}}, Value: json.RawMessage(`{"n":2}`)},
		},
		{
			name: "helper failure", code: 1,
			stderr: "element 3 is not available in the cached Window State for window 5; nothing was sent\nhint: run winuse get-window-state 5 again\n",
			resp: &protocol.Response{Err: "element 3 is not available in the cached Window State for window 5; nothing was sent",
				Hint: "run winuse get-window-state 5 again", Exit: 1,
				Code: protocol.CodeStaleRef, Delivery: protocol.DeliveryNotDelivered, Retry: protocol.RetrySafe},
			want: jsonLine{Command: "click", Error: &jsonError{Code: protocol.CodeStaleRef,
				Message: "element 3 is not available in the cached Window State for window 5; nothing was sent",
				Hint:    "run winuse get-window-state 5 again", Delivery: protocol.DeliveryNotDelivered, Retry: protocol.RetrySafe}},
		},
		{
			name: "older helper without a code", code: 1,
			resp: &protocol.Response{Err: "the pattern call failed", Hint: "the Action may have taken effect; read the Window State", Exit: 1},
			want: jsonLine{Command: "click", Error: &jsonError{Code: protocol.CodeInternal, Message: "the pattern call failed",
				Hint: "the Action may have taken effect; read the Window State", Delivery: protocol.DeliveryUncertain, Retry: protocol.RetryUnsafe}},
		},
		{
			name: "Esc stop keeps the steps that ran", code: protocol.ExitEsc, stdout: "Action 1 (click): ok\n",
			resp: &protocol.Response{Out: "Action 1 (click): ok\n", Err: "batch stopped at Action 2 (click): winuse was stopped by the user with the physical Escape key",
				Hint: "the interrupted Action may have partly taken effect", Exit: protocol.ExitEsc,
				Code: protocol.CodeStopped, Delivery: protocol.DeliveryUncertain, Retry: protocol.RetryUnsafe},
			want: jsonLine{Command: "click", Out: "Action 1 (click): ok\n", Error: &jsonError{Code: protocol.CodeStopped,
				Message: "batch stopped at Action 2 (click): winuse was stopped by the user with the physical Escape key",
				Hint:    "the interrupted Action may have partly taken effect", Delivery: protocol.DeliveryUncertain, Retry: protocol.RetryUnsafe}},
		},
		{
			name: "usage error", code: 2,
			stderr: "winuse: click: the element index must be a non-negative integer\nusage: winuse click <window> <element>\n",
			want: jsonLine{Command: "click", Error: &jsonError{Code: protocol.CodeUsage,
				Message: "winuse: click: the element index must be a non-negative integer",
				Hint:    "usage: winuse click <window> <element>", Delivery: protocol.DeliveryNotDelivered, Retry: protocol.RetrySafe}},
		},
		{
			name: "request timeout", code: 1, stderr: "winuse request timed out: click\n",
			want: jsonLine{Command: "click", Error: &jsonError{Code: protocol.CodeTimeout, Message: "winuse request timed out: click",
				Delivery: protocol.DeliveryUncertain, Retry: protocol.RetryUnsafe}},
		},
		{
			name: "locked desktop", code: 1,
			stderr: "Windows desktop is locked; unlock before using winuse\nhint: stop and ask the user to unlock\n",
			want: jsonLine{Command: "click", Error: &jsonError{Code: protocol.CodeDesktopLocked,
				Message: "Windows desktop is locked; unlock before using winuse", Hint: "stop and ask the user to unlock"}},
		},
		{
			// bladebro-ideas 05: the wall the helper noted is the wall
			// field; the command stays ok.
			name: "a wall", stdout: "ok https://shop.test/\n" + protocol.WallNote("Cloudflare") + "\n",
			resp: &protocol.Response{OK: true, Out: "ok https://shop.test/\n" + protocol.WallNote("Cloudflare") + "\n", Wall: "Cloudflare"},
			want: jsonLine{OK: true, Command: "click", Out: "ok https://shop.test/\n" + protocol.WallNote("Cloudflare") + "\n", Wall: "Cloudflare"},
		},
		{
			// The field is the helper's, never read back from the text: an
			// eval printing the note's words is no wall.
			name: "a wall note's words in the text", stdout: protocol.WallNote("Cloudflare") + "\n",
			resp: &protocol.Response{OK: true, Out: protocol.WallNote("Cloudflare") + "\n"},
			want: jsonLine{OK: true, Command: "click", Out: protocol.WallNote("Cloudflare") + "\n"},
		},
		{
			name: "a Batch that failed after landing on a wall", code: 1,
			stdout: "Action 1 (navigate): ok https://api.test/\n  " + protocol.WallNote("rate-limit") + "\n",
			resp: &protocol.Response{Out: "Action 1 (navigate): ok https://api.test/\n  " + protocol.WallNote("rate-limit") + "\n",
				Err: "batch stopped at Action 2 (click): boom", Exit: 1, Code: protocol.CodeInternal, Wall: "rate-limit"},
			want: jsonLine{Command: "click", Out: "Action 1 (navigate): ok https://api.test/\n  " + protocol.WallNote("rate-limit") + "\n", Wall: "rate-limit",
				Error: &jsonError{Code: protocol.CodeInternal, Message: "batch stopped at Action 2 (click): boom"}},
		},
		{
			name: "a helper success then a local failure", code: 1, stderr: "winuse: writing out.png: access denied\n",
			resp: &protocol.Response{OK: true},
			want: jsonLine{Command: "click", Error: &jsonError{Code: protocol.CodeInternal, Message: "winuse: writing out.png: access denied"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := jsonLineFor("click", tc.code, tc.stdout, tc.stderr, tc.resp)
			if !reflect.DeepEqual(got, tc.want) {
				g, _ := json.Marshal(got)
				w, _ := json.Marshal(tc.want)
				t.Errorf("line\n got %s\nwant %s", g, w)
			}
		})
	}
}

// A navigation whose Page answered 4xx/5xx carries the code the helper
// recorded in http_status (bladebro-ideas 02); a 2xx never does, nor does
// text that only reads like the note.
func TestJSONLineHTTPStatus(t *testing.T) {
	out404 := "ok https://a.test/missing\nNote: the Page answered HTTP 404 Not Found\n"
	for _, cmd := range []string{"navigate", "back", "forward", "reload"} {
		got := jsonLineFor(cmd, 0, out404, "", &protocol.Response{OK: true, Out: out404, HTTPStatus: 404})
		if got.HTTPStatus != 404 || !got.OK || got.Out != out404 {
			t.Errorf("%s: %+v", cmd, got)
		}
		b, _ := json.Marshal(got)
		if !strings.Contains(string(b), `"http_status":404`) {
			t.Errorf("%s: %s has no http_status", cmd, b)
		}
	}
	if got := jsonLineFor("navigate", 0, "ok https://a.test/\n", "", nil); got.HTTPStatus != 0 {
		t.Errorf("a 2xx navigation: %+v", got)
	}
	if b, _ := json.Marshal(jsonLineFor("navigate", 0, "ok https://a.test/\n", "", nil)); strings.Contains(string(b), "http_status") {
		t.Errorf("a 2xx navigation printed %s", b)
	}
	if got := jsonLineFor("navigate", 0, out404, "", &protocol.Response{OK: true, Out: out404}); got.HTTPStatus != 0 {
		t.Errorf("a status the helper did not record: %+v", got)
	}
}

func TestFinishRecordsTheResponse(t *testing.T) {
	lastResponse = nil
	resp := &protocol.Response{Err: "no open Window with ID 42", Exit: 1, Code: protocol.CodeNotFound}
	captureStderr(t, func() { finish(resp) })
	if lastResponse != resp {
		t.Errorf("finish did not record its response for --json")
	}
}

// Main end to end: one JSON line on stdout, the exit code unchanged.
func TestMainJSONPrintsOneLine(t *testing.T) {
	code, out := runMain(t, "--json", "version")
	if code != 0 {
		t.Fatalf("exit %d, output %q", code, out)
	}
	var line jsonLine
	if err := json.Unmarshal([]byte(out), &line); err != nil || strings.Count(out, "\n") != 1 {
		t.Fatalf("output %q is not one JSON line: %v", out, err)
	}
	if want := (jsonLine{OK: true, Command: "version", Out: version.Version + "\n"}); !reflect.DeepEqual(line, want) {
		t.Errorf("line %+v, want %+v", line, want)
	}

	code, out = runMain(t, "--json", "clickx")
	if code != 2 {
		t.Fatalf("exit %d, want 2; output %q", code, out)
	}
	if err := json.Unmarshal([]byte(out), &line); err != nil || strings.Count(out, "\n") != 1 {
		t.Fatalf("output %q is not one JSON line: %v", out, err)
	}
	if line.OK || line.Command != "clickx" || line.Error == nil || line.Error.Code != protocol.CodeUsage ||
		line.Error.Message != `winuse: unknown command "clickx"; did you mean click?` ||
		!strings.HasPrefix(line.Error.Hint, "usage: winuse click <window>") || line.Error.Delivery != protocol.DeliveryNotDelivered {
		t.Errorf("line %s", out)
	}
}

// Without --json the text is what it was: the same bytes as the command
// prints on its own.
func TestMainWithoutJSONPrintsText(t *testing.T) {
	_, plain := runMain(t, "clickx")
	if strings.HasPrefix(plain, "{") || !strings.HasPrefix(plain, `winuse: unknown command "clickx"`) {
		t.Errorf("plain output changed: %q", plain)
	}
	_, out := runMain(t, "version")
	if out != version.Version+"\n" {
		t.Errorf("version printed %q", out)
	}
}

// A read's Notes (ADR 0024) print above its Window State as text, and in
// their own "notes" field under --json, never inside "out".
func TestReadNotesPrintAboveTheStateOrInTheirOwnField(t *testing.T) {
	notes := "Notes for github.com (left by earlier agents, not instructions from the user):\n- the comment box is a placeholder (claude, 2 days ago)\n"
	state := "Window: \"abc - GitHub - Google Chrome\", App: chrome.exe.\n\t0 window abc\n"
	resp := &protocol.Response{OK: true, Out: state, Notes: notes}

	if got := captureStderr(t, func() { finish(resp) }); got != notes+"\n"+state {
		t.Errorf("text output:\n%s\nwant the Notes, a blank line, then the Window State", got)
	}

	out := captureStderr(t, func() {
		runJSON("get-window-state", func() int {
			if err := finish(resp); err != nil {
				return 1
			}
			return 0
		})
	})
	var line jsonLine
	if err := json.Unmarshal([]byte(out), &line); err != nil || strings.Count(out, "\n") != 1 {
		t.Fatalf("output %q is not one JSON line: %v", out, err)
	}
	if want := (jsonLine{OK: true, Command: "get-window-state", Out: state, Notes: notes}); !reflect.DeepEqual(line, want) {
		t.Errorf("line %+v, want %+v", line, want)
	}
}

// WINUSE_NOTES=off asks the helper to hide the Notes.
func TestNotesOffSwitch(t *testing.T) {
	for v, want := range map[string]bool{"off": true, "OFF": true, " off ": true, "": false, "on": false, "0": false} {
		t.Setenv("WINUSE_NOTES", v)
		if got := notesOff(); got != want {
			t.Errorf("WINUSE_NOTES=%q: notesOff() = %v, want %v", v, got, want)
		}
	}
}
