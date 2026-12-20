package win

import (
	"encoding/json"
	"image/color"
	"math"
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

// The Agent Cursor's look, logical pixels off the tip: an ink dart with a
// white rim, a soft shadow below and a fog in the Agent's colour.
var (
	cursorArrowWingTop    = fpoint{X: 15.5, Y: 5.5}
	cursorArrowWingBottom = fpoint{X: 5.5, Y: 15.5}
	cursorArrowFill       = color.RGBA{R: 0x17, G: 0x18, B: 0x1B, A: 0xFF}
)

const (
	cursorArrowNotch       = 3.0
	cursorArrowTipRadius   = 1.3
	cursorArrowWingRadius  = 2.2
	cursorArrowRim         = 1.6
	cursorArrowShadowOp    = 0.22
	cursorArrowShadowOff   = 1.0
	cursorArrowShadowBlur  = 1.8
	cursorArrowCornerSteps = 6
	cursorFogNear          = 3.5
	cursorFogNearOp        = 0.75
	cursorFogFar           = 10.0
	cursorFogFarOp         = 0.4
	cursorFogLift          = 0.15
)

// The Agent Cursor's motion. A move longer than cursorScootReach is a
// hook (cursor_motion.go); its handles and bow are fractions of the
// distance, the "Against" parts growing as the move runs against the
// arrow's heading.
const (
	cursorTravelBase      = 170 * time.Millisecond
	cursorTravelPerPx     = 0.30
	cursorTravelMin       = 220 * time.Millisecond
	cursorTravelMax       = 620 * time.Millisecond
	cursorSpringSharpness = 7.0

	cursorScootReach = 160.0
	cursorScootTilt  = 22 * math.Pi / 180

	cursorHookLead        = 0.18
	cursorHookLeadAgainst = 0.22
	cursorHookLeadMax     = 360.0
	cursorHookLand        = 0.12
	cursorHookLandAgainst = 0.10
	cursorHookLandMax     = 220.0
	cursorHookHandleMin   = 24.0
	cursorHookBow         = 0.08
	cursorHookBowAgainst  = 0.18
	cursorHookFlow        = 0.26
	cursorHookApexLead    = 0.12
	cursorHookAgainstBias = 0.1
	cursorHookInset       = 12.0

	cursorMorphSpeed   = 4200.0
	cursorMorphStretch = 0.32
	cursorMorphSquash  = 0.28
	cursorMorphStep    = 1.0 / 20

	cursorLandDepth  = 0.35
	cursorLandDecay  = 90 * time.Millisecond
	cursorLandPeriod = 220 * time.Millisecond
	cursorLandSpan   = 360 * time.Millisecond

	cursorThinkSway   = 8 * math.Pi / 180
	cursorThinkPeriod = 620 * time.Millisecond
	cursorThinkSpan   = 1300 * time.Millisecond

	cursorAppearDuration = 240 * time.Millisecond
	cursorAppearFrom     = 0.5

	cursorTrailOn        = true
	cursorTrailSpan      = 70 * time.Millisecond
	cursorTrailMinLength = 24.0
	cursorTrailWidthMin  = 1.0
	cursorTrailWidthMax  = 7.0
	cursorTrailAlpha     = 0.30
	cursorTrailLift      = 0.45

	cursorPressDuration = 667 * time.Millisecond
	cursorFadeDuration  = 200 * time.Millisecond
)

var (
	cursorPressTimes  = []float64{0, 0.35, 0.6, 1}
	cursorPressValues = []float64{1, 0.93, 1.03, 1}
)

// PresenceConfigName is the optional file in %LOCALAPPDATA%\winuse that
// overrides the presence overlay's accent colour, wording and linger:
//
//	{"accent": "#0A6ED1","status": "{agent} is using your computer",
//	 "statusMany": "{agents} are using your computer",
//	 "stopHint": "Esc to stop", "lingerSeconds": 12}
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
}

var defaultPresence = presenceConfig{
	accent:     color.RGBA{R: 0x0A, G: 0x6E, B: 0xD1, A: 0xFF},
	status:     "{agent} is using your computer",
	statusMany: "{agents} are using your computer",
	stopHint:   "Esc to stop",
	linger:     presenceLinger,
}

func parsePresenceConfig(data []byte) presenceConfig {
	c := defaultPresence
	var raw struct {
		Accent        string   `json:"accent"`
		Status        string   `json:"status"`
		StatusMany    string   `json:"statusMany"`
		StopHint      string   `json:"stopHint"`
		LingerSeconds *float64 `json:"lingerSeconds"`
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
