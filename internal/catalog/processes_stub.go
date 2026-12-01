//go:build !windows

// processes_stub.go — process enumeration on platforms without the Windows API.
//
// The catalogue (names, categories) is pure data and compiles everywhere, which
// is what keeps `go build ./...` and `go test ./...` green on Linux. Only the
// live process scan is Windows-specific, so on other systems it reports that
// nothing could be enumerated and the picker falls back to the curated list.
package catalog

// RunningProcessNames is unsupported outside Windows: there is no portable way
// to enumerate image names, and the GUI does not exist off Windows anyway.
func RunningProcessNames() ([]string, error) {
	return nil, nil
}

// IsCriticalProcess mirrors the Windows deny-list so the shared code paths
// behave identically on every platform (the GUI never runs off Windows, but the
// curated list is still testable).
func IsCriticalProcess(name string) bool {
	switch NormalizeProcess(name) {
	case "system", "registry", "smss", "csrss", "wininit", "winlogon",
		"services", "lsass", "lsm", "svchost", "dwm", "sihost",
		"fontdrvhost", "ctfmon", "conhost", "audiodg", "spoolsv",
		"taskhostw", "explorer", "msmpeng", "nissrv",
		"securityhealthservice", "wudfhost", "smartscreen", "logonui":
		return true
	}

	return false
}
