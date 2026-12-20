package cli

import (
	"fmt"
	"os"
)

// doneCmd implements `winuse done`: the Agent's turn is over, so the
// helper releases what winuse holds and puts the pointer back.
func doneCmd(args []string) int {
	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "winuse: done takes no arguments")
		return 2
	}
	if err := runSimple("done"); err != nil {
		reportError(os.Stderr, err)
		return ExitCode(err)
	}
	return 0
}
