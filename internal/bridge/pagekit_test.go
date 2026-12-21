package bridge_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hoangvu12/winuse/internal/cdp/headlesstest"
)

func TestTheTabIconKeepsTheSitesIconUnderEveryBadge(t *testing.T) {
	c, session := headlesstest.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	blue := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for i := range blue.Pix {
		blue.Pix[i] = []byte{0, 0, 255, 255}[i%4]
	}
	var icon bytes.Buffer
	png.Encode(&icon, blue)
	page := filepath.Join(t.TempDir(), "site.html")
	html := `<html><head><link rel="icon" href="data:image/png;base64,` + base64.StdEncoding.EncodeToString(icon.Bytes()) + `"></head><body></body></html>`
	if err := os.WriteFile(page, []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
	headlesstest.Load(t, ctx, c, session, page)

	kit, err := os.ReadFile(filepath.Join("extension", "pagekit.js"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := headlesstest.Eval(ctx, c, session, string(kit)); err != nil {
		t.Fatal(err)
	}
	v, err := headlesstest.Eval(ctx, c, session, `(async () => {
		const kit = globalThis.__winuseKit;
		const pixel = async () => {
			const img = new Image();
			img.src = document.querySelector('link[rel~="icon"][data-winuse]').href;
			await img.decode();
			const g = document.createElement("canvas").getContext("2d");
			g.drawImage(img, 0, 0);
			return Array.from(g.getImageData(12, 12, 1, 1).data);
		};
		const seen = {};
		for (const [state, color] of [["working", "#d93025"], ["working", "#188038"], ["kept", "#188038"], ["handover", "#188038"]]) {
			await kit.badge(state, color);
			seen[state + " " + color] = await pixel();
		}
		return seen;
	})()`)
	if err != nil {
		t.Fatal(err)
	}
	var seen map[string][4]uint8
	if err := json.Unmarshal(v, &seen); err != nil || len(seen) != 4 {
		t.Fatalf("badge pixels %s: %v", v, err)
	}
	for badge, p := range seen {
		if got := (color.RGBA{p[0], p[1], p[2], p[3]}); got != (color.RGBA{0, 0, 255, 255}) {
			t.Errorf("the %s badge's icon shows %v away from its dot, want the site's own icon (blue)", badge, got)
		}
	}
}
