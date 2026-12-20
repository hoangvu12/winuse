package cli

// The tab commands' CLI side (browser merge ticket 07): `winuse tab
// list|new|close|switch <window> ...` on a browser Window with a Browser
// Connection. Parsing is local (usage errors exit 2 and never dial the
// helper). The wire names are tab-list, tab-new, tab-close and tab-switch.
// tab switch takes the global --headed (headless-max 05): it is Headless
// through the winuse extension, or through the Window's tab strip on a
// launched or cloned browser, and --headed switches there with real keys
// in the foreground. The other tab commands are Headless and ignore the
// flag. tab done, claim, handover and group (ADR 0025) work through the
// winuse extension only: tab-done, tab-claim, tab-handover and tab-group.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/hoangvu12/winuse/internal/protocol"
)

// tabUsage is the tab command's usage block.
const tabUsage = `usage: winuse tab list <window>
       winuse tab new <window> [url] [--block images,fonts,media|none]
       winuse tab close <window> <tab>
       winuse tab switch <window> <tab>
       winuse tab done <window> [--keep <tab>]...
       winuse tab claim <window> <tab>
       winuse tab handover <window> <tab> [--why "<what the user is to do>"]
       winuse tab group <window> <name>`

// tabWorkArgs are the arguments of tab done, claim, handover and group;
// internal/helper's tabWorkArgs reads them.
type tabWorkArgs struct {
	Window string   `json:"window"`
	Tab    string   `json:"tab,omitempty"`
	Keep   []string `json:"keep,omitempty"`
	Why    string   `json:"why,omitempty"`
	Name   string   `json:"name,omitempty"`
}

// agentTabSubs are the tab subcommands of ADR 0025.
var agentTabSubs = map[string]bool{"done": true, "claim": true, "handover": true, "group": true}

// parseAgentTabArgs parses `tab done|claim|handover|group <window> ...`.
func parseAgentTabArgs(sub string, rest []string) (string, tabWorkArgs, error) {
	var a tabWorkArgs
	var plain []string
	for i := 0; i < len(rest); i++ {
		switch flag := rest[i]; {
		case (flag == "--keep" && sub == "done") || (flag == "--why" && sub == "handover"):
			if i+1 >= len(rest) {
				return "", a, fmt.Errorf("%s needs a value", flag)
			}
			i++
			if flag == "--why" {
				a.Why = rest[i]
				continue
			}
			if err := checkTabRef(rest[i]); err != nil {
				return "", a, err
			}
			a.Keep = append(a.Keep, rest[i])
		case strings.HasPrefix(flag, "--"):
			return "", a, fmt.Errorf("tab %s has no option %s", sub, flag)
		default:
			plain = append(plain, flag)
		}
	}
	if len(plain) == 0 {
		return "", a, fmt.Errorf("tab %s takes a window reference", sub)
	}
	a.Window = plain[0]
	switch sub {
	case "done":
		if len(plain) != 1 {
			return "", a, errors.New("tab done takes a window reference; name the Tabs to keep open with --keep <tab>")
		}
	case "claim", "handover":
		if len(plain) != 2 {
			return "", a, fmt.Errorf("tab %s takes a window reference and a tab id from winuse tab list", sub)
		}
		if err := checkTabRef(plain[1]); err != nil {
			return "", a, err
		}
		a.Tab = plain[1]
	case "group":
		if len(plain) < 2 {
			return "", a, errors.New("tab group takes a window reference and a name")
		}
		a.Name = strings.Join(plain[1:], " ")
	}
	return "tab-" + sub, a, nil
}

// parseTabArgs parses `tab <sub> <window> ...` into its wire command and
// arguments.
func parseTabArgs(args []string) (string, protocol.TabArgs, error) {
	if len(args) == 0 {
		return "", protocol.TabArgs{}, errors.New("tab needs a subcommand: list, new, close, switch, done, claim, handover or group")
	}
	sub, rest := args[0], args[1:]
	block := ""
	if sub == "new" {
		var err error
		if rest, block, err = takeBlock(rest); err != nil { // page.go, bladebro-ideas 28
			return "", protocol.TabArgs{}, err
		}
	}
	for _, a := range rest {
		if strings.HasPrefix(a, "--") {
			return "", protocol.TabArgs{}, fmt.Errorf("tab %s has no option %s", sub, a)
		}
	}
	switch sub {
	case "list":
		if len(rest) != 1 {
			return "", protocol.TabArgs{}, errors.New("tab list takes a window reference")
		}
		return "tab-list", protocol.TabArgs{Window: rest[0]}, nil
	case "new":
		if len(rest) < 1 || len(rest) > 2 {
			return "", protocol.TabArgs{}, errors.New("tab new takes a window reference and at most one URL")
		}
		a := protocol.TabArgs{Window: rest[0], Block: block}
		if len(rest) == 2 {
			a.URL = rest[1]
		}
		return "tab-new", a, nil
	case "close", "switch":
		if len(rest) != 2 {
			return "", protocol.TabArgs{}, fmt.Errorf("tab %s takes a window reference and a tab id from winuse tab list", sub)
		}
		if err := checkTabRef(rest[1]); err != nil {
			return "", protocol.TabArgs{}, err
		}
		return "tab-" + sub, protocol.TabArgs{Window: rest[0], Tab: rest[1]}, nil
	}
	return "", protocol.TabArgs{}, fmt.Errorf("unknown tab subcommand %q; expected list, new, close, switch, done, claim, handover or group", sub)
}

// checkTabRef refuses a tab id shorter than the helper accepts (4
// characters of a target id).
func checkTabRef(ref string) error {
	if len(strings.TrimSpace(ref)) < 4 {
		return fmt.Errorf("tab id %q is too short: use at least 4 characters of an id from winuse tab list", ref)
	}
	return nil
}

// tabRequest is parseTabArgs with the global --headed flag, which only
// tab switch takes.
func tabRequest(args []string, headed bool) (string, protocol.TabArgs, error) {
	cmd, a, err := parseTabArgs(args)
	a.Headed = err == nil && headed && cmd == "tab-switch"
	return cmd, a, err
}

// tabCmd implements `winuse tab list|new|close|switch <window> ...`;
// headed is the global --headed flag.
func tabCmd(args []string, headed bool) int {
	if len(args) > 0 && agentTabSubs[args[0]] {
		cmd, a, err := parseAgentTabArgs(args[0], args[1:])
		if err != nil {
			fmt.Fprintf(os.Stderr, "winuse: %v\n%s\n", err, tabUsage)
			return 2
		}
		if err := runWithArgs(cmd, a); err != nil {
			reportError(os.Stderr, err)
			return ExitCode(err)
		}
		return 0
	}
	cmd, a, err := tabRequest(args, headed)
	if err != nil {
		fmt.Fprintf(os.Stderr, "winuse: %v\n%s\n", err, tabUsage)
		return 2
	}
	if err := runWithArgs(cmd, a); err != nil {
		reportError(os.Stderr, err)
		return ExitCode(err)
	}
	return 0
}

// parseBatchTabStep parses a tab step of a Batch: `tab list`, `tab new
// [url]`, `tab close <tab>` or `tab switch <tab>` (or the wire names
// tab-list, tab-new, tab-close and tab-switch), without the Window, which
// the Batch names. tab list is a step since a Batch prints its steps'
// output (desktop-parity ticket 20).
func parseBatchTabStep(kind string, rest []string) (protocol.Step, error) {
	sub := strings.TrimPrefix(kind, "tab-")
	if kind == "tab" {
		if len(rest) == 0 {
			return protocol.Step{}, errors.New("a batch tab Action needs list, new, close or switch")
		}
		sub, rest = rest[0], rest[1:]
	}
	var a protocol.TabArgs
	switch sub {
	case "new":
		var err error
		if rest, a.Block, err = takeBlock(rest); err != nil { // page.go, bladebro-ideas 28
			return protocol.Step{}, err
		}
		if len(rest) > 1 {
			return protocol.Step{}, errors.New("a batch tab new Action takes at most one URL")
		}
		if len(rest) == 1 {
			a.URL = rest[0]
		}
	case "close", "switch":
		if len(rest) != 1 {
			return protocol.Step{}, fmt.Errorf("a batch tab %s Action takes a tab id from winuse tab list", sub)
		}
		if err := checkTabRef(rest[0]); err != nil {
			return protocol.Step{}, err
		}
		a.Tab = rest[0]
	case "list":
		if len(rest) != 0 {
			return protocol.Step{}, errors.New("a batch tab list Action takes no arguments")
		}
	default:
		return protocol.Step{}, fmt.Errorf("unknown batch tab Action %q; expected list, new, close or switch", sub)
	}
	raw, err := json.Marshal(a)
	if err != nil {
		return protocol.Step{}, err
	}
	return protocol.Step{Kind: "tab-" + sub, Args: raw}, nil
}
