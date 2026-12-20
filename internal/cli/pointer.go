package cli

// The pointer Action commands' CLI side (ticket 10): scroll, drag and
// hover. All three take `@x,y` coordinate Element References of the
// Window's latest screenshot — the same syntax click's coordinate form
// uses — so parsing is positional and strict (usage errors exit 2 and
// never dial the helper); value validation (amount bounds, whether a
// screenshot exists) stays in the helper so the CLI and any other client
// agree on the messages. scroll also has Element forms (headless-parity
// spec, "Element scroll"): an Element Index or name:/id: reference with a
// direction and optional steps, or into-view.

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/uia"
)

// The commands' usage lines.
const (
	scrollUsage = "usage: winuse scroll <window> <element index | name:<text> | id:<id>> <up|down|left|right> [steps]   (steps 1-50, default 3)\n" +
		"       winuse scroll <window> <element index | name:<text> | id:<id>> into-view\n" +
		"       winuse scroll <window> @x,y <dx> <dy> [--shot <id>]   (positive dy scrolls down; one wheel notch is 120)"
	dragUsage = "usage: winuse drag <window> @x,y @x,y [--drop-delay <ms>] [--shot <id>]   (from, to; both in the latest screenshot's pixels)\n" +
		"       winuse drag <window> <element> <element | @x,y> [--drop-delay <ms>]"
	hoverUsage = "usage: winuse hover <window> @x,y [--shot <id>]   (the point, in the latest screenshot's pixels)\n" +
		"       winuse hover <window> <element>"
)

// dropDelayFlag is drag's --drop-delay <ms> (desktop-parity 13): how long
// the drag holds at its end before the drop.
const dropDelayFlag = "--drop-delay"

// stripDropDelay takes --drop-delay <ms> (or --drop-delay=<ms>) out of a
// drag's arguments, anywhere among them, and returns the rest. The range
// is the helper's to check; here the value must be an integer.
func stripDropDelay(args []string) (rest []string, ms int, err error) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		tok := args[i]
		value, ok := strings.CutPrefix(tok, dropDelayFlag+"=")
		if !ok {
			if tok != dropDelayFlag {
				rest = append(rest, tok)
				continue
			}
			if i+1 >= len(args) {
				return nil, 0, errors.New("--drop-delay needs a value in milliseconds")
			}
			i++
			value = args[i]
		}
		ms, err = strconv.Atoi(value)
		if err != nil {
			return nil, 0, fmt.Errorf("--drop-delay needs a value in milliseconds, got %q", value)
		}
	}
	return rest, ms, nil
}

// parseScrollArgs parses scroll's arguments: a Window reference, an @x,y
// point of the Window's latest screenshot, and the horizontal and
// vertical scroll amounts — signed integers (negative scrolls left or
// up). Strictly positional, so a negative amount is never mistaken for a
// flag.
func parseScrollArgs(args []string) (window string, x, y, dx, dy int, err error) {
	if len(args) != 4 {
		return "", 0, 0, 0, 0, errors.New("scroll takes a window reference, an @x,y point and two scroll amounts")
	}
	x, y, err = parsePointRef(args[1])
	if err != nil {
		return "", 0, 0, 0, 0, err
	}
	dx, err = parseScrollAmount(args[2])
	if err != nil {
		return "", 0, 0, 0, 0, err
	}
	dy, err = parseScrollAmount(args[3])
	if err != nil {
		return "", 0, 0, 0, 0, err
	}
	return args[0], x, y, dx, dy, nil
}

// parseScrollAmount parses one scroll amount: a signed integer (the
// unit — one wheel notch — and the ±bound are validated in the helper).
func parseScrollAmount(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("the scroll amount must be an integer, got %q", s)
	}
	return n, nil
}

// isPointToken reports whether a target token is the @x,y form.
func isPointToken(token string) bool {
	return strings.HasPrefix(token, "@") || strings.HasPrefix(token, " @")
}

// parseScrollCommand parses scroll's arguments in any of its forms: a
// Window reference, then an @x,y point and two amounts (parseScrollArgs),
// or an Element with a direction and optional steps, or into-view
// (parseElementScrollTokens).
func parseScrollCommand(args []string) (protocol.ScrollArgs, error) {
	if len(args) >= 2 && isPointToken(args[1]) {
		window, x, y, dx, dy, err := parseScrollArgs(args)
		if err != nil {
			return protocol.ScrollArgs{}, err
		}
		return protocol.ScrollArgs{Window: window, X: x, Y: y, ScrollX: dx, ScrollY: dy}, nil
	}
	if len(args) < 3 || len(args) > 4 && !isRefToken(args[1]) {
		return protocol.ScrollArgs{}, errors.New("scroll takes a window reference and an element with a direction (up, down, left, right or into-view), or an @x,y point and two scroll amounts")
	}
	a, err := parseElementScrollTokens(args[1:])
	if err != nil {
		return protocol.ScrollArgs{}, err
	}
	a.Window = args[0]
	return a, nil
}

// parseElementScrollTokens parses an Element form after the Window: the
// Element (an Element Index or name:/id: reference), then a direction
// (up, down, left or right, any case) with optional steps, or into-view.
// The steps range is the helper's to check; a name: or id: reference the
// shell split shows up as a bad direction and is named.
func parseElementScrollTokens(rest []string) (protocol.ScrollArgs, error) {
	var a protocol.ScrollArgs
	if len(rest) < 2 {
		return a, errors.New("scroll takes an element and a direction (up, down, left, right or into-view)")
	}
	index, ref, err := parseElementRefToken(rest[0])
	if err != nil {
		if strings.Contains(rest[0], ",") {
			// A point missing its @: the point form's own message.
			if _, _, perr := parsePointRef(rest[0]); perr != nil {
				return a, perr
			}
		}
		return a, fmt.Errorf("the scroll target must be an element index, name:<text>, id:<AutomationId> or @x,y, got %q", rest[0])
	}
	a.ElementIndex, a.Ref = index, ref
	word := rest[1]
	if strings.EqualFold(word, "into-view") {
		if len(rest) != 2 {
			return a, errors.New("into-view takes no steps")
		}
		a.Direction = "into-view"
		return a, nil
	}
	dir, derr := uia.ParseScrollDirection(word)
	if derr != nil || len(rest) > 3 {
		if isRefToken(rest[0]) && len(rest) > 2 {
			return a, errors.New(unquotedRefHint(rest[0] + " " + rest[1]))
		}
		if derr != nil {
			return a, fmt.Errorf("the scroll direction must be up, down, left, right or into-view, got %q", word)
		}
		return a, errors.New("scroll takes an element, a direction and at most one steps count")
	}
	a.Direction = dir.String()
	if len(rest) == 3 {
		n, cerr := strconv.Atoi(rest[2])
		if cerr != nil {
			return a, fmt.Errorf("steps must be an integer, got %q", rest[2])
		}
		a.Steps = &n
	}
	return a, nil
}

// scrollCmd implements `winuse scroll <window> @x,y <dx> <dy> [--post]`
// (scroll the Window at a point of its latest screenshot) and the Element
// forms `winuse scroll <window> <element> <direction> [steps]` and
// `winuse scroll <window> <element> into-view` (Headless unless headed,
// the global --headed flag).
func scrollCmd(args []string, headed bool) int {
	args, shotID, err := takeShotFlag(args)
	var a protocol.ScrollArgs
	if err == nil {
		a, err = scrollRequest(args, headed)
	}
	if err == nil && shotID != "" && (a.ElementIndex != nil || a.Ref != "") {
		err = errShotNeedsPoint
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "winuse: %v\n%s\n", err, scrollUsage)
		return 2
	}
	if err := runWithShot("scroll", a, shotID); err != nil {
		reportError(os.Stderr, err)
		return ExitCode(err)
	}
	return 0
}

// scrollRequest builds scroll's request: parseScrollCommand with --post
// taken out anywhere after the Window (a posted wheel at the point,
// headless-max ticket 12; the point form only, and not with --headed) and
// the global --headed, which the point form needs too (ticket 21).
func scrollRequest(args []string, headed bool) (protocol.ScrollArgs, error) {
	args, post := stripFlag(args, postFlag)
	args, mods, err := takeModifiers(args)
	if err != nil {
		return protocol.ScrollArgs{}, err
	}
	a, err := parseScrollCommand(args)
	if err != nil {
		return a, err
	}
	if mods != nil && (a.ElementIndex != nil || a.Ref != "") {
		return a, errors.New("--modifiers goes with an @x,y point; an Element scrolls by steps without them")
	}
	a.Modifiers = mods
	if post && (a.ElementIndex != nil || a.Ref != "") {
		return a, errors.New("--post scrolls at an @x,y point; an Element scrolls headless without it")
	}
	if post && headed {
		return a, errPostHeadedClick
	}
	a.Headed, a.Post = headed, post
	return a, nil
}

// takeModifiers removes --modifiers <list> (or --modifiers=<list>) after
// the first token and returns its comma-separated names (desktop-parity
// ticket 06); the helper checks them.
func takeModifiers(args []string) ([]string, []string, error) {
	var rest, mods []string
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if i > 0 {
			if v, ok := strings.CutPrefix(tok, "--modifiers="); ok {
				mods = strings.Split(v, ",")
				continue
			}
			if tok == "--modifiers" {
				if i+1 >= len(args) {
					return nil, nil, errors.New("--modifiers needs a value such as ctrl or ctrl,shift")
				}
				i++
				mods = strings.Split(args[i], ",")
				continue
			}
		}
		rest = append(rest, tok)
	}
	return rest, mods, nil
}

// parseDragArgs parses drag's arguments: a Window reference and two @x,y
// points — from and to, both in the latest screenshot's pixels.
func parseDragArgs(args []string) (window string, fromX, fromY, toX, toY int, err error) {
	if len(args) != 3 {
		return "", 0, 0, 0, 0, errors.New("drag takes a window reference and two @x,y points (from, to)")
	}
	fromX, fromY, err = parsePointRef(args[1])
	if err != nil {
		return "", 0, 0, 0, 0, err
	}
	toX, toY, err = parsePointRef(args[2])
	if err != nil {
		return "", 0, 0, 0, 0, err
	}
	return args[0], fromX, fromY, toX, toY, nil
}

// dragCmd implements `winuse drag <window> @x,y @x,y`: drag from one
// point of the Window's latest screenshot to another, with the real
// pointer only under the global --headed (headless-max ticket 21). The
// Element form drags from a Page Element Headless, or from a UIA Element
// with the real pointer, again only under --headed (desktop-parity 13).
func dragCmd(args []string, headed bool) int {
	args, shotID, err := takeShotFlag(args)
	var a protocol.DragArgs
	if err == nil {
		a, err = dragRequest(args, headed)
	}
	if err == nil && shotID != "" && (a.ToIndex != nil || a.ToRef != "") {
		err = errShotNeedsPoint
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "winuse: %v\n%s\n", err, dragUsage)
		return 2
	}
	if err := runWithShot("drag", a, shotID); err != nil {
		reportError(os.Stderr, err)
		return ExitCode(err)
	}
	return 0
}

// dragRequest builds drag's request: the Window, then points or Elements,
// --drop-delay, and the global --headed.
func dragRequest(args []string, headed bool) (protocol.DragArgs, error) {
	args, delay, err := stripDropDelay(args)
	if err != nil {
		return protocol.DragArgs{}, err
	}
	if len(args) == 0 {
		return protocol.DragArgs{}, errors.New("drag takes a window reference first")
	}
	a, err := parseDragTokens(args[1:]) // page.go: points, or Elements (ticket 06, desktop-parity 13)
	if err != nil {
		return protocol.DragArgs{}, err
	}
	a.Window, a.Headed, a.DropDelayMS = args[0], headed, delay
	return a, nil
}

// hoverRequest builds hover's request: the Window, then a point or an
// Element, and the global --headed.
func hoverRequest(args []string, headed bool) (protocol.HoverArgs, error) {
	if len(args) == 0 {
		return protocol.HoverArgs{}, errors.New("hover takes a window reference first")
	}
	a, err := parseHoverTokens(args[1:]) // page.go: a point, or an Element (ticket 06, desktop-parity 13)
	if err != nil {
		return protocol.HoverArgs{}, err
	}
	a.Window, a.Headed = args[0], headed
	return a, nil
}

// parseHoverArgs parses hover's arguments: a Window reference and one
// @x,y point of the Window's latest screenshot.
func parseHoverArgs(args []string) (window string, x, y int, err error) {
	if len(args) != 2 {
		return "", 0, 0, errors.New("hover takes a window reference and an @x,y point")
	}
	x, y, err = parsePointRef(args[1])
	if err != nil {
		return "", 0, 0, err
	}
	return args[0], x, y, nil
}

// hoverCmd implements `winuse hover <window> @x,y`: move the pointer to
// a point of the Window's latest screenshot and leave it there, only
// under the global --headed (headless-max ticket 21). The Element form
// hovers a Page Element Headless, or a UIA Element's clickable point with
// the real pointer under --headed (desktop-parity 13).
func hoverCmd(args []string, headed bool) int {
	args, shotID, err := takeShotFlag(args)
	var a protocol.HoverArgs
	if err == nil {
		a, err = hoverRequest(args, headed)
	}
	if err == nil && shotID != "" && (a.ElementIndex != nil || a.Ref != "") {
		err = errShotNeedsPoint
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "winuse: %v\n%s\n", err, hoverUsage)
		return 2
	}
	if err := runWithShot("hover", a, shotID); err != nil {
		reportError(os.Stderr, err)
		return ExitCode(err)
	}
	return 0
}
