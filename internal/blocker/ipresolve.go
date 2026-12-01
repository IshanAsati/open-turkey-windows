// ipresolve.go — resolving domains to their REAL addresses for the firewall layer.
//
// THE PROBLEM THIS SOLVES:
//
// The layers are applied in order: hosts first, then firewall. Once layer 1 has
// written "0.0.0.0 youtube.com" into the hosts file, any later name lookup in the
// same process can resolve youtube.com THROUGH that file and get 0.0.0.0 back.
// The firewall would then program a rule blocking 0.0.0.0 — an address that is
// not a destination at all — while traffic to YouTube's real IPs stays
// untouched. Layer 2 would be purely decorative, and its drift check would
// happily verify the useless rules against themselves.
//
// WHY PreferGo IS NOT THE FIX (this was tried, then measured):
//
// The obvious-looking solution is a net.Resolver with PreferGo and a custom Dial,
// on the theory that it takes a "pure Go" path which ignores the hosts file.
// That theory is wrong. Go selects a lookup order in conf.lookupOrder and, for
// PreferGo, returns hostLookupFilesDNS — "files" meaning the hosts file, which
// is consulted BEFORE DNS. dnsclient_unix.go:639 confirms it: goLookupIPCNAMEOrder
// calls goLookupIPFiles -> lookupStaticHost first and only queries DNS when the
// file has no entry. Measured on Windows, resolving "ic.adobe.io" (mapped to
// 0.0.0.0 in the hosts file):
//
//	default resolver -> [] (real lookup, NXDOMAIN)
//	PreferGo+Dial    -> [0.0.0.0]        <-- reads the hosts file
//
// So PreferGo is exactly as poisoned as the default resolver. The only reliable
// way to get addresses that are independent of the local hosts file is to query
// DNS directly.
//
// THE FIX:
//
// Speak DNS ourselves, on top of golang.org/x/net/dns/dnsmessage, sending the
// query to the resolver the OS tells us to use. "The resolver the OS tells us to
// use" is obtained by hijacking the Go pure resolver's own Dial hook: Go calls
// Dial with the server address it read from the system configuration, so we
// capture that address and do the UDP exchange ourselves. The hosts file is never
// consulted, because we never ask the name-resolution machinery to look anything
// up — we only reuse its configuration.
//
// DETERMINISM: production code reaches this through lookupRealHostsFunc, a
// package variable, so tests substitute a fixed resolver and never touch the
// network.
package blocker

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// dnsTimeout bounds a single domain lookup so a hanging name server cannot stall
// the daemon's 5-second tick.
const dnsTimeout = 5 * time.Second

// lookupRealHostsFunc is the resolver seam used by the firewall layer.
//
// It is a variable so tests can swap it for a deterministic stub.
var lookupRealHostsFunc = func(domain string) ([]string, error) {
	return lookupAandAAAA(domain)
}

// lookupRealHosts resolves a domain to its real addresses and drops sinkhole
// addresses defensively.
//
// With the DNS client below the hosts file is never consulted, so the filter
// should never match. It stays as belt and braces: a sinkholed address must never
// become a firewall target, whatever the resolution path does later.
func lookupRealHosts(domain string) ([]string, error) {
	ips, err := lookupRealHostsFunc(domain)
	if err != nil {
		return nil, err
	}

	reais := make([]string, 0, len(ips))
	for _, ip := range ips {
		if isSinkholeIP(ip) {
			continue
		}
		reais = append(reais, ip)
	}

	return reais, nil
}

// lookupAandAAAA queries the system resolver for A and AAAA records.
func lookupAandAAAA(domain string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), dnsTimeout)
	defer cancel()

	servidores, err := nameServers(ctx)
	if err != nil {
		return nil, err
	}

	var ips []string
	var falhas []error

	for _, tipo := range []dnsmessage.Type{dnsmessage.TypeA, dnsmessage.TypeAAAA} {
		addrs, err := queryDNS(ctx, servidores, domain, tipo)
		if err != nil {
			falhas = append(falhas, err)
			continue
		}
		ips = append(ips, addrs...)
	}

	if len(ips) == 0 {
		if len(falhas) > 0 {
			return nil, falhas[0]
		}
		return nil, fmt.Errorf("no addresses found for %q", domain)
	}

	return ips, nil
}

// nameServers discovers the DNS servers configured on this machine.
//
// Go does not export the resolved server list, but its pure resolver calls our
// Dial hook with the address it is about to use. We therefore run one throwaway
// lookup whose only purpose is to capture that address.
func nameServers(ctx context.Context) ([]string, error) {
	capturados, err := captureNameServers(ctx)
	if err != nil {
		return nil, err
	}

	if len(capturados) == 0 {
		return nil, errors.New("the system reported no DNS servers")
	}

	return capturados, nil
}

// captureNameServers runs a lookup against a reserved, guaranteed-unresolvable
// name purely to observe which server Go would have used.
func captureNameServers(ctx context.Context) ([]string, error) {
	var (
		mu        sync.Mutex
		servidores []string
	)

	sonda := &net.Resolver{
		PreferGo: true,
		Dial: func(dialCtx context.Context, network, address string) (net.Conn, error) {
			mu.Lock()
			if !contains(servidores, address) {
				servidores = append(servidores, address)
			}
			mu.Unlock()

			// Abort immediately: we only wanted the address.
			return nil, errStopProbe
		},
	}

	// The lookup is expected to fail; we only care about the captured addresses.
	_, _ = sonda.LookupHost(ctx, "probe.open-turkey.invalid")

	mu.Lock()
	defer mu.Unlock()

	return servidores, nil
}

// errStopProbe aborts the throwaway lookup used for server discovery.
var errStopProbe = errors.New("stop probe")

// queryDNS asks each server in turn for the requested record type.
func queryDNS(ctx context.Context, servidores []string, domain string, tipo dnsmessage.Type) ([]string, error) {
	nome, err := dnsmessage.NewName(domain + ".")
	if err != nil {
		return nil, fmt.Errorf("invalid domain %q: %w", domain, err)
	}

	consulta := dnsmessage.Message{
		Header: dnsmessage.Header{
			// RecursionDesired: we are talking to a resolver, not an authority.
			RecursionDesired: true,
			// #nosec G404 — the transaction ID only needs to be unpredictable
			// enough to avoid collisions with other stub resolvers; it is not a
			// security boundary.
			ID: uint16(rand.Intn(1 << 16)),
		},
		Questions: []dnsmessage.Question{
			{Name: nome, Type: tipo, Class: dnsmessage.ClassINET},
		},
	}

	payload, err := consulta.Pack()
	if err != nil {
		return nil, err
	}

	var ultimoErro error

	for _, servidor := range servidores {
		addrs, err := exchange(ctx, servidor, payload, tipo)
		if err != nil {
			ultimoErro = err
			continue
		}
		return addrs, nil
	}

	if ultimoErro != nil {
		return nil, ultimoErro
	}

	return nil, nil
}

// exchange performs one UDP query against one server and parses the answer.
func exchange(ctx context.Context, servidor string, payload []byte, tipo dnsmessage.Type) ([]string, error) {
	var dialer net.Dialer

	conn, err := dialer.DialContext(ctx, "udp", servidor)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	// Honour the context deadline on the socket as well, so a blocked read cannot
	// outlive the daemon tick.
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetReadDeadline(deadline)
	}

	if _, err := conn.Write(payload); err != nil {
		return nil, err
	}

	resposta := make([]byte, 4096)
	n, err := conn.Read(resposta)
	if err != nil {
		return nil, err
	}

	return parseAnswer(resposta[:n], tipo)
}

// parseAnswer extracts the addresses of the requested type from a DNS reply.
func parseAnswer(resposta []byte, tipo dnsmessage.Type) ([]string, error) {
	var parser dnsmessage.Parser

	header, err := parser.Start(resposta)
	if err != nil {
		return nil, err
	}

	if header.RCode != dnsmessage.RCodeSuccess {
		return nil, fmt.Errorf("DNS query failed: %s", header.RCode)
	}

	if err := parser.SkipAllQuestions(); err != nil {
		return nil, err
	}

	var ips []string

	for {
		answer, err := parser.AnswerHeader()
		if errors.Is(err, dnsmessage.ErrSectionDone) {
			break
		}
		if err != nil {
			return nil, err
		}

		switch answer.Type {
		case dnsmessage.TypeA:
			a, err := parser.AResource()
			if err != nil {
				return nil, err
			}
			ips = append(ips, net.IP(a.A[:]).String())

		case dnsmessage.TypeAAAA:
			aaaa, err := parser.AAAAResource()
			if err != nil {
				return nil, err
			}
			ips = append(ips, net.IP(aaaa.AAAA[:]).String())

		default:
			// CNAME and friends carry no address; skip their payload.
			if err := parser.SkipAnswer(); err != nil {
				return nil, err
			}
		}
	}

	return ips, nil
}

// contains reports whether the slice already holds the value.
func contains(itens []string, valor string) bool {
	for _, item := range itens {
		if strings.EqualFold(item, valor) {
			return true
		}
	}
	return false
}

// isIPv4 reports whether an address is IPv4 (no ":" in its textual form).
//
// The Linux firewall only programs iptables (IPv4), so it needs this filter; the
// Windows firewall handles both families and does not.
func isIPv4(ip string) bool {
	if strings.Contains(ip, ":") {
		return false
	}
	return net.ParseIP(ip) != nil
}
