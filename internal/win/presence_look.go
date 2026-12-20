package win

import (
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	pillHeight        = 44.0
	pillCorner        = 7.0
	pillPadX          = 16.0
	pillGap           = 11.0
	pillTop           = 52.0
	pillFace          = "Segoe UI"
	pillFontPx        = 15.0
	pillStatusWeight  = 400
	pillHintWeight    = 700
	pillMaxWidth      = 0.7
	pillHaloBlur      = 9.0
	pillHaloOpacity   = 0.6
	pillHaloLift      = 0.55
	pillStatusOpacity = 0.86
	pillSeparator     = "•"
	pillDotOpacity    = 0.8
	pillSlide         = 6.0

	glowThickness  = 30.0
	glowPeak       = 0.55
	glowFalloff    = 2.2
	glowLift       = 0.18
	glowBreathLow  = 0.55
	glowBreathHigh = 1.0

	shimmerWidth   = 72.0
	shimmerOpacity = 0.55
)

var shimmerBands = []float64{1, 0.6, 0.3}

const (
	presenceFadeIn     = 180 * time.Millisecond
	presenceFadeOut    = 220 * time.Millisecond
	presenceBreath     = 3200 * time.Millisecond
	presenceSheenSweep = 1400 * time.Millisecond
	presenceSheenRest  = 3000 * time.Millisecond
	presenceLinger     = 12 * time.Second
)

// The Agent Cursor's look, logical pixels off the tip: a rounded ink
// arrowhead with no stem, a white rim and a soft shadow. A hop stretches it
// into a needle along the way it goes, lands as a dot and springs the
// arrow back out of the tip.
var (
	cursorArrowWingTop    = fpoint{X: 17, Y: 6.5}
	cursorArrowWingBottom = fpoint{X: 6.5, Y: 17}
	cursorArrowFill       = color.RGBA{R: 0x10, G: 0x11, B: 0x13, A: 0xFF}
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

	cursorRingFrom    = 9.0
	cursorRingTo      = 28.0
	cursorRingWidth   = 1.2
	cursorRingOpacity = 0.55
	cursorRingLift    = 0.1
	cursorRingSpan    = 260 * time.Millisecond

	cursorAppearDuration = 200 * time.Millisecond
	cursorAppearFrom     = 0.6
	cursorFadeDuration   = 200 * time.Millisecond
)

// cursorPace is how long a hop takes: at600 for 600 logical pixels,
// growing with the log of the distance, within least and most.
type cursorPace struct{ at600, least, most time.Duration }

var cursorPaces = map[string]cursorPace{
	"deliberate": {at600: 340 * time.Millisecond, least: 250 * time.Millisecond, most: 400 * time.Millisecond},
	"default":    {at600: 90 * time.Millisecond, least: 90 * time.Millisecond, most: 90 * time.Millisecond},
	"fastest":    {at600: 50 * time.Millisecond, least: 50 * time.Millisecond, most: 50 * time.Millisecond},
}

// PresenceConfigName is the optional file in %LOCALAPPDATA%\winuse that
// overrides the presence overlay's accent colour, wording and linger:
//
//	{"accent": "#0A6ED1","status": "{agent} is using your computer",
//	 "statusMany": "{agents} are using your computer",
//	 "stopHint": "Esc to stop", "lingerSeconds": 12,
//	 "cursorSpeed": "deliberate" | "default" | "fastest"}
//
// Every key is optional; a missing or unreadable file keeps the defaults.
// It is read once per helper process.
const PresenceConfigName = "overlay.json"

type presenceConfig struct {
	accent     color.RGBA
	status     string
	statusMany string
	stopHint   string
	linger     time.Duration
	pace       cursorPace
}

var defaultPresence = presenceConfig{
	accent:     color.RGBA{R: 0x0A, G: 0x6E, B: 0xD1, A: 0xFF},
	status:     "{agent} is using your computer",
	statusMany: "{agents} are using your computer",
	stopHint:   "Esc to stop",
	linger:     presenceLinger,
	pace:       cursorPaces[cursorPaceDefault],
}

func parsePresenceConfig(data []byte) presenceConfig {
	c := defaultPresence
	var raw struct {
		Accent        string   `json:"accent"`
		Status        string   `json:"status"`
		StatusMany    string   `json:"statusMany"`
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
	if s := strings.TrimSpace(raw.Status); s != "" {
		c.status = s
		c.statusMany = s
	}
	if s := strings.TrimSpace(raw.StatusMany); s != "" {
		c.statusMany = s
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

func presenceStatus(c presenceConfig, names []string) string {
	switch len(names) {
	case 0:
		return strings.ReplaceAll(c.status, "{agent}", "winuse")
	case 1:
		return strings.ReplaceAll(c.status, "{agent}", names[0])
	}
	joined := names[0] + " and " + names[1]
	if len(names) == 3 {
		joined = names[0] + ", " + names[1] + " and " + names[2]
	} else if len(names) > 3 {
		joined = names[0] + ", " + names[1] + " and " + strconv.Itoa(len(names)-2) + " others"
	}
	s := strings.ReplaceAll(c.statusMany, "{agents}", joined)
	return strings.ReplaceAll(s, "{agent}", joined)
}

// PresenceLinger is how long the presence overlay stays after an Agent's
// last Action.
func PresenceLinger() time.Duration { return presence.linger }
