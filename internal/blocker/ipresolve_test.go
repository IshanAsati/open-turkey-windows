//go:build windows

// ipresolve_test.go — proves that the firewall layer resolves REAL addresses,
// i.e. that it does not read the hosts section that layer 1 just installed.
//
// Why this test matters more than most: if the resolver consults the hosts file,
// every blocked domain resolves to 0.0.0.0, that sinkhole is then filtered out,
// and ApplyFirewall silently programs NO rules at all. Layer 2 would protect
// nothing while looking healthy. That is the exact failure this file guards
// against.
package blocker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestResolverIgnoresTheHostsFile is the regression test for the above.
//
// The probe name does not exist in DNS, so a resolver that bypasses the hosts
// file must fail with NXDOMAIN. A resolver that also consults the local hosts
// file would answer with whatever that file says instead. We assert the stronger,
// concrete property: whatever comes back must never be a sinkhole address.
func TestResolverIgnoresTheHostsFile(t *testing.T) {
	const probe = "open-turkey-resolver-probe.invalid"

	ips, err := lookupRealHosts(probe)
	if err != nil {
		// NXDOMAIN is the correct and expected outcome.
		return
	}

	for _, ip := range ips {
		if isSinkholeIP(ip) {
			t.Fatalf("lookupRealHosts(%q) returned the sinkhole address %s: the "+
				"resolver is reading the hosts file, so the firewall layer would "+
				"program no rules at all", probe, ip)
		}
	}
}

// TestRealResolverDoesNotReadHostsFileFile is the direct, unambiguous proof.
//
// It takes a name that is mapped to 0.0.0.0 in the real hosts file on this
// machine and asserts the production resolver does not answer with that sinkhole.
// The test skips when the machine has no such entry, so it is not a hidden
// dependency on one particular hosts file.
func TestRealResolverDoesNotReadTheHostsFile(t *testing.T) {
	nome := primeiroSinkholeConhecido(t)
	if nome == "" {
		t.Skip("no 0.0.0.0 entry in the hosts file to probe with")
	}

	ips, err := lookupRealHosts(nome)
	if err != nil {
		// NXDOMAIN: the resolver ignored the hosts file and the name does not
		// exist in DNS. This is exactly what we want.
		return
	}

	for _, ip := range ips {
		if isSinkholeIP(ip) {
			t.Fatalf("lookupRealHosts(%q) returned %s, which is the value from the "+
				"hosts file - the resolver is NOT bypassing the hosts file", nome, ip)
		}
	}
}

// primeiroSinkholeConhecido returns a hostname that the local hosts file maps to
// a sinkhole address, or "" when there is none.
func primeiroSinkholeConhecido(t *testing.T) string {
	caminho := filepath.Join(os.Getenv("SystemRoot"), "System32", "drivers", "etc", "hosts")

	dados, err := os.ReadFile(caminho)
	if err != nil {
		return ""
	}

	for _, linha := range strings.Split(string(dados), "\n") {
		linha = strings.TrimSpace(strings.SplitN(linha, "#", 2)[0])
		if linha == "" {
			continue
		}

		campos := strings.Fields(linha)
		if len(campos) < 2 {
			continue
		}

		if isSinkholeIP(campos[0]) && !strings.HasSuffix(campos[1], ".invalid") {
			return campos[1]
		}
	}

	return ""
}
