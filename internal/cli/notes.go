package cli

import (
	"os"
	"strings"

	"github.com/hoangvu12/winuse/internal/protocol"
)

// notesOff reports whether WINUSE_NOTES=off hides the Notes.
func notesOff() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("WINUSE_NOTES")), "off")
}

// printNotes prints a response's Notes above its output, unless --json
// keeps them in their own field.
func printNotes(resp *protocol.Response) {
	if resp.Notes == "" || jsonActive {
		return
	}
	os.Stdout.WriteString(resp.Notes + "\n")
}
