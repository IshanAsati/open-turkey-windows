//go:build windows

// firewall_resolution_test.go — proves the firewall layer targets REAL addresses.
//
// This is the end-to-end assertion for the bug in ipresolve.go: for a domain that
// is sinkholed in the local hosts file, ApplyFirewall must compute rules for the
// domain's real addresses. If it computed rules for 0.0.0.0 instead, layer 2
// would silently protect nothing.
//
// Read-only: it never calls ApplyFirewall, only nomesEsperados, so it needs no
// elevation and changes nothing on the machine.
package blocker

import (
	"strings"
	"testing"
)

// TestNomesEsperadosUsesRealAddresses asserts that the expected rule set is
// derived from real addresses, not from the hosts file's sinkhole.
func TestNomesEsperadosUsesRealAddresses(t *testing.T) {
	nome, enderecoHosts := hostsEntry()
	if nome == "" {
		t.Skip("no sinkhole entry in the hosts file to probe with")
	}

	// The domains the firewall is asked to block are the ones layer 1 wrote into
	// the hosts file, so the probe name is exactly representative.
	nomes, err := nomesEsperados([]string{nome})
	if err != nil {
		t.Fatalf("nomesEsperados(%q) failed: %v", nome, err)
	}

	if len(nomes) == 0 {
		t.Fatalf("nomesEsperados(%q) produced no rules: the firewall layer would "+
			"have nothing to apply for this domain", nome)
	}

	// Recompute the expected name for the hosts-file sinkhole and assert it is
	// absent. That is the signature of the bug.
	sinkholeRule := nomeRegra("", enderecoHosts)
	for _, n := range nomes {
		if n == sinkholeRule {
			t.Fatalf("nomesEsperados(%q) contains a rule for %s (the hosts-file "+
				"sinkhole) - the firewall would block nothing real",
				nome, enderecoHosts)
		}
	}

	// And every produced name must be one of ours.
	for _, n := range nomes {
		if !strings.HasPrefix(n, rulePrefix) {
			t.Errorf("rule name %q lacks the %q prefix", n, rulePrefix)
		}
	}

	t.Logf("%q -> %d rule(s), none of them for %s", nome, len(nomes), enderecoHosts)
}
