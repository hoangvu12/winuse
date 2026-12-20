package cli

import (
	"encoding/json"
	"errors"
	"strings"
)

const shotFlag = "--shot"

// errShotNeedsPoint is the usage error for --shot on an Element target.
var errShotNeedsPoint = errors.New("--shot goes with @x,y coordinates: it names the screenshot they come from")

// takeShotFlag removes --shot <id> (or --shot=<id>) after the first token
// and returns the screenshot ID ("" when absent).
func takeShotFlag(args []string) (rest []string, id string, err error) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if i > 0 {
			if v, ok := strings.CutPrefix(tok, shotFlag+"="); ok {
				id = v
				continue
			}
			if tok == shotFlag {
				if i+1 >= len(args) {
					return nil, "", errors.New("--shot needs the screenshot ID a Screenshot: line printed")
				}
				i++
				id = args[i]
				continue
			}
		}
		rest = append(rest, tok)
	}
	if strings.ContainsAny(id, " \t") {
		return nil, "", errors.New("--shot takes one screenshot ID, such as s4")
	}
	return rest, id, nil
}

// withShot adds the screenshot ID to a request's arguments as "shot".
func withShot(args any, id string) (any, error) {
	if id == "" {
		return args, nil
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	m["shot"], _ = json.Marshal(id)
	return m, nil
}

// runWithShot is runWithArgs with the screenshot ID added.
func runWithShot(cmd string, args any, id string) error {
	req, err := withShot(args, id)
	if err != nil {
		return err
	}
	return runWithArgs(cmd, req)
}
