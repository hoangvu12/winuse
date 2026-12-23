package helper

import (
	"context"
	"encoding/json"

	"github.com/hoangvu12/winuse/internal/keys"
	"github.com/hoangvu12/winuse/internal/win"
)

type arrivalKey struct{}

func (s Services) fromArrival(cmd Command) Command {
	return func(ctx context.Context, args json.RawMessage) (string, *Error) {
		arrival := s.beginWait()
		defer arrival.end()
		return cmd(context.WithValue(ctx, arrivalKey{}, arrival), args)
	}
}

func stoppedSinceArrival(ctx context.Context) bool {
	arrival, ok := ctx.Value(arrivalKey{}).(*gateWait)
	return ok && arrival.stopped()
}

func stoppedBeforeAct(ctx context.Context, esc EscWatch) bool {
	return esc.Stopped() || stoppedSinceArrival(ctx)
}

func unlessStopped(cmd Command) Command {
	return func(ctx context.Context, args json.RawMessage) (string, *Error) {
		if stoppedSinceArrival(ctx) {
			return "", escStopBeforeActError()
		}
		return cmd(ctx, args)
	}
}

func (s Services) withStoppableInput() Services {
	unlessEsc := func(send func() error) error {
		if s.Esc.Stopped() {
			return win.ErrEscStopped
		}
		return send()
	}
	click, scroll, hover, press, hold := s.Click, s.Scroll, s.Hover, s.PressKeys, s.HoldModifiers
	s.Click = func(hwnd uint64, x, y int32, button win.MouseButton, count int) error {
		return unlessEsc(func() error { return click(hwnd, x, y, button, count) })
	}
	s.Scroll = func(hwnd uint64, x, y, dx, dy int32) error {
		return unlessEsc(func() error { return scroll(hwnd, x, y, dx, dy) })
	}
	s.Hover = func(hwnd uint64, x, y int32) error {
		return unlessEsc(func() error { return hover(hwnd, x, y) })
	}
	s.PressKeys = func(chord keys.Chord) error {
		return unlessEsc(func() error { return press(chord) })
	}
	s.HoldModifiers = func(m win.Modifiers) (release func() error, err error) {
		err = unlessEsc(func() error { release, err = hold(m); return err })
		return release, err
	}
	restore, minimize, move, resize := s.RestoreWindow, s.MinimizeWindow, s.MoveWindow, s.ResizeWindow
	s.RestoreWindow = func(hwnd uint64) error {
		return unlessEsc(func() error { return restore(hwnd) })
	}
	s.MinimizeWindow = func(hwnd uint64) error {
		return unlessEsc(func() error { return minimize(hwnd) })
	}
	s.MoveWindow = func(hwnd uint64, x, y int32) error {
		return unlessEsc(func() error { return move(hwnd, x, y) })
	}
	s.ResizeWindow = func(hwnd uint64, width, height int32) error {
		return unlessEsc(func() error { return resize(hwnd, width, height) })
	}
	return s
}
