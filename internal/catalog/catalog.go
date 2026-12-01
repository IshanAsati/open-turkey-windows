// Package catalog provides the lists of apps and websites that the graphical
// interface offers as ready-to-block choices.
//
// WHY A SEPARATE PACKAGE
// The pickers need two kinds of data: a curated, human-meaningful catalogue of
// common distractions, and the live list of processes actually running on the
// machine. Neither belongs in internal/gui, because the enforcement code (and
// any future TUI) should be able to reuse the same names without pulling in the
// Win32 widget toolkit. It is also the natural home for the small amount of
// normalisation the pickers need.
//
// NORMALISATION CONTRACT
// The database stores process names WITHOUT the ".exe" suffix and in lower case
// — that is exactly what internal/blocker compares against when it enumerates
// image names (see normalizarNomeProcesso in process_windows.go). Every name
// that leaves this package therefore goes through NormalizeProcess, and every
// domain goes through blocker.NormalizarDominio before it reaches the database.
package catalog

import (
	"sort"
	"strings"

	"github.com/brunodcdo/open-turkey/internal/blocker"
)

// --------------------------------------------------------------------------
// Apps
// --------------------------------------------------------------------------

// AppSource says where an App entry came from, so the picker can label it.
type AppSource string

const (
	// SourceCurated marks an entry from the hand-written list below.
	SourceCurated AppSource = "curated"
	// SourceRunning marks an entry discovered by enumerating live processes.
	SourceRunning AppSource = "running"
)

// App is one selectable application in the app picker.
type App struct {
	// Name is the normalised process name stored in the database: lower case,
	// no ".exe" suffix. This is the value that gets written to the block.
	Name string

	// Display is the human-readable label, e.g. "Discord". Falls back to Name
	// when nothing nicer is known.
	Display string

	// Category groups curated entries in the picker ("Chat", "Games", ...).
	Category string

	// Running reports whether a process with this image name is alive right now.
	Running bool

	// Source records whether the entry came from the curated list, from the
	// live process scan, or both (in which case it is SourceCurated but
	// Running is true).
	Source AppSource
}

// curatedApp is the internal shape of the hand-written list.
type curatedApp struct {
	// process is the image name without ".exe".
	process  string
	display  string
	category string
}

// curatedApps lists the usual suspects. The process names are the image names
// Task Manager shows, minus ".exe": Discord ships discord.exe, Slack ships
// slack.exe, and so on. Some vendors ship several processes (Telegram has both
// telegram.exe and an updater), so a few entries repeat a display name.
//
// Ordering here is only a fallback: the picker sorts by display name.
var curatedApps = []curatedApp{
	// Chat / messaging
	{"discord", "Discord", "Chat"},
	{"slack", "Slack", "Chat"},
	{"telegram", "Telegram", "Chat"},
	{"whatsapp", "WhatsApp", "Chat"},
	{"signal", "Signal", "Chat"},
	{"ms-teams", "Microsoft Teams", "Chat"},
	{"teams", "Microsoft Teams", "Chat"},
	{"zoom", "Zoom", "Chat"},
	{"skype", "Skype", "Chat"},
	{"element", "Element", "Chat"},

	// Games / launchers
	{"steam", "Steam", "Games"},
	{"steamwebhelper", "Steam (web helper)", "Games"},
	{"epicgameslauncher", "Epic Games Launcher", "Games"},
	{"galaxyclient", "GOG Galaxy", "Games"},
	{"battle.net", "Battle.net", "Games"},
	{"riotclientservices", "Riot Client", "Games"},
	{"leagueclient", "League of Legends", "Games"},
	{"minecraft", "Minecraft", "Games"},
	{"javaw", "Minecraft (Java)", "Games"},

	// Media / streaming
	{"spotify", "Spotify", "Media"},
	{"netflix", "Netflix", "Media"},
	{"vlc", "VLC", "Media"},
	{"primevideo", "Prime Video", "Media"},
	{"twitch", "Twitch", "Media"},

	// Social
	{"tiktok", "TikTok", "Social"},
	{"instagram", "Instagram", "Social"},
	{"twitter", "X (Twitter)", "Social"},

	// Browsers are listed so a user can block a whole browser; they are
	// deliberately NOT pre-selected anywhere.
	{"chrome", "Google Chrome", "Browsers"},
	{"msedge", "Microsoft Edge", "Browsers"},
	{"firefox", "Mozilla Firefox", "Browsers"},
	{"brave", "Brave", "Browsers"},
	{"opera", "Opera", "Browsers"},
	{"vivaldi", "Vivaldi", "Browsers"},
}

// NormalizeProcess makes a process name comparable: trimmed, lower case, and
// without a trailing ".exe".
//
// This mirrors internal/blocker.normalizarNomeProcesso exactly. It is
// duplicated rather than exported from blocker because changing the blocker's
// API is out of scope here, and the rule is two trim/case operations that the
// Windows process test already pins down for the blocker side.
func NormalizeProcess(name string) string {
	name = strings.TrimSpace(strings.ToLower(name))
	name = strings.TrimSuffix(name, ".exe")
	return name
}

// CuratedApps returns the hand-written catalogue, normalised and deduplicated.
// The returned slice is a fresh copy; callers may mutate it.
func CuratedApps() []App {
	apps := make([]App, 0, len(curatedApps))
	seen := make(map[string]bool, len(curatedApps))

	for _, c := range curatedApps {
		name := NormalizeProcess(c.process)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true

		apps = append(apps, App{
			Name:     name,
			Display:  c.display,
			Category: c.category,
			Source:   SourceCurated,
		})
	}

	return apps
}

// MergeApps combines the curated catalogue with the live process list.
//
// Rules:
//   - Every curated entry survives, and gets Running=true when a live process
//     matches its name.
//   - Every live process that is not in the curated catalogue is added as
//     SourceRunning with an empty category, so the picker can show it under
//     "Other running processes".
//   - The result is sorted by display name, case-insensitively, so the list is
//     stable between refreshes.
func MergeApps(curated []App, running []string) []App {
	merged := make([]App, 0, len(curated)+len(running))
	byName := make(map[string]int, len(curated)+len(running))

	for _, app := range curated {
		if app.Name == "" {
			continue
		}
		if _, ok := byName[app.Name]; ok {
			continue
		}
		byName[app.Name] = len(merged)
		merged = append(merged, app)
	}

	for _, raw := range running {
		name := NormalizeProcess(raw)
		if name == "" {
			continue
		}

		if idx, ok := byName[name]; ok {
			merged[idx].Running = true
			continue
		}

		byName[name] = len(merged)
		merged = append(merged, App{
			Name:    name,
			Display: name,
			Running: true,
			Source:  SourceRunning,
		})
	}

	sort.SliceStable(merged, func(i, j int) bool {
		a := strings.ToLower(merged[i].Display)
		b := strings.ToLower(merged[j].Display)
		if a == b {
			return merged[i].Name < merged[j].Name
		}
		return a < b
	})

	return merged
}

// ListApps returns the merged catalogue for this machine. If the live process
// scan fails (it can, under unusual security policies) the curated list is
// still returned and the error is passed back for the caller to surface.
func ListApps() ([]App, error) {
	running, err := RunningProcessNames()
	return MergeApps(CuratedApps(), running), err
}

// --------------------------------------------------------------------------
// Websites
// --------------------------------------------------------------------------

// Site is one selectable website in the website picker.
type Site struct {
	// Domain is the normalised host, ready to be written to the database.
	Domain string

	// Display is the friendly name, e.g. "Facebook".
	Display string

	// Category groups sites into sections in the picker.
	Category string
}

// curatedSite is the internal shape of the hand-written website list.
type curatedSite struct {
	domain   string
	display  string
	category string
}

// curatedSites is the website catalogue. Domains are already in the canonical
// shape (no scheme, no "www.", no path); they are normalised again on the way
// out so a future edit that adds "https://" cannot leak into the database.
var curatedSites = []curatedSite{
	// Social media
	{"facebook.com", "Facebook", "Social media"},
	{"instagram.com", "Instagram", "Social media"},
	{"x.com", "X (Twitter)", "Social media"},
	{"tiktok.com", "TikTok", "Social media"},
	{"reddit.com", "Reddit", "Social media"},

	// Video
	{"youtube.com", "YouTube", "Video"},
	{"netflix.com", "Netflix", "Video"},
	{"twitch.tv", "Twitch", "Video"},

	// Gaming
	{"store.steampowered.com", "Steam Store", "Gaming"},
	{"epicgames.com", "Epic Games", "Gaming"},

	// News and forums
	{"news.ycombinator.com", "Hacker News", "News & forums"},

	// Shopping
	{"amazon.com", "Amazon", "Shopping"},
	{"ebay.com", "eBay", "Shopping"},

	// Messaging
	{"web.whatsapp.com", "WhatsApp Web", "Messaging"},
	{"discord.com", "Discord", "Messaging"},
	{"web.telegram.org", "Telegram Web", "Messaging"},
}

// SiteCategories returns the category names in the order the picker shows them.
// Shipping the order from here keeps the picker and any future surface in sync.
func SiteCategories() []string {
	return []string{"Social media", "Video", "Gaming", "News & forums", "Shopping", "Messaging"}
}

// CuratedSites returns the website catalogue, normalised and deduplicated.
func CuratedSites() []Site {
	sites := make([]Site, 0, len(curatedSites))
	seen := make(map[string]bool, len(curatedSites))

	for _, c := range curatedSites {
		domain := NormalizeDomain(c.domain)
		if domain == "" || seen[domain] {
			continue
		}
		seen[domain] = true

		sites = append(sites, Site{
			Domain:   domain,
			Display:  c.display,
			Category: c.category,
		})
	}

	return sites
}

// SitesByCategory groups the curated sites into the categories returned by
// SiteCategories, preserving that order. Empty categories are omitted.
func SitesByCategory() map[string][]Site {
	grouped := make(map[string][]Site)

	for _, site := range CuratedSites() {
		grouped[site.Category] = append(grouped[site.Category], site)
	}

	return grouped
}

// NormalizeDomain reduces a user-typed domain to the canonical host form used
// everywhere else in the application.
//
// This is a direct call to blocker.NormalizarDominio: the picker must write the
// same value the CLI and the enforcement layers expect, and re-implementing the
// rule here would be the classic way to drift out of sync.
func NormalizeDomain(domain string) string {
	return blocker.NormalizarDominio(domain)
}
