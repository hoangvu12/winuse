package helper

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/shot"
	"github.com/hoangvu12/winuse/internal/win"
)

// shotIDKey carries a coordinate Action's --shot <id> to shotPoint.
type shotIDKey struct{}

func shotIDOf(ctx context.Context) string {
	id, _ := ctx.Value(shotIDKey{}).(string)
	return id
}

// shotArg puts a request's "shot" argument on its context, where every
// coordinate the command maps through shotPoint is checked against it.
func shotArg(cmd Command) Command {
	return func(ctx context.Context, args json.RawMessage) (string, *Error) {
		var a struct {
			Shot string `json:"shot"`
		}
		if json.Unmarshal(args, &a) == nil && a.Shot != "" {
			ctx = context.WithValue(ctx, shotIDKey{}, a.Shot)
		}
		return cmd(ctx, args)
	}
}

// checkShot refuses coordinates from a screenshot that no longer shows w
// as it is: an unknown ID, another Window's or Agent's screenshot, one a
// newer screenshot replaced, or a Window resized or redrawn since. A
// Window that only moved passes; shotPoint re-reads its position, so the
// point is translated. The check captures w afresh, headless.
func (s Services) checkShot(ctx context.Context, w win.WindowInfo, id string) *Error {
	wid := strconv.FormatUint(w.ID, 10)
	retake := "take a fresh one with winuse get-window-state " + wid + " --screenshot and use its coordinates and shot ID"
	stale := func(msg string) *Error {
		return nothingSent(&Error{Msg: msg, Hint: retake, Exit: 1, Code: protocol.CodeStaleRef})
	}
	who, hwnd, sh, ok := s.Shots.ByID(id)
	if !ok {
		return nothingSent(&Error{Msg: fmt.Sprintf("unknown screenshot ID %s; only the latest screenshot of each window is kept", id), Hint: retake, Exit: 1, Code: protocol.CodeNotFound})
	}
	if hwnd != w.ID || who != AgentOf(ctx).ID {
		return stale(fmt.Sprintf("screenshot %s is not this agent's screenshot of window %d", id, w.ID))
	}
	if s.Minimized(w.ID) {
		return stale(fmt.Sprintf("window %d is minimized since screenshot %s", w.ID, id))
	}
	frame, err := s.CaptureHeadless(w.ID)
	if err != nil {
		return nothingSent(captureError(err))
	}
	if now := frame.Rect.Sub(frame.Anchor); now.Size() != sh.Mapping.Coverage.Size() {
		return stale(fmt.Sprintf("window %d was resized since screenshot %s", w.ID, id))
	}
	if shot.Redrawn(sh.Print, shot.Fingerprint(frame.Image)) {
		return stale(fmt.Sprintf("window %d shows different content since screenshot %s", w.ID, id))
	}
	return nil
}
