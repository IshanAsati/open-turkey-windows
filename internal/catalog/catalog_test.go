// catalog_test.go — tests for the curated lists and their normalisation.
//
// No build tag: the catalogue is pure data, so these run on every platform and
// keep the picker's contract (normalised names, no duplicates) pinned down.
package catalog

import (
	"strings"
	"testing"
)

// TestCuratedAppsAreNormalised checks the process names match what the blocker
// compares against: lower case, no ".exe", no whitespace.
func TestCuratedAppsAreNormalised(t *testing.T) {
	for _, app := range CuratedApps() {
		if app.Name != strings.ToLower(app.Name) {
			t.Errorf("app %q is not lower case", app.Name)
		}
		if strings.HasSuffix(app.Name, ".exe") {
			t.Errorf("app %q still has the .exe suffix", app.Name)
		}
		if strings.TrimSpace(app.Name) != app.Name {
			t.Errorf("app %q has leading or trailing whitespace", app.Name)
		}
		if app.Display == "" {
			t.Errorf("app %q has no display name", app.Name)
		}
		if app.Category == "" {
			t.Errorf("app %q has no category", app.Name)
		}
		if app.Running {
			t.Errorf("app %q is marked running by the static catalogue", app.Name)
		}
	}
}

// TestCuratedAppsAreUnique guards against a copy-paste duplicate in the list.
func TestCuratedAppsAreUnique(t *testing.T) {
	seen := make(map[string]bool)

	for _, app := range CuratedApps() {
		if seen[app.Name] {
			t.Errorf("duplicate app %q in the curated list", app.Name)
		}
		seen[app.Name] = true
	}
}

// TestCuratedAppsContainsExpected checks the entries the task requires.
func TestCuratedAppsContainsExpected(t *testing.T) {
	have := make(map[string]bool)
	for _, app := range CuratedApps() {
		have[app.Name] = true
	}

	for _, want := range []string{"discord", "slack", "steam", "telegram", "spotify"} {
		if !have[want] {
			t.Errorf("curated apps are missing %q", want)
		}
	}
}

// TestNormalizeProcess covers the forms a user or a process list can produce.
func TestNormalizeProcess(t *testing.T) {
	cases := map[string]string{
		"Discord":     "discord",
		"DISCORD.EXE": "discord",
		"  slack  ":   "slack",
		"Steam.exe":   "steam",
		"":            "",
		"code":        "code",
	}

	for input, want := range cases {
		if got := NormalizeProcess(input); got != want {
			t.Errorf("NormalizeProcess(%q) = %q, want %q", input, got, want)
		}
	}
}

// TestMergeAppsMarksRunning checks that a curated app picks up the running flag
// and that unknown processes are appended as live entries.
func TestMergeAppsMarksRunning(t *testing.T) {
	curated := []App{
		{Name: "discord", Display: "Discord", Category: "Chat", Source: SourceCurated},
		{Name: "steam", Display: "Steam", Category: "Games", Source: SourceCurated},
	}

	merged := MergeApps(curated, []string{"Discord.EXE", "notepad", "discord"})

	byName := make(map[string]App)
	for _, app := range merged {
		byName[app.Name] = app
	}

	if _, ok := byName["discord"]; !ok {
		t.Fatal("discord disappeared from the merged list")
	}
	if !byName["discord"].Running {
		t.Error("discord should be marked running")
	}
	if byName["steam"].Running {
		t.Error("steam should not be marked running")
	}
	if _, ok := byName["notepad"]; !ok {
		t.Error("notepad should be appended as a live process")
	}
	if byName["notepad"].Source != SourceRunning {
		t.Errorf("notepad source = %q, want %q", byName["notepad"].Source, SourceRunning)
	}

	// Deduplication: "Discord.EXE" and "discord" must collapse into one entry.
	count := 0
	for _, app := range merged {
		if app.Name == "discord" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("discord appears %d times, want 1", count)
	}
}

// TestMergeAppsSortedCaseInsensitively keeps the picker order stable.
func TestMergeAppsSortedCaseInsensitively(t *testing.T) {
	merged := MergeApps(nil, []string{"Zebra", "apple", "Mango"})

	got := make([]string, 0, len(merged))
	for _, app := range merged {
		got = append(got, app.Name)
	}

	want := []string{"apple", "mango", "zebra"}
	if len(got) != len(want) {
		t.Fatalf("unexpected length: got %d, want %d", len(got), len(want))
	}

	for i := range want {
		if got[i] != want[i] {
			t.Errorf("position %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestCuratedSitesAreNormalised checks every curated domain is a bare host.
func TestCuratedSitesAreNormalised(t *testing.T) {
	for _, site := range CuratedSites() {
		if site.Domain != NormalizeDomain(site.Domain) {
			t.Errorf("site %q is not normalised (%q)", site.Domain, NormalizeDomain(site.Domain))
		}
		if strings.Contains(site.Domain, "://") {
			t.Errorf("site %q still has a scheme", site.Domain)
		}
		if strings.HasPrefix(site.Domain, "www.") {
			t.Errorf("site %q still has the www prefix", site.Domain)
		}
		if site.Display == "" || site.Category == "" {
			t.Errorf("site %q is missing display or category", site.Domain)
		}
	}
}

// TestCuratedSitesContainsExpected checks the domains the task requires.
func TestCuratedSitesContainsExpected(t *testing.T) {
	have := make(map[string]bool)
	for _, site := range CuratedSites() {
		have[site.Domain] = true
	}

	required := []string{
		"facebook.com", "instagram.com", "x.com", "tiktok.com", "reddit.com",
		"youtube.com", "netflix.com", "twitch.tv",
		"store.steampowered.com", "epicgames.com",
		"news.ycombinator.com",
		"amazon.com", "ebay.com",
		"web.whatsapp.com", "discord.com", "web.telegram.org",
	}

	for _, want := range required {
		if !have[want] {
			t.Errorf("curated sites are missing %q", want)
		}
	}
}

// TestSitesByCategoryUsesDeclaredOrder makes sure the picker's grouping agrees
// with the category list it renders from.
func TestSitesByCategoryUsesDeclaredOrder(t *testing.T) {
	grouped := SitesByCategory()

	for _, category := range SiteCategories() {
		if len(grouped[category]) == 0 {
			t.Errorf("category %q is declared but has no sites", category)
		}
	}

	total := 0
	for _, sites := range grouped {
		total += len(sites)
	}

	if total != len(CuratedSites()) {
		t.Errorf("grouped %d sites, catalogue has %d", total, len(CuratedSites()))
	}
}

// TestNormalizeDomain checks the wrapper really delegates to the blocker rule.
func TestNormalizeDomain(t *testing.T) {
	cases := map[string]string{
		"https://www.Example.com/path": "www.example.com",
		"example.com:443":              "example.com",
		"  example.com.  ":             "example.com",
		"EXAMPLE.COM":                  "example.com",
	}

	for input, want := range cases {
		if got := NormalizeDomain(input); got != want {
			t.Errorf("NormalizeDomain(%q) = %q, want %q", input, got, want)
		}
	}
}

// TestIsCriticalProcess makes sure the UI cannot offer a machine-killing name.
func TestIsCriticalProcess(t *testing.T) {
	for _, name := range []string{"lsass", "csrss.exe", "WinLogon", "explorer"} {
		if !IsCriticalProcess(name) {
			t.Errorf("IsCriticalProcess(%q) = false, want true", name)
		}
	}

	for _, name := range []string{"discord", "chrome", "notepad"} {
		if IsCriticalProcess(name) {
			t.Errorf("IsCriticalProcess(%q) = true, want false", name)
		}
	}
}
