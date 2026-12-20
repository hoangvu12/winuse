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
