package uia

import (
	"context"

	"github.com/hoangvu12/winuse/internal/wstate"
)

// ChangeBaseline returns the last read and all usable indexes, including additions.
func (c *Client) ChangeBaseline(ctx context.Context, hwnd uint64) (base, all []wstate.Element, partial, paged bool) {
	s := c.readStore(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.lookupState(storeAgent(ctx), hwnd)
	if v == nil {
		return nil, nil, false, false
	}
	return v.elements[:v.base], v.elements, v.partial, v.origins != nil
}

type stagedKey struct{}

// StageRead gives a poll a private live-Element store. Finish it once, passing
// the original baseline to publish the read or nil to discard it.
func (c *Client) StageRead(ctx context.Context, hwnd uint64) (context.Context, func([]wstate.Element) error) {
	tmp := newStore(c.store.addRef, c.store.release)
	key := storeKey{storeAgent(ctx), hwnd}
	return context.WithValue(ctx, stagedKey{}, tmp), func(before []wstate.Element) error {
		tmp.mu.Lock()
		next := tmp.states[key]
		delete(tmp.states, key)
		tmp.discarded = true
		tmp.mu.Unlock()
		if next == nil {
			return ErrSuperseded
		}
		release := next.elems
		var err error
		if before != nil {
			c.store.mu.Lock()
			prev := c.store.states[key]
			if prev == nil || !sameElements(prev.elements, before) {
				err = ErrSuperseded
			} else {
				release = prev.elems
				c.store.states[key] = next
				c.store.touch(key.agent, next)
			}
			c.store.mu.Unlock()
		}
		go c.RunFor(context.Background(), hwnd, func(_ *worker, _ *run) {
			for _, p := range release {
				c.store.release(p)
			}
		})
		return err
	}
}

func (c *Client) readStore(ctx context.Context) *store {
	if s, ok := ctx.Value(stagedKey{}).(*store); ok {
		return s
	}
	return c.store
}
