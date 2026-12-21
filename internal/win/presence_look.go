package win

import (
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	clusterTop = 8.0

	orbSize          = 40.0
	orbLobes         = 6
	orbLobeRadius    = 0.38
	orbLobeReach     = 0.6
	orbCoreRadius    = 0.64
	orbLobeBlend     = 0.12
	orbFillOpacity   = 0.94
	orbRimWideWidth  = 5.0
	orbRimWideScale  = 0.9
	orbRimWideAlpha  = 0.19
	orbRimThinWidth  = 2.5
	orbRimThinScale  = 0.95
	orbRimThinAlpha  = 0.2
	orbEdgeFrom      = 0.54
	orbEdgeAlpha     = 0.35
	orbHairline      = 1.0
	orbHairlineAlpha = 0.16
	orbShadowBlur    = 5.0
	orbShadowY       = 2.0
	orbShadowOpacity = 0.2
	orbGlyphSize     = 15.0
	orbGlyphRound    = 1.6
	orbGlyphLift     = 0.2

	labelGapY        = 6.0
	labelHeight      = 32.0
	labelPadX        = 14.0
	labelFontPx      = 14.0
	labelNameFace    = "Segoe UI Semibold"
	labelNameWeight  = 600
	labelHintFace    = "Segoe UI"
	labelHintWeight  = 400
	labelDot         = 8.0
	labelDotGap      = 6.0
	labelAgentGap    = 12.0
	labelAgentsShown = 3
	labelGroupGap    = 16.0
	labelKeyFontPx   = 11.5
	labelKeyPadX     = 6.0
	labelKeyHeight   = 20.0
	labelKeyCorner   = 5.0
	labelKeyGap      = 6.0
	labelKeyLead     = 8.0
	labelBorder      = 1.0
	labelShadowBlur  = 7.0
	labelShadowY     = 2.0
	labelMaxWidth    = 0.5

	shimmerDipTo = 0.42
)

var (
	orbBase        = color.RGBA{R: 0xDD, G: 0xE4, B: 0xEE, A: 0xFF}
	orbHairlineInk = color.RGBA{R: 0x1C, G: 0x2E, B: 0x4A, A: 0xFF}
	orbGlyphFrom   = color.RGBA{R: 0x1E, G: 0x48, B: 0x5E, A: 0xFF}
	orbGlyphTo     = color.RGBA{R: 0x08, G: 0x31, B: 0x56, A: 0xFF}

	orbIdleStops = []gradientStop{
		{0, color.RGBA{R: 0xC8, G: 0xDE, B: 0xF1, A: 0xFF}},
		{0.18, color.RGBA{R: 0xA9, G: 0xCB, B: 0xE1, A: 0xFF}},
		{0.32, color.RGBA{R: 0x98, G: 0xBB, B: 0xD4, A: 0xFF}},
		{0.5, color.RGBA{R: 0x88, G: 0xA7, B: 0xCB, A: 0xFF}},
		{0.68, color.RGBA{R: 0x7A, G: 0x96, B: 0xC2, A: 0xFF}},
		{0.85, color.RGBA{R: 0x93, G: 0xAD, B: 0xD3, A: 0xFF}},
		{1, color.RGBA{R: 0xB4, G: 0xC6, B: 0xDE, A: 0xFF}},
	}
	orbActiveStops = []gradientStop{
		{0, color.RGBA{R: 0x9B, G: 0xE3, B: 0xFB, A: 0xFF}},
		{0.18, color.RGBA{R: 0x63, G: 0xD3, B: 0xFB, A: 0xFF}},
		{0.32, color.RGBA{R: 0x4E, G: 0xCA, B: 0xFB, A: 0xFF}},
		{0.5, color.RGBA{R: 0x37, G: 0xA7, B: 0xFB, A: 0xFF}},
		{0.68, color.RGBA{R: 0x26, G: 0x81, B: 0xF5, A: 0xFF}},
		{0.85, color.RGBA{R: 0x4B, G: 0x9E, B: 0xF8, A: 0xFF}},
		{1, color.RGBA{R: 0x81, G: 0xBC, B: 0xF8, A: 0xFF}},
	}

	orbGlyphPoints = []fpoint{{X: 0, Y: 0}, {X: 1, Y: 0.4}, {X: 0.52, Y: 0.52}, {X: 0.4, Y: 1}}

	shimmerEdges = [4]float64{0.2, 0.4, 0.6, 0.8}
)

type labelTheme struct {
	fill                     color.RGBA
	fillOpacity              float64
	border                   color.RGBA
	borderOpacity            float64
	shadowOpacity            float64
	ink                      color.RGBA
	nameOpacity, hintOpacity float64
	keyFill, keyEdge, keyInk float64
}

var (
	labelLight = labelTheme{
		fill: color.RGBA{R: 0xF7, G: 0xF8, B: 0xFA, A: 0xFF}, fillOpacity: 0.86,
		border: color.RGBA{A: 0xFF}, borderOpacity: 0.09,
		shadowOpacity: 0.2,
		ink:           color.RGBA{R: 0x1A, G: 0x1B, B: 0x1F, A: 0xFF}, nameOpacity: 0.94, hintOpacity: 0.62,
		keyFill: 0.07, keyEdge: 0.2, keyInk: 0.8,
	}
	labelDark = labelTheme{
		fill: color.RGBA{R: 0x24, G: 0x26, B: 0x2A, A: 0xFF}, fillOpacity: 0.84,
		border: color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}, borderOpacity: 0.14,
		shadowOpacity: 0.34,
		ink:           color.RGBA{R: 0xF3, G: 0xF4, B: 0xF6, A: 0xFF}, nameOpacity: 0.96, hintOpacity: 0.64,
		keyFill: 0.1, keyEdge: 0.24, keyInk: 0.84,
	}
)

const (
	clusterDrop      = 10.0
	clusterEnter     = 420 * time.Millisecond
	orbEnterFrom     = 0.45
	labelDelay       = 140 * time.Millisecond
	labelPop         = 280 * time.Millisecond
	labelPopFrom     = 0.86
	labelResizeFrom  = 0.95
	springOvershoot  = 0.08
	springPeak       = 0.45
	presenceFadeIn   = 160 * time.Millisecond
	labelCollapse    = 90 * time.Millisecond
	labelDotScale    = 0.08
	orbCollapse      = 170 * time.Millisecond
	orbDotScale      = 0.18
	presenceFadeHold = 90 * time.Millisecond
	presenceFadeOut  = 200 * time.Millisecond
	orbTurn          = 36 * time.Second
	orbEnergyRise    = 150 * time.Millisecond
	orbEnergyHold    = 1500 * time.Millisecond
	orbEnergyFall    = 900 * time.Millisecond
	shimmerDip       = 1067 * time.Millisecond
	shimmerStagger   = 667 * time.Millisecond
	shimmerLoop      = 3600 * time.Millisecond
	presenceLinger   = 12 * time.Second
)

var (
	cursorArrowWingTop    = fpoint{X: 17, Y: 6.5}
	cursorArrowWingBottom = fpoint{X: 6.5, Y: 17}
)

const (
	cursorArrowNotch       = 2.6
	cursorArrowTipRadius   = 2.2
	cursorArrowWingRadius  = 3.4
	cursorArrowRim         = 1.2
	cursorArrowShadowOp    = 0.32
	cursorArrowShadowX     = 0.5
	cursorArrowShadowY     = 1.0
	cursorArrowShadowBlur  = 2.2
	cursorArrowCornerSteps = 8

	cursorDotRadius = 3.9
	cursorDotStep   = 1.0 / 16
	cursorSizeStep  = 0.01

	cursorNeedleRest      = 17.0
	cursorNeedleStretch   = 6.0
	cursorNeedleMax       = 100.0
	cursorNeedleThin      = 0.55
	cursorNeedleTail      = 0.35
	cursorNeedleSpeedFull = 6000.0
	cursorNeedleFrom      = 0.12
	cursorNeedleTo        = 0.5

	cursorTagSmear  = 0.45
	cursorTagThin   = 0.5
	cursorTagSquash = 0.35
	cursorTagDip    = 0.1

	cursorFlightShrink     = 0.8
	cursorFlightShrinkTime = 20 * time.Millisecond
	cursorFlightRoundFrom  = 0.3
	cursorFlightRoundTo    = 0.75

	cursorLandHold      = 160 * time.Millisecond
	cursorLandFrom      = 0.45
	cursorRegrow        = 600 * time.Millisecond
	cursorRegrowUnround = 90 * time.Millisecond
	cursorRegrowDamping = 0.43
	cursorRegrowFreq    = 6.96

	cursorPaceKnee    = 120.0
	cursorPaceDefault = "default"

	cursorPressDepth = 0.2
	cursorPressStep  = 0.05
	cursorPressDown  = 32 * time.Millisecond
	cursorPressUp    = 96 * time.Millisecond
	cursorPressGap   = 140 * time.Millisecond
	cursorPressQueue = 2

	cursorRingFrom        = 6.0
	cursorRingTo          = 26.0
	cursorRingWidth       = 2.0
	cursorRingRim         = 0.8
	cursorRingRimOpacity  = 0.7
	cursorRingOpacity     = 0.9
	cursorRingLift        = 0.1
	cursorRingSpan        = 350 * time.Millisecond
	cursorRingStillRadius = 12.0
	cursorRingStillSpan   = 150 * time.Millisecond

	cursorBurstStrokes = 6
	cursorBurstTurn    = 30.0
	cursorBurstFrom    = 10.0
	cursorBurstTo      = 21.0
	cursorBurstLength  = 5.0
	cursorBurstShrink  = 0.6
	cursorBurstWidth   = 1.8
	cursorBurstSpan    = 200 * time.Millisecond

	cursorAppearDuration = 200 * time.Millisecond
	cursorAppearFrom     = 0.6
	cursorFadeDuration   = 200 * time.Millisecond
)

type cursorPace struct{ at600, least, most time.Duration }

var cursorPaces = map[string]cursorPace{
	"deliberate": {at600: 340 * time.Millisecond, least: 250 * time.Millisecond, most: 400 * time.Millisecond},
	"default":    {at600: 90 * time.Millisecond, least: 90 * time.Millisecond, most: 90 * time.Millisecond},
	"fastest":    {at600: 50 * time.Millisecond, least: 50 * time.Millisecond, most: 50 * time.Millisecond},
}

// PresenceConfigName is the optional file in %LOCALAPPDATA%\winuse that
// overrides the presence overlay's accent colour, stop hint and linger:
//
//	{"accent": "#0A6ED1", "stopHint": "Esc to stop", "lingerSeconds": 12,
//	 "cursorSpeed": "deliberate" | "default" | "fastest"}
//
// Every key is optional; a missing or unreadable file keeps the defaults.
// It is read once per helper process.
const PresenceConfigName = "overlay.json"

type presenceConfig struct {
	accent   color.RGBA
	stopHint string
	linger   time.Duration
	pace     cursorPace
}

var defaultPresence = presenceConfig{
	accent:   color.RGBA{R: 0x0A, G: 0x6E, B: 0xD1, A: 0xFF},
	stopHint: "Esc to stop",
	linger:   presenceLinger,
	pace:     cursorPaces[cursorPaceDefault],
}

func parsePresenceConfig(data []byte) presenceConfig {
	c := defaultPresence
	var raw struct {
		Accent        string   `json:"accent"`
		StopHint      string   `json:"stopHint"`
		LingerSeconds *float64 `json:"lingerSeconds"`
		CursorSpeed   string   `json:"cursorSpeed"`
	}
	if json.Unmarshal(data, &raw) != nil {
		return c
	}
	if a, ok := ParseCursorColor(raw.Accent); ok {
		c.accent = a
	}
	if s := strings.TrimSpace(raw.StopHint); s != "" {
		c.stopHint = s
	}
	if raw.LingerSeconds != nil && *raw.LingerSeconds >= 0 && *raw.LingerSeconds <= 600 {
		c.linger = time.Duration(*raw.LingerSeconds * float64(time.Second))
	}
	if pace, ok := cursorPaces[strings.TrimSpace(raw.CursorSpeed)]; ok {
		c.pace = pace
	}
	return c
}

var presence = loadPresenceConfig()

func loadPresenceConfig() presenceConfig {
	dir := os.Getenv("LOCALAPPDATA")
	if dir == "" || testing.Testing() {
		return defaultPresence
	}
	data, err := os.ReadFile(filepath.Join(dir, "winuse", PresenceConfigName))
	if err != nil {
		return defaultPresence
	}
	return parsePresenceConfig(data)
}

// PresenceLinger is how long the presence overlay stays after an Agent's
// last Action.
func PresenceLinger() time.Duration { return presence.linger }
