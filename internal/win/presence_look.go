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

// Every value here is winuse's own pick for the presence overlay (the edge
// glow and the status pill), chosen to look right rather than measured
// from another product. Lengths are logical pixels, scaled by dpi/96.
const (
	pillHeight      = 36.0
	pillCorner      = 10.0
	pillPadX        = 16.0
	pillGap         = 7.0
	pillTop         = 12.0
	pillFontPx      = 14.0
	pillMaxWidth    = 0.7
	pillRimOpacity  = 0.30
	pillShadowBlur  = 10.0
	pillShadowDrop  = 3.0
	pillShadowAlpha = 0.30
	pillSeparator   = "·"
	pillDotOpacity  = 0.7
	pillSlide       = 6.0

	glowThickness  = 30.0
	glowPeak       = 0.55
	glowFalloff    = 2.2
	glowLift       = 0.18
	glowBreathLow  = 0.55
	glowBreathHigh = 1.0

	sheenWidth   = 64.0
	sheenOpacity = 0.20
)

const (
	presenceFadeIn     = 180 * time.Millisecond
	presenceFadeOut    = 220 * time.Millisecond
	presenceBreath     = 3200 * time.Millisecond
	presenceSheenSweep = 1100 * time.Millisecond
	presenceSheenRest  = 3400 * time.Millisecond
	presenceLinger     = 12 * time.Second
)

// PresenceConfigName is the optional file in %LOCALAPPDATA%\winuse that
// overrides the presence overlay's accent colour, wording and linger:
//
//	{"accent": "#2F6FD6", "status": "{agent} is using your computer",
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
	accent:     color.RGBA{R: 0x2F, G: 0x6F, B: 0xD6, A: 0xFF},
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

// loadPresenceConfig reads the config file; test binaries keep the
// defaults so their results never depend on the user's file.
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
