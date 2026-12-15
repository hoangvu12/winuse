package uia

import (
	"context"
	"errors"
	"testing"

	"github.com/hoangvu12/winuse/internal/wstate"
)

func TestChangePublishesOnlyTheReturnedIndexes(t *testing.T) {
	c := testClient(func() (*worker, error) { return startFakeWorker(), nil })
	defer c.Close()
	ctx := context.Background()
	install := func(ctx context.Context, name string) {
		c.readStore(ctx).install(defaultAgent, 101, c.store.beginRead(), []comPtr{nil}, []wstate.Element{{Name: name}}, false)
	}
	read := func(want string) {
		t.Helper()
		els, ok := c.StoredElements(ctx, 101)
		if !ok || els[0].Name != want {
			t.Fatalf("got %v, want %s", els, want)
		}
	}
	install(ctx, "old")
	_, all, _, _ := c.ChangeBaseline(ctx, 101)
	p, finish := c.StageRead(ctx, 101)
	install(p, "new")
	read("old")
	frame, _, _, _ := c.ChangeBaseline(p, 101)
	if err := c.SplicePage(p, 101, frame, []wstate.Element{{Name: "Page"}}, []int{-1}, map[int]any{0: "link"}, false); err != nil {
		t.Fatal(err)
	}
	if err := finish(all); err != nil {
		t.Fatal(err)
	}
	read("Page")
	if o, e := c.ElementOrigin(ctx, 101, 0); e != nil || o != "link" {
		t.Fatalf("%v %v", o, e)
	}
	_, all, _, _ = c.ChangeBaseline(ctx, 101)
	p, finish = c.StageRead(ctx, 101)
	install(p, "late")
	install(ctx, "newer")
	if err := finish(all); !errors.Is(err, ErrSuperseded) {
		t.Fatal(err)
	}
	read("newer")
}
