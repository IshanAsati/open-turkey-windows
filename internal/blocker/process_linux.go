//go:build linux

// process_linux.go - layer 4 on Linux: terminate blocked apps.
//
// WHAT IS /proc?
// It is a virtual filesystem: the kernel generates its contents in real time.
// Every running process has a /proc/<PID>/ directory describing it.
//
// Two files matter here:
//   /proc/<pid>/comm    -> short process name (max 15 characters)
//   /proc/<pid>/cmdline -> full command line, with arguments separated by NUL
//                          bytes (\0) - a Linux kernel convention
//
// KILLING THE PROCESS:
// We use SIGKILL (signal 9), which a process cannot catch or ignore. That is
// the right choice here: politely asking Firefox to close would not work.
//
// SAFETY:
//   - never kill PID 1 (init/systemd), the parent of every process
//   - never kill our own process
//   - a process may vanish between the read and the kill; we ignore the race
package blocker

import (
	"os"
	"strconv"
	"strings"
	"syscall"
)

// KillBlocked terminates every running process whose name matches the list.
//
// Returns how many processes were actually killed.
func KillBlocked(processNames []string) (int, error) {
	if len(processNames) == 0 {
		return 0, nil
	}

	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, err
	}

	selfPID := os.Getpid()

	killed := 0

	for _, entry := range entries {
		// Entradas numericas sao PIDs; o resto e arquivo do sistema.
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}

		// SAFETY: PID 1 is the first process the kernel starts; killing it takes
		// sistema.
		if pid == 1 {
			continue
		}

		// SAFETY: killing ourselves would stop the block.
		if pid == selfPID {
			continue
		}

		if matchesBlockedProcess(pid, processNames) {
			if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
				// Corrida normal: o processo ja morreu sozinho.
				continue
			}
			killed++
		}
	}

	return killed, nil
}

// matchesBlockedProcess testa duas estrategias para maximizar o acerto.
func matchesBlockedProcess(pid int, processNames []string) bool {
	pidPath := "/proc/" + strconv.Itoa(pid)

	// STRATEGY 1: /proc/<pid>/comm - short name, exact comparison.
	commBytes, err := os.ReadFile(pidPath + "/comm")
	if err == nil {
		comm := strings.TrimSpace(string(commBytes))
		for _, name := range processNames {
			if strings.EqualFold(comm, name) {
				return true
			}
		}
	}

	// STRATEGY 2: /proc/<pid>/cmdline - full path and arguments.
	// Usamos Contains porque o caminho pode ser "/usr/bin/firefox".
	cmdlineBytes, err := os.ReadFile(pidPath + "/cmdline")
	if err != nil {
		return false
	}

	args := strings.Split(string(cmdlineBytes), "\x00")

	for _, arg := range args {
		if arg == "" {
			continue
		}
		argLower := strings.ToLower(arg)
		for _, name := range processNames {
			if strings.Contains(argLower, strings.ToLower(name)) {
				return true
			}
		}
	}

	return false
}
