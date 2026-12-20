package helper

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/windows"

	"github.com/hoangvu12/winuse/internal/browser"
	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/win"
	"github.com/hoangvu12/winuse/internal/wstate"
)

type extLoader interface {
	ExtLoad(ctx context.Context, name string, d browser.Desk) (string, error)
}

type extDesk struct{ s Services }

// Ask is the user's yes or no before winuse loads its extension: a Windows
// message box, answered by the user alone. A request that runs out first
// fails; the box stays until the user answers it.
func (d extDesk) Ask(ctx context.Context, question string) (bool, error) {
	if err := win.LiveDesktopGuard(); err != nil {
		return false, err
	}
	answer := make(chan bool, 1)
	go func() { answer <- askUser("winuse", question) }()
	select {
	case yes := <-answer:
		return yes, nil
	case <-ctx.Done():
		return false, errors.New("the user did not answer in time")
	}
}

// askUser shows a Yes/No message box on top of the other windows and
// reports whether the user chose Yes.
func askUser(title, text string) bool {
	const (
		mbYesNo         = 0x00000004
		mbIconQuestion  = 0x00000020
		mbSetForeground = 0x00010000
		mbTopmost       = 0x00040000
		idYes           = 6
	)
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(title)
	got, _ := windows.MessageBox(0, t, c, mbYesNo|mbIconQuestion|mbSetForeground|mbTopmost)
	return got == idYes
}

func (d extDesk) Windows() ([]win.WindowInfo, error) { return d.s.Windows() }

func (d extDesk) Read(ctx context.Context, w win.WindowInfo) ([]wstate.Element, error) {
	var els []wstate.Element
	err := d.onDesk(ctx, func(ctx context.Context) error {
		tree, err := d.s.Trees.Capture(ctx, w.ID, w.Title, filepath.Base(w.ExePath), d.s.Budget)
		if err != nil {
			return err
		}
		els = tree.Elements
		return nil
	})
	return els, err
}

func (d extDesk) Click(ctx context.Context, window uint64, index int) error {
	return d.headless(ctx, func(ctx context.Context, a HeadlessActor) error {
		_, err := a.HeadlessClick(ctx, window, index)
		return err
	})
}

func (d extDesk) Toggle(ctx context.Context, window uint64, index int) error {
	return d.headless(ctx, func(ctx context.Context, a HeadlessActor) error {
		return a.PerformSecondaryActionHeadless(ctx, window, index, "Toggle")
	})
}

func (d extDesk) SetValue(ctx context.Context, window uint64, index int, value string) error {
	return d.headless(ctx, func(ctx context.Context, a HeadlessActor) error {
		return a.SetValueHeadless(ctx, window, index, value)
	})
}

func (d extDesk) PressKeyHeaded(ctx context.Context, window uint64, chord string) error {
	c, cerr := pressKeyChord(protocol.PressKeyArgs{Key: chord})
	if cerr != nil {
		return errors.New(cerr.Msg)
	}
	return d.headed(ctx, window, func() error { return d.s.PressKeys(c) })
}

func (d extDesk) TypeTextHeaded(ctx context.Context, window uint64, text string) error {
	return d.headed(ctx, window, func() error { return d.s.TypeText(text, func() bool { return false }) })
}

func (d extDesk) Close(ctx context.Context, window uint64) error {
	return d.onDesk(ctx, func(context.Context) error { return d.s.CloseWindow(window) })
}

func (d extDesk) headless(ctx context.Context, act func(ctx context.Context, a HeadlessActor) error) error {
	a, ok := d.s.Trees.(HeadlessActor)
	if !ok {
		return errors.New("this helper's tree reader cannot act on Elements")
	}
	return d.onDesk(ctx, func(ctx context.Context) error { return act(ctx, a) })
}

func (d extDesk) headed(ctx context.Context, window uint64, send func() error) error {
	return d.onDesk(ctx, func(ctx context.Context) error {
		_, rerr := d.s.runAction(ctx, strconv.FormatUint(window, 10), func(ctx context.Context, _ win.WindowInfo) (string, *Error) {
			if err := send(); err != nil {
				return "", inputError(err)
			}
			return okOutput, nil
		})
		if rerr != nil {
			return errors.New(rerr.Msg)
		}
		return nil
	})
}

func (d extDesk) onDesk(ctx context.Context, step func(ctx context.Context) error) error {
	var err error
	_, rerr := d.s.serialized(func(ctx context.Context, _ json.RawMessage) (string, *Error) {
		err = step(ctx)
		return "", nil
	})(ctx, nil)
	if rerr != nil {
		return errors.New(rerr.Msg)
	}
	return err
}
