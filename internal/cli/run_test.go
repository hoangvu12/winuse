package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunRefusesACommandLineItCannotRun(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"run"}, "run takes a script"},
		{[]string{"run", "task.rb"}, `cannot tell the language of "task.rb"`},
		{[]string{"run", "python"}, "reads the script from stdin"},
		{[]string{"run", "node", "task.js"}, "reads the script from stdin"},
		{[]string{"--json", "run", "task.py"}, "run comes first"},
	} {
		code, out := runMain(t, tc.args...)
		if code != 2 || !strings.Contains(out, tc.want) || !strings.Contains(out, "usage: winuse run") {
			t.Errorf("%q: exit %d, printed %q; want exit 2, %q and the usage", tc.args, code, out, tc.want)
		}
	}
}

func TestRunStartsNothingInsideATestBinary(t *testing.T) {
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	writeProgram(t, dir, "python", "echo x>\""+started+"\"")
	t.Setenv("PATH", dir)
	script := filepath.Join(dir, "task.py")
	if err := os.WriteFile(script, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := runMain(t, "run", script); code == 0 || !strings.Contains(out, "refused inside a go test binary") {
		t.Errorf("exit %d, printed %q; want the refusal", code, out)
	}
	if _, err := os.Stat(started); err == nil {
		t.Error("the interpreter ran")
	}
}

func TestFindInterpreter(t *testing.T) {
	root := t.TempDir()
	alias, real, launcher, empty := filepath.Join(root, "WindowsApps"), filepath.Join(root, "real"), filepath.Join(root, "launcher"), filepath.Join(root, "empty")
	workingAlias := filepath.Join(root, "working", "WindowsApps")
	placeholder := writeProgram(t, alias, "python", "exit /b 9009")
	installed := writeProgram(t, real, "python", "exit /b 0")
	py := writeProgram(t, launcher, "py", "exit /b 0")
	fromStore := writeProgram(t, workingAlias, "python", "exit /b 0")

	for _, tc := range []struct {
		name     string
		path     []string
		language string
		want     string
		message  string
		hint     string
	}{
		{"the first on PATH", []string{empty, real, launcher}, python, installed, "", ""},
		{"past the Store placeholder", []string{alias, real}, python, installed, "", ""},
		{"Python from the Store", []string{workingAlias, real}, python, fromStore, "", ""},
		{"the launcher alone", []string{alias, launcher}, python, py, "", ""},
		{"only the Store placeholder", []string{alias}, python, "", placeholder + " is not Python: it is the Microsoft Store's placeholder", "python.org"},
		{"no Python", []string{empty}, python, "", "no python was found on PATH", "python.org"},
		{"no Node", []string{real, launcher}, node, "", "no node was found on PATH", "nodejs.org"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", strings.Join(tc.path, string(os.PathListSeparator)))
			got, err := findInterpreter(tc.language)
			if !strings.EqualFold(got, tc.want) {
				t.Errorf("found %q, want %q", got, tc.want)
			}
			var failure *exitError
			if tc.message == "" {
				if err != nil {
					t.Error(err)
				}
			} else if !errors.As(err, &failure) || !strings.Contains(failure.msg, tc.message) || !strings.Contains(failure.hint, tc.hint) {
				t.Errorf("error %v, want %q with a hint naming %q", err, tc.message, tc.hint)
			}
		})
	}
}

func writeProgram(t *testing.T, dir, name, line string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+".bat")
	if err := os.WriteFile(path, []byte("@"+line+"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}
