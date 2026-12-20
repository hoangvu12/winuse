package browser

import "testing"

func TestIsTabTarget(t *testing.T) {
	for _, c := range []struct {
		typ, url      string
		tabID         bool
		tab, internal bool
	}{
		{"page", "https://docs.test/", false, true, false},
		{"page", "about:blank", false, true, false},
		{"page", "chrome://newtab/", false, true, true},
		{"page", "chrome://new-tab-page/", false, true, true},
		{"page", "edge://newtab/", false, true, true},
		{"page", "chrome://settings/passwords", false, true, true},
		{"page", "chrome://tab-search.top-chrome/", false, false, true},
		{"page", "chrome://Read-Later.Top-Chrome/", false, false, true},
		{"page", "devtools://devtools/bundled/devtools_app.html", false, false, true},
		{"page", "chrome-extension://abcdefghijklmnop/popup.html", false, false, true},
		{"page", "chrome-untrusted://lens-overlay/", false, false, true},
		// Through the extension a tabId proves a tab of the strip.
		{"page", "chrome-extension://abcdefghijklmnop/options.html", true, true, true},
		{"page", "chrome://newtab/", true, true, true},
		{"service_worker", "https://a.test/sw.js", false, false, false},
		{"iframe", "https://pay.test/", false, false, false},
	} {
		tab, internal := IsTabTarget(c.typ, c.url, c.tabID)
		if tab != c.tab || (tab && internal != c.internal) {
			t.Errorf("IsTabTarget(%q, %q, %v) = %v, %v; want %v, %v", c.typ, c.url, c.tabID, tab, internal, c.tab, c.internal)
		}
	}
}
