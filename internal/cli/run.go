package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/hoangvu12/winuse/internal/agent"
	"github.com/hoangvu12/winuse/internal/script"
	"github.com/hoangvu12/winuse/internal/win"
)

const runCommandName = "run"

const runUsage = "usage: winuse run <script.py|.mjs|.js|.cjs> [arguments...] | winuse run python|node - [arguments...] (the script on stdin)"

const (
	python = "python"
	node   = "node"
)

var languages = map[string]string{".py": python, ".mjs": node, ".js": node, ".cjs": node}

func runScriptCmd(args []string) int {
	language, script, err := parseRunArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "winuse: %v\n%s\n", err, runUsage)
		return 2
	}
	code, err := runScript(language, script)
	if err != nil {
		reportError(os.Stderr, err)
		return ExitCode(err)
	}
	return code
}

func misplacedRunCmd() int {
	fmt.Fprintf(os.Stderr, "winuse: run comes first on the command line, takes no global flags, and cannot run inside a session\n%s\n", runUsage)
	return 2
}

func parseRunArgs(args []string) (language string, script []string, err error) {
	if len(args) == 0 {
		return "", nil, errors.New("run takes a script")
	}
	if args[0] == python || args[0] == node {
		if len(args) < 2 || args[1] != "-" {
			return "", nil, fmt.Errorf("run %s takes - next, and reads the script from stdin", args[0])
		}
		return args[0], args[1:], nil
	}
	language, ok := languages[strings.ToLower(filepath.Ext(args[0]))]
	if !ok {
		return "", nil, fmt.Errorf("run cannot tell the language of %q", args[0])
	}
	return language, args, nil
}

func runScript(language string, args []string) (int, error) {
	exe, err := win.SelfExecutable()
	if err != nil {
		return 0, err
	}
	if args[0] != "-" {
		if _, err := os.Stat(args[0]); err != nil {
			return 0, &exitError{msg: fmt.Sprintf("the script cannot be read: %v", err), code: 1}
		}
	}
	interpreter, err := findInterpreter(language)
	if err != nil {
		return 0, err
	}
	library, err := script.Unpack()
	if err != nil {
		return 0, &exitError{msg: fmt.Sprintf("unpacking the winuse library failed: %v", err), code: 1}
	}
	if language == node {
		args = append([]string{"--require", filepath.Join(library, "preload.cjs")}, args...)
	}
	cmd := exec.Command(interpreter, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "WINUSE_EXE="+exe, agent.CallerEnv())
	if language == python {
		cmd.Env = append(cmd.Env,
			"PYTHONPATH="+strings.TrimSuffix(library+string(os.PathListSeparator)+os.Getenv("PYTHONPATH"), string(os.PathListSeparator)),
			"PYTHONIOENCODING="+cmp.Or(os.Getenv("PYTHONIOENCODING"), "utf-8"))
	}
	signal.Ignore(os.Interrupt)
	if err := cmd.Start(); err != nil {
		return 0, &exitError{msg: fmt.Sprintf("starting %s failed: %v", interpreter, err), code: 1}
	}
	if err := win.EndWithThisProcess(cmd.Process); err != nil {
		cmd.Process.Kill()
		return 0, &exitError{msg: fmt.Sprintf("tying the script to winuse run failed: %v", err), code: 1}
	}
	err = cmd.Wait()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return 0, &exitError{msg: fmt.Sprintf("running %s failed: %v", interpreter, err), code: 1}
	}
	code := cmd.ProcessState.ExitCode()
	if code != 0 && language == python {
		warnOldPython(interpreter)
	}
	return code, nil
}

func warnOldPython(interpreter string) {
	version, err := exec.Command(interpreter, "-c", "import sys; print('%d.%d' % sys.version_info[:2]); sys.exit(sys.version_info < (3, 8))").Output()
	if err != nil && len(version) > 0 {
		fmt.Fprintf(os.Stderr, "winuse: winuse run needs Python 3.8 or newer, and %s is %s\n", interpreter, strings.TrimSpace(string(version)))
	}
}

func findInterpreter(language string) (string, error) {
	stub := ""
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		path, err := exec.LookPath(filepath.Join(dir, language))
		if err != nil || !filepath.IsAbs(path) {
			continue
		}
		if strings.EqualFold(filepath.Base(dir), "WindowsApps") && exec.Command(path, "--version").Run() != nil {
			stub = path
			continue
		}
		return path, nil
	}
	if language == python {
		if launcher, err := exec.LookPath("py"); err == nil {
			return launcher, nil
		}
	}
	install := map[string]string{
		python: "install Python 3.8 or newer from python.org, or write the script for Node",
		node:   "install Node 22.15 or newer from nodejs.org, or write the script for Python",
	}[language]
	if stub != "" {
		return "", &exitError{msg: fmt.Sprintf("%s is not Python: it is the Microsoft Store's placeholder, and no other Python is on PATH", stub), hint: install, code: 1}
	}
	return "", &exitError{msg: fmt.Sprintf("no %s was found on PATH", language), hint: install, code: 1}
}
