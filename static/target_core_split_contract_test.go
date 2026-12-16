package staticassets_test

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// target-core*.js are classic scripts sharing one global scope. index.html
// loads them in a fixed order for master/compact/shooter only.
var targetCoreLoadOrder = []string{
	"target-core.js",
	"target-core-shot.js",
	"target-core-discipline.js",
	"target-core-scheibe.js",
	"target-core-chart.js",
	"target-core-series.js",
	"target-core-panels.js",
	"target-core-aim.js",
	"target-core-export.js",
}

func TestTargetCoreModulesListedInLoadOrder(t *testing.T) {
	files := targetCoreFiles(t)
	if len(files) != len(targetCoreLoadOrder) {
		t.Fatalf("target-core*.js on disk (%d) != load order list (%d): update index.html + this test", len(files), len(targetCoreLoadOrder))
	}
	index := readRepoFile(t, "static", "index.html")
	last := -1
	for _, name := range targetCoreLoadOrder {
		pos := strings.Index(index, "'/"+name+"'")
		if pos < 0 {
			t.Fatalf("index.html does not load /%s", name)
		}
		if pos <= last {
			t.Fatalf("/%s is out of order in index.html", name)
		}
		last = pos
	}
	for _, f := range files {
		base := filepath.Base(f)
		found := false
		for _, n := range targetCoreLoadOrder {
			if n == base {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s is not in the index.html load order", base)
		}
	}
}

func TestTargetCoreExportDefinedOnceAtEnd(t *testing.T) {
	re := regexp.MustCompile(`(?m)^window\.SRCore\s*=`)
	total := 0
	for _, f := range targetCoreFiles(t) {
		name := filepath.Base(f)
		body := readRepoFile(t, "static", name)
		n := len(re.FindAllString(body, -1))
		total += n
		if n > 0 && name != "target-core-export.js" {
			t.Fatalf("window.SRCore assigned in %s; only target-core-export.js (loaded last) may export", name)
		}
		if regexp.MustCompile(`(?m)^\(function`).MatchString(body) {
			t.Fatalf("%s must stay a classic global-scope script, not an IIFE", name)
		}
	}
	if total != 1 {
		t.Fatalf("window.SRCore must be assigned exactly once, got %d", total)
	}
}

func TestIndexRouteSpecificScriptLoading(t *testing.T) {
	index := readRepoFile(t, "static", "index.html")
	mustContain(t, index, `<script src="/auth.js"></script>`, "auth.js always loads")
	mustContain(t, index, `<script src="/app.js"></script>`, "app.js always loads (SRDisplay/SRMode)")
	mustContain(t, index, "scripts = ['/config-editor.js', '/config-page.js'];",
		"config route loads only the config editor + page")
	mustContain(t, index, "scripts = ['/wps.js'];", "wps route loads only wps.js")
	mustContain(t, index, "'/plugin-shell.js', '/rulebook.js'",
		"master/compact/shooter load plugin-shell + rulebook after target-core")
	if regexp.MustCompile(`<script[^>]+src="[^"]*\?v=`).MatchString(index) ||
		regexp.MustCompile(`<link[^>]+href="[^"]*\?v=`).MatchString(index) ||
		regexp.MustCompile(`'/[a-z-]+\.js\?v=`).MatchString(index) {
		t.Fatal("index.html must not use ad-hoc ?v= cache-bust strings (API sends no-cache)")
	}
	// Static <script> tags must not pull in the heavy modules for config/wps.
	for _, bad := range []string{`src="/target-core`, `src="/plugin-shell.js"`, `src="/rulebook.js"`, `src="/config-editor.js"`} {
		mustNotContain(t, index, bad, "heavy scripts load route-specifically via the inline loader")
	}
}

func TestMasterUsesSRCoreMasterdisplayHelpers(t *testing.T) {
	master := readRepoFile(t, "static", "master.js")
	for _, name := range []string{"isCondensedMasterdisplayPlugin", "condensedMasterdisplayApi", "inactiveRangeSet", "isRangeInactive"} {
		mustNotContain(t, master, "function "+name+"(", "master.js must call core."+name+" instead of redefining it")
		mustContain(t, readRepoFile(t, "static", "target-core-export.js"), name+",",
			"SRCore must export "+name)
		mustContain(t, master, "core."+name+"(", "master.js uses the SRCore helper")
	}
}
