//go:build windows

// processes_windows.go — live process enumeration for the app picker.
//
// HOW IT WORKS
// The Windows API has no /proc. The cheapest way to get the list of running
// images is CreateToolhelp32Snapshot with TH32CS_SNAPPROCESS followed by
// Process32First/Process32Next, which fills in ProcessEntry32.ExeFile (the image
// name, e.g. "discord.exe"). This is the same primitive internal/blocker uses
// when it kills blocked processes (see process_windows.go); the code is written
// again here rather than reached across a package boundary because that file is
// owned by the enforcement work and must not be touched.
//
// Only names are collected — no PIDs, no handles, no termination. This is a
// read-only enumeration and needs no elevation for processes of the current
// user or for reading image names of system processes.
package catalog

import (
	"sort"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// RunningProcessNames returns the image names of all running processes,
// normalised (lower case, no ".exe"), deduplicated and sorted.
//
// A failure to enumerate is returned to the caller so the picker can tell the
// user that only the curated list is available; it is never fatal.
func RunningProcessNames() ([]string, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))

	seen := make(map[string]bool)
	names := make([]string, 0, 128)

	if err := windows.Process32First(snapshot, &entry); err != nil {
		if err == windows.ERROR_NO_MORE_FILES {
			return nil, nil
		}
		return nil, err
	}

	for {
		name := NormalizeProcess(windows.UTF16ToString(entry.ExeFile[:]))
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}

		if err := windows.Process32Next(snapshot, &entry); err != nil {
			if err == windows.ERROR_NO_MORE_FILES {
				break
			}
			return nil, err
		}
	}

	sort.Strings(names)

	return names, nil
}

// IsCriticalProcess reports whether a process name belongs to the set of
// processes that must never be offered as a blocking target.
//
// The picker uses this only to warn and to refuse a hand-typed name, never as
// the enforcement guard: the authoritative deny-list lives in internal/blocker
// (processesCriticos) and it is applied again at kill time. Keeping a mirrored
// list here would rot, but showing "csrss" as a pickable app and crashing the
// machine on activate would be far worse — so the UI refuses the ones whose
// termination bugchecks Windows.
func IsCriticalProcess(name string) bool {
	switch strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), ".exe")) {
	case "system", "registry", "smss", "csrss", "wininit", "winlogon",
		"services", "lsass", "lsm", "svchost", "dwm", "sihost",
		"fontdrvhost", "ctfmon", "conhost", "audiodg", "spoolsv",
		"taskhostw", "explorer", "msmpeng", "nissrv",
		"securityhealthservice", "wudfhost", "smartscreen", "logonui":
		return true
	}

	return false
}
