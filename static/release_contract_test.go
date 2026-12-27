package staticassets_test

import (
	"strings"
	"testing"
)

func TestV07ReleaseLabelsStandAppBeta(t *testing.T) {
	shooter := readRepoFile(t, "static", "shooter.js")
	mustContain(t, shooter, "Stand-App (Beta) laden",
		"the stand page download must name the beta app")
	mustContain(t, shooter, `href="/stand.apk"`,
		"the beta label stays on the existing stand.apk URL")

	stringsXML := readRepoFile(t, "android", "app", "src", "main", "res", "values", "strings.xml")
	mustContain(t, stringsXML, ">Stand Beta<",
		"the launcher name is Stand Beta")

	gradle := readRepoFile(t, "android", "app", "build.gradle.kts")
	mustContain(t, gradle, `versionName = "0.7-beta"`,
		"the shipped APK version is the v0.7 beta")

	service := readRepoFile(t, "android", "app", "src", "main", "java", "org", "meisterschuetzen", "stand", "SensorService.kt")
	mustContain(t, service, "getString(R.string.app_name)",
		"the foreground notification uses the launcher name")

	missing := readRepoFile(t, "api", "stand_apk.go")
	mustContain(t, missing, "Stand-App (Beta) nicht gefunden",
		"a missing APK answer names the beta app")
}

func TestV07InstallerPublishesTheReleaseTag(t *testing.T) {
	script := readRepoFile(t, "install.sh")
	mustContain(t, script, "https://raw.githubusercontent.com/patrick-mai/srdashboard/v0.7/install.sh",
		"the one-liner fetches install.sh from the v0.7 tag")
	mustContain(t, script, "${SRD_REF:-v0.7}",
		"Linux defaults to the v0.7 release")
	mustContain(t, script, "else { 'v0.7' }",
		"Windows defaults to the v0.7 release")
	mustContain(t, script, "refs/${kind}/${ref}.tar.gz",
		"a version ref downloads refs/tags, not a branch")
	mustContain(t, script, `refs/$Kind/$Ref.zip`,
		"the Windows archive uses the same tag-or-branch split")

	notes := readRepoFile(t, "CHANGELOG.md")
	mustContain(t, notes, "## v0.7",
		"the release notes live under v0.7")
	mustContain(t, notes, "Stand Beta",
		"the changelog names the beta app")
	mustContain(t, notes, "Stufe A sind die ganzen Ringe 3 bis 10",
		"the changelog names the wider Tannebaum stages")
	if strings.Contains(notes, "Ein v0.6-Release gibt es noch nicht") {
		t.Fatal("changelog still says v0.6 is not released")
	}

	readme := readRepoFile(t, "README.md")
	mustContain(t, readme, "patrick-mai/srdashboard/v0.7/install.sh",
		"the README install command is the v0.7 release")
	mustContain(t, readme, "Stand Beta",
		"the README names the beta launcher")
	mustContain(t, readme, "whole rings 3–10",
		"the README Tannebaum rules match the wider stage A")
}

func TestTannebaumShipsPaintedTree(t *testing.T) {
	for _, plugin := range []string{"tannebaum-einzel", "tannebaum-team"} {
		view := readRepoFile(t, "plugins", plugin, "view.js")
		mustContain(t, view, "tannebaum.png",
			plugin+" draws the painted tree")
		book := readRepoFile(t, "plugins", plugin, "rulebook.json")
		mustContain(t, book, "Stufe A: ganze Ringe 3 bis 10.",
			plugin+" rulebook names stage A from ring 3")
		mustContain(t, book, "Stufe B: halbe Ringe 6.0 bis 10.0.",
			plugin+" rulebook names stage B from 6.0")
	}
}
