package win

import "golang.org/x/sys/windows/registry"

// TextScale is Windows' text size (Settings > Accessibility > Text size)
// as a factor: 1 at 100 %. Chromium browsers scale their windows by it on
// top of the display's DPI, so their window bounds in DIPs are the
// physical rectangle over DPI/96 times this.
func TextScale() float64 {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Accessibility`, registry.QUERY_VALUE)
	if err != nil {
		return 1
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("TextScaleFactor")
	if err != nil {
		return 1
	}
	return float64(v) / 100
}
