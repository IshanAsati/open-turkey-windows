//go:build windows

// ipresolve_decisive_test.go — the unambiguous proof of whether lookupRealHosts
// bypasses the hosts file.
//
// The other tests in this package assert "no sinkhole address is returned".
// That assertion is too weak: lookupRealHosts FILTERS sinkholes out, so it can
// return an empty list for a hosts-file entry and still pass. This file asserts
// the stronger, meaningful property: for a name that IS in the hosts file, the
// resolver must answer from DNS (real addresses, or NXDOMAIN) — never a sinkhole,
// and never "found nothing because we filtered it".
package blocker

import (
	"os"
	"strings"
	"testing"
)

// hostsEntry returns (name, address) for the first non-comment hosts entry whose
// address is a sinkhole, or ("","") when the machine has none.
func hostsEntry() (string, string) {
	dados, err := os.ReadFile(hostsPath)
	if err != nil {
		return "", ""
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

		if isSinkholeIP(campos[0]) {
			return campos[1], campos[0]
		}
	}

	return "", ""
}

// TestResolverBypassesHostsFileDecisive is the test that actually catches the bug.
func TestResolverBypassesHostsFileDecisive(t *testing.T) {
	nome, enderecoHosts := hostsEntry()
	if nome == "" {
		t.Skip("no sinkhole entry in the hosts file to probe with")
	}

	t.Logf("probing %q (hosts file maps it to %s)", nome, enderecoHosts)

	// rawLookup is the resolver production code uses, BEFORE sinkhole filtering.
	// If this returns the hosts-file address, the fix does not work.
	raw, err := lookupRealHostsFunc(nome)
	t.Logf("raw resolver answers: %v (err=%v)", raw, err)

	if err == nil {
		for _, ip := range raw {
			if ip == enderecoHosts {
				t.Fatalf("the production resolver returned %s for %q, which is "+
					"exactly what the hosts file says — it is reading the hosts "+
					"file, so the firewall layer will program no rules",
					ip, nome)
			}
		}
	}

	// And the filtered wrapper must not silently swallow everything.
	filtered, ferr := lookupRealHosts(nome)
	if ferr == nil && len(filtered) == 0 {
		t.Fatalf("lookupRealHosts(%q) returned an EMPTY list with no error: the "+
			"only way that happens is if the resolver answered with a sinkhole "+
			"address that was then filtered out", nome)
	}
}
