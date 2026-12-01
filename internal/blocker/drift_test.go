// Package blocker — tests for the drift detection the daemon depends on.
//
// Every Is*Applied function answers one question: "did someone tamper with this
// layer?" A false negative means the daemon never repairs the layer and the user
// stays unblocked for the whole duration of the block. A false positive means the
// daemon rewrites the layer every 5 seconds forever.
//
// These tests run with no privileges: they only touch temp files and pure string
// functions, never the real hosts file, the firewall or the registry.
package blocker

import (
	"os"
	"path/filepath"
	"testing"
)

// TestIsHostsAppliedIsNotAFooledByPrefixDomain is the regression test for a real
// tamper-detection bug.
//
// "0.0.0.0 example.com" is a SUBSTRING of "0.0.0.0 example.com.br". The old
// substring-based check therefore reported example.com as blocked whenever only
// the longer look-alike was present, so the daemon never restored the missing
// entry and example.com stayed reachable.
func TestIsHostsAppliedIsNotAFooledByPrefixDomain(t *testing.T) {
	casos := []struct {
		nome     string
		conteudo string
		dominios []string
		quer     bool
	}{
		{
			nome: "only the longer look-alike is present",
			conteudo: beginMarker + "\n" +
				"0.0.0.0 example.com.br\n" +
				"0.0.0.0 www.example.com.br\n" +
				endMarker + "\n",
			dominios: []string{"example.com"},
			quer:     false,
		},
		{
			nome: "the exact entry is present",
			conteudo: beginMarker + "\n" +
				"0.0.0.0 example.com\n" +
				"0.0.0.0 www.example.com\n" +
				endMarker + "\n",
			dominios: []string{"example.com"},
			quer:     true,
		},
		{
			nome: "both the look-alike and the real entry",
			conteudo: beginMarker + "\n" +
				"0.0.0.0 example.com.br\n" +
				"0.0.0.0 example.com\n" +
				"0.0.0.0 www.example.com\n" +
				endMarker + "\n",
			dominios: []string{"example.com"},
			quer:     true,
		},
		{
			nome: "the domain points at a real IP instead of the sinkhole",
			conteudo: beginMarker + "\n" +
				"93.184.216.34 example.com\n" +
				"93.184.216.34 www.example.com\n" +
				endMarker + "\n",
			dominios: []string{"example.com"},
			quer:     false,
		},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			caminho := filepath.Join(t.TempDir(), "hosts")
			if err := os.WriteFile(caminho, []byte(c.conteudo), 0644); err != nil {
				t.Fatalf("failed to prepare the hosts file: %v", err)
			}

			if obtido := isHostsAppliedAt(caminho, c.dominios); obtido != c.quer {
				t.Errorf("isHostsAppliedAt = %v, wanted %v", obtido, c.quer)
			}
		})
	}
}

// TestIsHostsAppliedHandlesSeveralHostsPerLine covers grouped hosts lines, which
// applyHostsAt never writes but a hand-edited file may contain.
func TestIsHostsAppliedHandlesSeveralHostsPerLine(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "hosts")
	conteudo := beginMarker + "\n" +
		"0.0.0.0 example.com www.example.com outro.com www.outro.com\n" +
		endMarker + "\n"

	if err := os.WriteFile(caminho, []byte(conteudo), 0644); err != nil {
		t.Fatalf("failed to prepare the hosts file: %v", err)
	}

	if !isHostsAppliedAt(caminho, []string{"example.com", "outro.com"}) {
		t.Error("grouped entries should count as applied for every host on the line")
	}
}

// TestExtrairDestinosDrop checks the pure parser behind the Linux firewall drift
// check.
//
// The old Linux check only asked "does the chain have more than two lines?", so an
// emptied chain with a single unrelated rule looked healthy forever. This parser is
// what makes a real per-address comparison possible without root.
func TestExtrairDestinosDrop(t *testing.T) {
	saida := `Chain OPEN-TURKEY (1 references)
target     prot opt source               destination
DROP       all  --  0.0.0.0/0            142.250.80.46
DROP       all  --  0.0.0.0/0            142.250.80.46
DROP       all  --  0.0.0.0/0            8.8.8.8
ACCEPT     all  --  0.0.0.0/0            10.0.0.1
`

	destinos := extrairDestinosDrop(saida)

	for _, esperado := range []string{"142.250.80.46", "8.8.8.8"} {
		if !destinos[esperado] {
			t.Errorf("expected %s in the DROP destinations, got %v", esperado, destinos)
		}
	}

	// An ACCEPT rule is not blocking and must not be counted.
	if destinos["10.0.0.1"] {
		t.Error("an ACCEPT rule must not be counted as a DROP destination")
	}
}

// TestExtrairDestinosDropEmpty covers the "chain exists but has no rules" case,
// which must be reported as drift, not as healthy.
func TestExtrairDestinosDropEmpty(t *testing.T) {
	saida := "Chain OPEN-TURKEY (1 references)\ntarget     prot opt source               destination\n"

	if destinos := extrairDestinosDrop(saida); len(destinos) != 0 {
		t.Errorf("expected no DROP destinations, got %v", destinos)
	}
}

// TestIsSinkholeIP pins the set of addresses our hosts section writes.
//
// These must never be used as firewall targets: blocking traffic to 0.0.0.0
// protects nothing, which is exactly the bug that made layer 2 mostly decorative.
func TestIsSinkholeIP(t *testing.T) {
	casos := []struct {
		ip   string
		quer bool
	}{
		{"0.0.0.0", true},
		{"::", true},
		{"127.0.0.1", true},
		{"::1", true},
		{"93.184.216.34", false},
		{"2606:4700:4700::1111", false},
		{"", false},
	}

	for _, c := range casos {
		if obtido := isSinkholeIP(c.ip); obtido != c.quer {
			t.Errorf("isSinkholeIP(%q) = %v, wanted %v", c.ip, obtido, c.quer)
		}
	}
}

// TestLookupRealHostsFiltersSinkholes proves the resolver seam is used and that a
// sinkholed answer never becomes a firewall target.
//
// The stub replaces lookupRealHostsFunc, so no network access happens and the real
// hosts file is never read.
func TestLookupRealHostsFiltersSinkholes(t *testing.T) {
	original := lookupRealHostsFunc
	t.Cleanup(func() { lookupRealHostsFunc = original })

	lookupRealHostsFunc = func(domain string) ([]string, error) {
		// Simulates a resolver that (wrongly) still saw the hosts file.
		return []string{"0.0.0.0", "93.184.216.34", "::"}, nil
	}

	ips, err := lookupRealHosts("example.com")
	if err != nil {
		t.Fatalf("lookupRealHosts failed: %v", err)
	}

	if len(ips) != 1 || ips[0] != "93.184.216.34" {
		t.Errorf("expected only the real address, got %v", ips)
	}
}

// TestIsIPv4 covers the filter the Linux firewall uses, since it only programs
// iptables (IPv4) and must skip IPv6 addresses instead of passing them on.
func TestIsIPv4(t *testing.T) {
	casos := []struct {
		ip   string
		quer bool
	}{
		{"93.184.216.34", true},
		{"142.250.80.46", true},
		{"2606:4700:4700::1111", false},
		{"::1", false},
		{"not-an-ip", false},
		{"", false},
	}

	for _, c := range casos {
		if obtido := isIPv4(c.ip); obtido != c.quer {
			t.Errorf("isIPv4(%q) = %v, wanted %v", c.ip, obtido, c.quer)
		}
	}
}

// TestHostsDaSecaoIgnoresForeignLines makes sure the section parser only trusts
// lines that use one of our sinkhole addresses.
func TestHostsDaSecaoIgnoresForeignLines(t *testing.T) {
	conteudo := "127.0.0.1 localhost\n" +
		beginMarker + "\n" +
		"0.0.0.0 example.com\n" +
		"# a comment inside the section\n" +
		"0.0.0.0\n" +
		endMarker + "\n" +
		"0.0.0.0 fora-da-secao.com\n"

	mapeados := hostsDaSecao(conteudo)

	if !mapeados["example.com"] {
		t.Error("example.com should be recognised as mapped")
	}
	if mapeados["fora-da-secao.com"] {
		t.Error("a line outside our section must be ignored")
	}
	if mapeados["localhost"] {
		t.Error("a system line must be ignored")
	}
}
