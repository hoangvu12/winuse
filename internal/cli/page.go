package cli

// The page-only Actions' CLI side (browser merge ticket 06): navigate,
// back, forward, reload, upload, dialog, wait and eval on a browser Window
// with a Browser Connection, plus the Page Element forms of hover and
// drag. Parsing is local (usage errors exit 2 and never dial the helper);
// upload's file paths are made absolute here, where the working directory
// is known. None takes --headed: they are Headless and have no Headed
// form.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hoangvu12/winuse/internal/protocol"
)

// takeWait takes a --wait <state> or --wait=<state> option out of tokens.
func takeWait(tokens []string) (rest []string, wait string, err error) {
	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		switch {
		case t == "--wait":
			if i+1 >= len(tokens) {
				return nil, "", errors.New("--wait needs load, domcontentloaded or none")
			}
			wait = tokens[i+1]
			i++
		case strings.HasPrefix(t, "--wait="):
			wait = strings.TrimPrefix(t, "--wait=")
		case strings.HasPrefix(t, "--"):
			return nil, "", fmt.Errorf("unknown option %s", t)
		default:
			rest = append(rest, t)
		}
	}
	switch strings.ToLower(wait) {
	case "", "load", "domcontentloaded", "none":
	default:
		return nil, "", fmt.Errorf("--wait must be load, domcontentloaded or none, got %q", wait)
	}
	return rest, wait, nil
}

// takeBlock takes a --block <classes> or --block=<classes> option out of
// tokens (bladebro-ideas 28) and returns its canonical value, "" when
// there is none.
func takeBlock(tokens []string) (rest []string, block string, err error) {
	given, value := false, ""
	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		switch {
		case t == "--block":
			given = true
			if i+1 < len(tokens) && !strings.HasPrefix(tokens[i+1], "--") {
				value = tokens[i+1]
				i++
			}
		case strings.HasPrefix(t, "--block="):
			given, value = true, strings.TrimPrefix(t, "--block=")
		default:
			rest = append(rest, t)
		}
	}
	if !given {
		return rest, "", nil
	}
	block, err = protocol.ParseBlock(value)
	return rest, block, err
}

// parseNavArgs parses navigate, back, forward and reload after the Window
// (a Batch step has none).
func parseNavArgs(cmd string, tokens []string) (protocol.NavigateArgs, error) {
	tokens, block, err := takeBlock(tokens)
	if err != nil {
		return protocol.NavigateArgs{}, err
	}
	if block != "" && cmd != "navigate" {
		return protocol.NavigateArgs{}, fmt.Errorf("%s takes no --block: the Tab keeps what it blocks; to change it, run winuse navigate <window>:<tab> <url> --block ...", cmd)
	}
	rest, wait, err := takeWait(tokens)
	if err != nil {
		return protocol.NavigateArgs{}, err
	}
	a := protocol.NavigateArgs{Wait: wait, Block: block}
	if cmd == "navigate" {
		if len(rest) != 1 {
			return a, errors.New("navigate takes one URL")
		}
		a.URL = rest[0]
		return a, nil
	}
	if len(rest) != 0 {
		return a, fmt.Errorf("%s takes no other arguments; to open a URL, run winuse navigate <window> <url>", cmd)
	}
	return a, nil
}

// parseUploadArgs parses upload's element (optional: an Element Index or
// name:/id: first) and files, made absolute against the working directory.
// A file whose name is a number is written with a folder, like .\3.
func parseUploadArgs(tokens []string) (protocol.UploadArgs, error) {
	var a protocol.UploadArgs
	if len(tokens) > 0 {
		if index, ref, err := parseElementRefToken(tokens[0]); err == nil {
			a.ElementIndex, a.Ref = index, ref
			tokens = tokens[1:]
		}
	}
	if len(tokens) == 0 {
		return a, errors.New("upload needs at least one file")
	}
	for _, f := range tokens {
		if strings.HasPrefix(f, "--") {
			return a, fmt.Errorf("upload has no option %s", f)
		}
		abs, err := filepath.Abs(f)
		if err != nil {
			return a, fmt.Errorf("resolving %s: %v", f, err)
		}
		a.Files = append(a.Files, abs)
	}
	return a, nil
}

// parseDialogArgs parses accept|dismiss and a prompt's text (the rest,
// joined with spaces; "" is an empty answer).
func parseDialogArgs(tokens []string) (protocol.DialogArgs, error) {
	var a protocol.DialogArgs
	if len(tokens) == 0 {
		return a, errors.New("dialog takes accept or dismiss")
	}
	a.Action = strings.ToLower(tokens[0])
	if a.Action != "accept" && a.Action != "dismiss" {
		return a, fmt.Errorf("dialog takes accept or dismiss, got %q", tokens[0])
	}
	if len(tokens) > 1 {
		if a.Action != "accept" {
			return a, errors.New("text answers a prompt, so it goes with accept")
		}
		text := strings.Join(tokens[1:], " ")
		a.Text = &text
	}
	return a, nil
}

// maxWaitSeconds caps --timeout (desktop-parity ticket 14): the request's
// budget follows it, the wait plus protocol.WaitMargin (waitTimeout), up to
// protocol.MaxWaitTimeout. In a Batch the Batch's budget bounds it.
const maxWaitSeconds = int(protocol.MaxWaitTimeout / time.Second)

// waitTimeout is the request budget a wait asks for: its --timeout, or a
// pause's length (wait.go), plus protocol.WaitMargin, so the wait runs out
// before the request does (0: no --timeout, the command's own budget).
func waitTimeout(a protocol.WaitArgs) time.Duration {
	ms := a.TimeoutMS
	if a.For == protocol.WaitMS {
		ms = a.MS
	}
	if ms <= 0 {
		return 0
	}
	return time.Duration(ms)*time.Millisecond + protocol.WaitMargin
}

// parseWaitArgs parses what to wait for after the Window, its value and
// --timeout: a Page predicate, or an Element Reference and its state
// (desktop-parity ticket 03, wait.go). --gone (bladebro-ideas 07) turns a
// selector or text wait around: until it is gone.
func parseWaitArgs(tokens []string) (protocol.WaitArgs, error) {
	var a protocol.WaitArgs
	var rest []string
	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		secs := ""
		switch {
		case t == "--gone":
			a.Gone = true
			continue
		case t == "--timeout":
			if i+1 >= len(tokens) {
				return a, errors.New("--timeout needs a number of seconds")
			}
			secs = tokens[i+1]
			i++
		case strings.HasPrefix(t, "--timeout="):
			secs = strings.TrimPrefix(t, "--timeout=")
		default:
			rest = append(rest, t)
			continue
		}
		ms, err := parseWaitTimeoutMS(secs)
		if err != nil {
			return a, err
		}
		a.TimeoutMS = ms
	}
	if len(rest) == 0 {
		return a, errors.New("wait needs what to wait for: change, selector, text, url, load, idle, js, download, or an element and its state")
	}
	a.For = strings.ToLower(rest[0])
	value := strings.Join(rest[1:], " ")
	if a.Gone && a.For != "selector" && a.For != "text" {
		return a, fmt.Errorf("--gone goes with wait selector and wait text, not wait %s (an Element waits for gone as its state: wait <window> <element> gone)", rest[0])
	}
	switch a.For {
	case protocol.WaitChange:
		return parseChange(a, rest[1:])
	case "selector", "text", "url", "js":
		if value == "" {
			return a, fmt.Errorf("wait %s needs a value", a.For)
		}
	case "idle":
		if value != "" {
			return a, errors.New("wait idle takes no value")
		}
	case "load":
		if len(rest) > 2 {
			return a, errors.New("wait load takes at most one state: load or domcontentloaded")
		}
	case "download":
		if value != "" {
			return a, errors.New("wait download takes no value")
		}
	default:
		index, ref, err := parseElementRefToken(rest[0])
		if err != nil {
			return a, fmt.Errorf("wait for change, selector, text, url, load, idle, js, download, or an element (an element index, name: or id:) and its state, not %q", rest[0])
		}
		a.ElementIndex, a.Ref = index, ref
		return parseElementWait(a, rest[0], rest[1:])
	}
	a.Value = value
	return a, nil
}

// parsePageArgs parses a page command's arguments after the Window into
// its wire arguments (without the Window).
func parsePageArgs(cmd string, tokens []string) (any, error) {
	if protocol.IsNavCommand(cmd) {
		return parseNavArgs(cmd, tokens)
	}
	switch cmd {
	case "upload":
		return parseUploadArgs(tokens)
	case "dialog":
		return parseDialogArgs(tokens)
	case "wait":
		// Only a Batch's wait step comes here (pageCmd hands wait to
		// waitCmd), and it names no Window: one number is a pause, as in
		// `wait <milliseconds>`. The helper refuses one that is an open
		// Window's ID (desktop-parity ticket 03).
		if ms, ok, err := parsePause(tokens); ok || err != nil {
			return protocol.WaitArgs{For: protocol.WaitMS, MS: ms}, err
		}
		return parseWaitArgs(tokens)
	case "eval":
		return parseEvalArgs(tokens, readEvalFile)
	}
	return nil, fmt.Errorf("unknown page command %q", cmd)
}

// maxEvalChars mirrors page.EvalMaxLimit, eval --max's ceiling.
const maxEvalChars = 100000

// parseEvalArgs parses eval's expression, or --file <path> (- for stdin)
// to read it from, which no shell quoting touches (PowerShell 5.1 strips
// the double quotes inside a native argument), and --max <characters>
// (browser-ux 06). read reads the file.
func parseEvalArgs(tokens []string, read func(path string) (string, error)) (protocol.EvalArgs, error) {
	var a protocol.EvalArgs
	var rest []string
	file := ""
	for i := 0; i < len(tokens); i++ {
		switch t := tokens[i]; t {
		case "--file", "--max":
			if i+1 >= len(tokens) {
				if t == "--file" {
					return a, errors.New("--file needs a path, or - for stdin")
				}
				return a, errors.New("--max needs a number of characters")
			}
			i++
			if t == "--file" {
				file = tokens[i]
				continue
			}
			n, err := strconv.Atoi(tokens[i])
			if err != nil || n < 1 || n > maxEvalChars {
				return a, fmt.Errorf("--max takes 1 to %d characters, not %q", maxEvalChars, tokens[i])
			}
			a.Max = n
		default:
			rest = append(rest, t)
		}
	}
	switch {
	case file != "" && len(rest) > 0:
		return a, errors.New("eval takes an expression or --file, not both")
	case file != "":
		expr, err := read(file)
		if err != nil {
			return a, fmt.Errorf("reading the expression from %s: %v", file, err)
		}
		if strings.TrimSpace(expr) == "" {
			return a, fmt.Errorf("%s holds no expression", file)
		}
		a.Expression = expr
	case len(rest) == 0:
		return a, errors.New("eval needs an expression, or --file <path>")
	default:
		a.Expression = strings.Join(rest, " ")
	}
	return a, nil
}

// readEvalFile reads eval --file's expression: a file, or stdin for -.
// A UTF-8 byte order mark (PowerShell's Out-File writes one) is dropped.
func readEvalFile(path string) (string, error) {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(commandStdin())
	} else {
		b, err = os.ReadFile(path)
	}
	if err != nil {
		return "", err
	}
	return strings.TrimPrefix(string(b), "\xEF\xBB\xBF"), nil
}

// withWindowField sets the Window on a page command's wire arguments.
func withWindowField(args any, window string) any {
	switch a := args.(type) {
	case protocol.NavigateArgs:
		a.Window = window
		return a
	case protocol.UploadArgs:
		a.Window = window
		return a
	case protocol.DialogArgs:
		a.Window = window
		return a
	case protocol.WaitArgs:
		a.Window = window
		return a
	case protocol.EvalArgs:
		a.Window = window
		return a
	}
	return args
}

// pageCmd implements `winuse navigate|back|forward|reload|upload|dialog|
// wait|eval <window> ...`.
func pageCmd(cmd string, args []string) int {
	if cmd == "wait" {
		return waitCmd(args) // wait.go: the desktop waits too (desktop-parity ticket 03)
	}
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "winuse: %s takes a window reference first\n%s\n", cmd, protocol.PageUsage(cmd))
		return 2
	}
	a, err := parsePageArgs(cmd, args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "winuse: %v\n%s\n", err, protocol.PageUsage(cmd))
		return 2
	}
	if err := runWithArgs(cmd, withWindowField(a, args[0])); err != nil {
		reportError(os.Stderr, err)
		return ExitCode(err)
	}
	return 0
}

// parseBatchPageStep parses a page command as a Batch step (without the
// Window, which the Batch names).
func parseBatchPageStep(kind string, rest []string) (protocol.Step, error) {
	a, err := parsePageArgs(kind, rest)
	if err != nil {
		return protocol.Step{}, fmt.Errorf("a batch %s Action: %v", kind, err)
	}
	raw, err := json.Marshal(a)
	if err != nil {
		return protocol.Step{}, err
	}
	return protocol.Step{Kind: kind, Args: raw}, nil
}

// parseHoverTokens parses hover after the Window: an @x,y point, or an
// Element (an Element Index or name:/id: reference): a Page Element, or a
// UIA Element (desktop-parity 13).
func parseHoverTokens(rest []string) (protocol.HoverArgs, error) {
	var a protocol.HoverArgs
	if len(rest) != 1 {
		if len(rest) > 1 && isRefToken(rest[0]) {
			return a, errors.New(unquotedRefHint(rest[0] + " " + rest[1]))
		}
		return a, errors.New("hover takes an @x,y point or an element")
	}
	if isPointToken(rest[0]) {
		x, y, err := parsePointRef(rest[0])
		a.X, a.Y = x, y
		return a, err
	}
	index, ref, err := parseElementRefToken(rest[0])
	if err != nil {
		if strings.Contains(rest[0], ",") {
			_, _, perr := parsePointRef(rest[0]) // a point missing its @: the point form's own message
			return a, perr
		}
		return a, fmt.Errorf("the hover target must be @x,y or an element index, name:<text> or id:<AutomationId>, got %q", rest[0])
	}
	a.ElementIndex, a.Ref = index, ref
	return a, nil
}

// parseDragTokens parses drag after the Window: two @x,y points, or an
// Element (a Page Element, or a UIA Element: desktop-parity 13) and then
// another Element or an @x,y point.
func parseDragTokens(rest []string) (protocol.DragArgs, error) {
	var a protocol.DragArgs
	if len(rest) != 2 {
		if len(rest) > 2 && isRefToken(rest[0]) {
			return a, errors.New(unquotedRefHint(rest[0] + " " + rest[1]))
		}
		return a, errors.New("drag takes two @x,y points (from, to), or an element and then an element or an @x,y point")
	}
	if isPointToken(rest[0]) {
		fx, fy, err := parsePointRef(rest[0])
		if err != nil {
			return a, err
		}
		tx, ty, err := parsePointRef(rest[1])
		if err != nil {
			return a, err
		}
		return protocol.DragArgs{FromX: fx, FromY: fy, ToX: tx, ToY: ty}, nil
	}
	index, ref, err := parseElementRefToken(rest[0])
	if err != nil {
		if strings.Contains(rest[0], ",") {
			_, _, perr := parsePointRef(rest[0]) // a point missing its @: the point form's own message
			return a, perr
		}
		return a, fmt.Errorf("the drag start must be @x,y or an element index, name:<text> or id:<AutomationId>, got %q", rest[0])
	}
	a.FromIndex, a.FromRef = index, ref
	if isPointToken(rest[1]) {
		a.ToX, a.ToY, err = parsePointRef(rest[1])
		return a, err
	}
	index, ref, err = parseElementRefToken(rest[1])
	if err != nil {
		return a, fmt.Errorf("the drag end must be @x,y or an element index, name:<text> or id:<AutomationId>, got %q", rest[1])
	}
	a.ToIndex, a.ToRef = index, ref
	return a, nil
}
