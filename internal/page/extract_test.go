package page

// Golden files for extract.js (ticket 26): each case loads a fixture page
// from testdata/extract into a headless browser of its own (a temporary
// profile, no window, file:// pages only), runs Extract on it as `winuse
// extract` does (in an isolated world; with --root through a node's
// backendNodeId) and compares extract.Render's text with
// testdata/extract/<case>.golden. `go test ./internal/page -run
// TestExtractGolden -update` rewrites the golden files.
//
// The browser is headlesstest's; with none, or under -short, the cases skip.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hoangvu12/winuse/internal/cdp"
	"github.com/hoangvu12/winuse/internal/cdp/headlesstest"
	"github.com/hoangvu12/winuse/internal/extract"
)

// extractCases are the golden cases: a fixture, the flags, and the CSS
// selector of the --root node ("" for none).
var extractCases = []struct {
	name, fixture, as, root string
	limit                   int
}{
	{name: "search", fixture: "search"},
	{name: "search-root-list", fixture: "search", root: "#results"},
	{name: "search-root-ancestor", fixture: "search", root: "main"},
	{name: "search-root-item", fixture: "search", root: "#results > li:nth-child(3)"},
	{name: "search-root-link", fixture: "search", root: "#results > li:nth-child(5) h3 a"},
	{name: "search-limit", fixture: "search", limit: 4},
	{name: "grid", fixture: "grid"},
	{name: "table", fixture: "table"},
	{name: "table-as-table", fixture: "table", as: "table"},
	{name: "table-spans", fixture: "table-spans", as: "table"},
	{name: "hn", fixture: "hn"},
	{name: "article", fixture: "article"},
	{name: "recipe", fixture: "recipe"},
	{name: "recipe-as-jsonld", fixture: "recipe", as: "jsonld"},
	{name: "recipe-root-ingredients", fixture: "recipe", root: "#ingredients"},
	{name: "wall", fixture: "wall"},
	{name: "qa", fixture: "qa"},
	{name: "repos", fixture: "repos"},
	// More items than extract.js reads: the total is a lower bound.
	{name: "huge-limit", fixture: "huge", limit: 3},
	// --root on a list inside one of several alike cards is that list;
	// --root on the card, whose tags are a small part of it, is an item of
	// the cards.
	{name: "cards-root-inner-list", fixture: "cards", root: "#cards > article:nth-child(2) ul.tags"},
	{name: "cards-root-card", fixture: "cards", root: "#cards > article:nth-child(2)"},
}

func TestExtractGolden(t *testing.T) {
	c, session := headlesstest.Start(t)
	dir, _ := filepath.Abs(filepath.Join("testdata", "extract"))
	loaded := ""
	for _, tc := range extractCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if loaded != tc.fixture {
				headlesstest.Load(t, ctx, c, session, filepath.Join(dir, tc.fixture+".html"))
				loaded = tc.fixture
			}
			var root *Origin
			if tc.root != "" {
				root = nodeOrigin(t, ctx, c, session, tc.root)
			}
			res, err := Extract(ctx, c, session, root, ExtractOptions{As: tc.as, Limit: tc.limit})
			if err != nil {
				t.Fatal(err)
			}
			hint := ""
			if root == nil {
				hint = "winuse get-window-state 301"
			}
			got, err := extract.Render(res, extract.Options{RootHint: hint})
			if err != nil {
				t.Fatal(err)
			}
			golden := filepath.Join(dir, tc.name+".golden")
			if *update {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (run with -update to write it)", err)
			}
			if got != strings.ReplaceAll(string(want), "\r\n", "\n") {
				t.Errorf("%s differs.\n--- got\n%s--- want\n%s", golden, got, want)
			}
		})
	}
}

// nodeOrigin is the Origin of the node a selector finds, as a Window
// State would record it.
func nodeOrigin(t *testing.T, ctx context.Context, c *cdp.Client, session, sel string) *Origin {
	t.Helper()
	res, err := c.CallSession(ctx, session, "Runtime.evaluate", map[string]any{"expression": fmt.Sprintf("document.querySelector(%q)", sel)})
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Result struct {
			ObjectID string `json:"objectId"`
		} `json:"result"`
	}
	json.Unmarshal(res, &r)
	if r.Result.ObjectID == "" {
		t.Fatalf("no node %s", sel)
	}
	res, err = c.CallSession(ctx, session, "DOM.describeNode", map[string]any{"objectId": r.Result.ObjectID})
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Node struct {
			BackendNodeID int64  `json:"backendNodeId"`
			FrameID       string `json:"frameId"`
		} `json:"node"`
	}
	json.Unmarshal(res, &d)
	frame, err := mainFrame(ctx, c, session)
	if err != nil {
		t.Fatal(err)
	}
	return &Origin{Client: c, SessionID: session, FrameID: frame.ID, BackendNodeID: d.Node.BackendNodeID}
}
