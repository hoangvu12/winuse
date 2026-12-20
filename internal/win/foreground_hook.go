package win

import (
	"sync"
	"syscall"
)

const eventSystemForeground = 0x0003

var foreground struct {
	mu        sync.Mutex
	hook      uintptr
	next      int
	listeners map[int]func()
}

// An out-of-context WinEvent hook delivers its callbacks through the
// installing thread's message loop, so listeners run on the UI thread that
// first called onForeground.
var foregroundProc = syscall.NewCallback(func(hook, event, hwnd, idObject, idChild, thread, at uintptr) uintptr {
	foreground.mu.Lock()
	fs := make([]func(), 0, len(foreground.listeners))
	for _, f := range foreground.listeners {
		fs = append(fs, f)
	}
	foreground.mu.Unlock()
	for _, f := range fs {
		f()
	}
	return 0
})

func onForeground(f func()) (remove func()) {
	foreground.mu.Lock()
	defer foreground.mu.Unlock()
	if foreground.hook == 0 && procSetWinEventHook.Find() == nil {
		foreground.hook, _, _ = procSetWinEventHook.Call(eventSystemForeground, eventSystemForeground, 0,
			foregroundProc, 0, 0, wineventOutOfContext|wineventSkipOwnProcess)
	}
	if foreground.listeners == nil {
		foreground.listeners = map[int]func(){}
	}
	id := foreground.next
	foreground.next++
	foreground.listeners[id] = f
	return func() {
		foreground.mu.Lock()
		delete(foreground.listeners, id)
		foreground.mu.Unlock()
	}
}
