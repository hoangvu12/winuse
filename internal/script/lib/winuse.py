import json
import os
import re
import subprocess
import sys
import threading

__all__ = ["run", "request", "windows", "window", "launch", "Window", "Element", "WinuseError", "Stopped"]


class _Failure:
    def __init__(self, error, exit=1, out=""):
        self.code = error.get("code", "")
        self.message = error.get("message", "")
        self.hint = error.get("hint", "")
        self.delivery = error.get("delivery", "")
        self.retry = error.get("retry", "")
        self.exit = exit
        self.out = out
        super().__init__(self.message)

    def __str__(self):
        text = f"{self.message} [{self.code}]"
        return f"{text}\nhint: {self.hint}" if self.hint else text


class WinuseError(_Failure, Exception):
    """A winuse command failed: code, message, hint, delivery, retry, exit and out."""


class Stopped(_Failure, BaseException):
    """The user pressed Esc. Every later call raises it too; let the script end."""


def _exit_130_when_stopped(kind, error, traceback, default=sys.excepthook):
    if not issubclass(kind, Stopped):
        return default(kind, error, traceback)
    print(f"winuse: {error}", file=sys.stderr)
    raise SystemExit(130)


sys.excepthook = _exit_130_when_stopped


class _Session:
    def __init__(self):
        self._lock = threading.Lock()
        self._process = None
        self._id = 0

    def request(self, args):
        with self._lock:
            if self._process is None:
                self._process = subprocess.Popen(
                    [os.environ.get("WINUSE_EXE", "winuse"), "session"],
                    stdin=subprocess.PIPE, stdout=subprocess.PIPE, encoding="utf-8")
            self._id += 1
            try:
                self._process.stdin.write(json.dumps({"id": self._id, "args": args}) + "\n")
                self._process.stdin.flush()
                for line in self._process.stdout:
                    answer = json.loads(line)
                    if answer["id"] == self._id:
                        return answer
            except OSError:
                pass
            raise WinuseError({
                "code": "SESSION_ENDED",
                "message": f"the winuse session ended with exit code {self._process.wait()} before it answered {args[0] if args else 'the request'}",
                "hint": "what it printed on stderr says why; the command may have run, so read the Window before repeating it in a new script run",
                "delivery": "delivery_uncertain",
                "retry": "unsafe",
            })


_session = _Session()


def request(*args):
    """Run one winuse command line and return its whole JSON answer as a dict."""
    answer = _session.request([str(arg) for arg in args])
    if answer["ok"]:
        return answer
    raise (Stopped if answer["exit"] == 130 else WinuseError)(answer["error"], answer["exit"], answer["out"])


def run(*args):
    """Run one winuse command line and return the text it prints."""
    return request(*args)["out"]


class Element:
    """One Element find returned. Pass it wherever an Element Index goes."""

    def __init__(self, index, role, name, id, value, states):
        self.index, self.role, self.name, self.id, self.value, self.states = index, role, name, id, value, states

    def __str__(self):
        return str(self.index)

    def __repr__(self):
        return f"Element({', '.join(f'{key}={value!r}' for key, value in vars(self).items())})"


class Window:
    """A Window, or one Tab of a browser Window (tab is then set)."""

    def __init__(self, id, app, title, tab=None):
        self.id, self.app, self.title, self.tab = id, app, title, tab
        self.ref = f"{id}:{tab}" if tab else id

    def __str__(self):
        return self.ref

    def __repr__(self):
        return f"Window({self.ref}, app={self.app!r}, title={self.title!r})"

    def run(self, command, *args):
        return run(command, self.ref, *args)

    def state(self, *flags):
        return self.run("get-window-state", *flags)

    def find(self, *flags, role=None, name=None, text=None, state=None, limit=None):
        filters = {"--role": role, "--name": name, "--text": text, "--state": state, "--limit": limit}
        given = [token for flag, value in filters.items() if value is not None for token in (flag, value)]
        return [Element(**e) for e in request("find", self.ref, *given, *flags).get("elements", [])]

    def click(self, target, *flags):
        return self.run("click", target, *flags)

    def set_value(self, target, value, *flags):
        return self.run("set-value", *flags, target, "--", value)

    def type_text(self, text, *flags):
        return self.run("type-text", *flags, text)

    def press_key(self, key, *flags):
        return self.run("press-key", key, *flags)

    def scroll(self, target, *args):
        return self.run("scroll", target, *args)

    def secondary_action(self, target, action, *flags):
        return self.run("perform-secondary-action", target, action, *flags)

    def invoke_menu(self, *path):
        return self.run("invoke-menu", " > ".join(path))

    def wait(self, *args):
        return self.run("wait", *args)

    def read(self, *flags):
        return self.run("read", *flags)

    def eval(self, expression, *flags):
        return request("eval", self.ref, expression, *flags).get("value")

    def navigate(self, url, *flags):
        return self.run("navigate", url, *flags)

    def screenshot(self, *flags):
        """Take a screenshot and return the path of its file."""
        out = self.state("--screenshot", *flags)
        paths = re.findall(r"^Screenshot: (.+) \(\d+x\d+ px", out, re.M)
        if paths:
            return paths[-1]
        raise WinuseError({
            "code": "NO_SCREENSHOT",
            "message": re.findall(r"^Note: (no screenshot .+)", out, re.M)[-1],
            "hint": "a hidden Tab sometimes gives none: try again, or go on without it",
            "delivery": "not_delivered",
            "retry": "safe",
        }, out=out)

    def new_tab(self, url, *flags):
        """Open a Tab of your own in this browser Window and return it."""
        out = run("tab", "new", self.id, url, *flags)
        return Window(self.id, self.app, "", out.split()[1])

    def close(self):
        """Close the Tab, or ask the Window to close."""
        return run("tab", "close", self.id, self.tab) if self.tab else self.run("close-window")


def _windows_in(out):
    return [Window(*line.split("\t", 2)) for line in out.splitlines() if re.match(r"\d+\t", line)]


def windows(app=None, title=None):
    """List the visible Windows, of one App and with title in their title when given."""
    listed = _windows_in(run("list-windows", *(["--app", app] if app is not None else [])))
    return [w for w in listed if title is None or title.casefold() in w.title.casefold()]


def window(app=None, title=None, id=None):
    """Return the one Window that matches; several matches, or none, raise WinuseError."""
    if id is not None:
        return _windows_in(run("get-window", id))[0]
    found = windows(app, title)
    if len(found) == 1:
        return found[0]
    wanted = " and ".join(f"{what} \"{value}\"" for what, value in (("app", app), ("title", title)) if value is not None) or "no filter"
    listed = "\n".join(f"{w.id}\t{w.app}\t{w.title}" for w in found or windows())
    raise WinuseError({
        "code": "AMBIGUOUS_TARGET" if found else "NOT_FOUND",
        "message": f"{len(found) or 'no'} Windows match {wanted}",
        "hint": f"pass the id of one of these:\n{listed}",
        "delivery": "not_delivered",
        "retry": "safe",
    })


def launch(app, *flags):
    """Start an App and return the Window it opened."""
    return _windows_in(run("launch-app", app, *flags))[0]
