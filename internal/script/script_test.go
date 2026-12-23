package script

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type result struct {
	exit   int
	stdout string
	stderr string
}

func runTestScript(t *testing.T, name string) result {
	t.Helper()
	python, err := exec.LookPath("python")
	if err != nil {
		t.Skip("needs Python")
	}
	t.Setenv("LOCALAPPDATA", t.TempDir())
	library, err := Unpack()
	if err != nil {
		t.Fatal(err)
	}
	interpreter, args := python, []string{name}
	if filepath.Ext(name) != ".py" {
		interpreter, args = "node", []string{"--require", filepath.Join(library, "preload.cjs"), name}
		if exec.Command(interpreter, "-e", "process.exit(require('module').registerHooks ? 0 : 1)").Run() != nil {
			t.Skip("needs Node 22.15")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, interpreter, args...)
	cmd.Dir = "testdata"
	pythonRunningTestdataSession := python
	cmd.Env = append(os.Environ(), "WINUSE_EXE="+pythonRunningTestdataSession, "PYTHONPATH="+library, "PYTHONIOENCODING=utf-8")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil && cmd.ProcessState == nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil {
		t.Fatalf("%s never ended; it printed %q", name, stdout.String())
	}
	return result{cmd.ProcessState.ExitCode(), strings.ReplaceAll(stdout.String(), "\r\n", "\n"), stderr.String()}
}

const sameOutput = `2 Notepad sổ tay two
new ✓ 7 3
AMBIGUOUS_TARGET|2 Windows match app "Notepad"|pass the id of one of these:/1	Notepad	sổ tay	one/2	Notepad	sổ tay two|not_delivered|safe|1|
NOT_FOUND|no Windows match title "nothing"|pass the id of one of these:/1	Notepad	sổ tay	one/2	Notepad	sổ tay two/3	Paint	drawing|not_delivered|safe|1|
4 edit Tên ten find 2 --role edit --name Tên --limit 2 enabled
click 2 4 --button right
set-value 2 --headed 4 -- --observe
type-text 2 --into name:Tên xin chào
press-key 2 Return
scroll 2 4 down 3
perform-secondary-action 2 id:ten Expand --observe
invoke-menu 2 File > Save
wait 2 text xong
get-window-state 2 --interactive
read 2
navigate 2 https://x.test/ --wait none
á C:\a (1)\b.jpg
click 2:ab12cd34 5
NO_SCREENSHOT|no screenshot of tab ab12cd34: no frame|a hidden Tab sometimes gives none: try again, or go on without it|not_delivered|safe|1|the tree
Note: no screenshot of tab ab12cd34: no frame

ok ab12cd34

close-window 2
STALE_REF|it failed|read again|not_delivered|safe|1|partial
SESSION_ENDED|the winuse session ended with exit code 3 before it answered die|what it printed on stderr says why; the command may have run, so read the Window before repeating it in a new script run|delivery_uncertain|unsafe|1|
SESSION_ENDED|the winuse session ended with exit code 3 before it answered version|what it printed on stderr says why; the command may have run, so read the Window before repeating it in a new script run|delivery_uncertain|unsafe|1|
`

func TestBothLibrariesBehaveTheSame(t *testing.T) {
	for _, name := range []string{"same.py", "same.mjs"} {
		t.Run(name, func(t *testing.T) {
			if got := runTestScript(t, name); got.exit != 0 || got.stdout != sameOutput {
				t.Errorf("exit %d, printed:\n%s\nwant:\n%s\nstderr:\n%s", got.exit, got.stdout, sameOutput, got.stderr)
			}
		})
	}
}

func TestAStopEndsTheScriptWith130(t *testing.T) {
	for _, name := range []string{"stopped.py", "stopped.mjs"} {
		t.Run(name, func(t *testing.T) {
			got := runTestScript(t, name)
			if got.exit != 130 || got.stdout != "STOPPED 130\nSTOPPED 130\n" {
				t.Errorf("exit %d, printed %q; want 130 after both calls raised Stopped", got.exit, got.stdout)
			}
			if stderr := strings.ReplaceAll(got.stderr, "\r\n", "\n"); stderr != "winuse: it failed [STOPPED]\nhint: read again\n" {
				t.Errorf("stderr = %q, want the stop message alone", stderr)
			}
		})
	}
}

func TestNodeCallsMadeAtOnceAreAnsweredInOrder(t *testing.T) {
	if got := runTestScript(t, "queued.mjs"); got.exit != 0 || got.stdout != "a=a,b=b,c=c,fail rejected,d=d\ne\n" {
		t.Errorf("%+v, want every call in order and the last answered before the script ends", got)
	}
}

func TestNodeRequireFindsTheLibrary(t *testing.T) {
	if got := runTestScript(t, "required.js"); got.exit != 0 || got.stdout != "from require\n" {
		t.Errorf("%+v, want the call's text", got)
	}
}

func TestUnpackRestoresAChangedFile(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	dir, err := Unpack()
	if err != nil {
		t.Fatal(err)
	}
	library := filepath.Join(dir, "winuse.py")
	want, err := os.ReadFile(library)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(library, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if again, err := Unpack(); err != nil || again != dir {
		t.Fatalf("Unpack again = %s, %v; want %s", again, err, dir)
	}
	if got, _ := os.ReadFile(library); !bytes.Equal(got, want) {
		t.Errorf("the changed library was kept: %q", got)
	}
	if files, _ := os.ReadDir(dir); len(files) != 3 {
		t.Errorf("%d files in the library folder, want 3", len(files))
	}
}
