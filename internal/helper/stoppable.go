package helper

import (
	"context"
	"encoding/json"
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
