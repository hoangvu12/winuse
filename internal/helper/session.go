package helper

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/hoangvu12/winuse/internal/protocol"
)

type sessionKey struct{}

func withSession(ctx context.Context, mark string) context.Context {
	return context.WithValue(ctx, sessionKey{}, mark)
}

type physicalEscCounter interface{ PhysicalEscKeyDowns() uint64 }

type sessionGate struct {
	helperID string
	keyDowns func() uint64
}

func newSessionGate(esc EscWatch) sessionGate {
	g := sessionGate{helperID: rand.Text(), keyDowns: func() uint64 { return 0 }}
	if counter, ok := esc.(physicalEscCounter); ok {
		g.keyDowns = counter.PhysicalEscKeyDowns
	}
	return g
}

func (g sessionGate) mark() string {
	return g.helperID + ":" + strconv.FormatUint(g.keyDowns(), 10)
}

func (g sessionGate) currentMark(context.Context, json.RawMessage) (string, *Error) {
	return g.mark(), nil
}

func (g sessionGate) guard(cmd Command) Command {
	return func(ctx context.Context, args json.RawMessage) (string, *Error) {
		mark, _ := ctx.Value(sessionKey{}).(string)
		switch {
		case mark == "" || mark == g.mark():
			return cmd(ctx, args)
		case strings.HasPrefix(mark, g.helperID+":"):
			return "", sessionStoppedError()
		}
		return "", nothingSent(Fail("the winuse helper restarted during this session, so an Esc press may have gone unseen; nothing was sent",
			"this session refuses every later request: start a new winuse session and read the Window State again"))
	}
}

func sessionStoppedError() *Error {
	return &Error{
		Msg:      escStopMessage,
		Hint:     "stop your current task and ask the user how to proceed; nothing was sent, and this session refuses every later request: start a new winuse session only once the user agrees",
		Exit:     protocol.ExitEsc,
		Delivery: protocol.DeliveryNotDelivered,
	}
}
