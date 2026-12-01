//go:build linux

// firewall_linux.go - camada 2 no Linux: iptables.
//
// O iptables organiza regras em "tabelas" e "chains". Criamos uma chain
// customizada "OPEN-TURKEY" e inserimos um salto da chain OUTPUT para ela, de
// so that all OUTBOUND traffic hits our rules first.
//
// DROP descarta o pacote silenciosamente - o site simplesmente nao carrega, sem
// avisar o servidor.
//
// KNOWN LIMITATION: IPv4 only (ip6tables is not used).
package blocker

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

// chainName e o nome da nossa chain customizada no iptables.
const chainName = "OPEN-TURKEY"

// dohServersIPv4 contem os enderecos IPv4 dos servidores DNS-over-HTTPS mais
// utilizados: Cloudflare (padrao do Firefox), Google (Chrome) e Quad9.
//
// Bloqueamos a porta 443 deles para impedir que o navegador resolva nomes por
// fora do /etc/hosts. A porta 53 fica liberada de proposito, para nao quebrar a
// normal resolution of sites that are NOT blocked.
var dohServersIPv4 = []string{
	"1.1.1.1",
	"1.0.0.1",
	"8.8.8.8",
	"8.8.4.4",
	"9.9.9.9",
	"149.112.112.112",
}

// ApplyFirewall limpa e recria a chain com as regras dos dominios informados.
//
// Recriar do zero e mais simples e seguro que calcular diferencas: a lista de
// sites bloqueados pode mudar a qualquer momento.
//
// Addresses come from lookupRealHosts, NOT from net.LookupHost: by the time this
// runs, layer 1 has already pointed the same domains at 0.0.0.0 in /etc/hosts, so
// a plain lookup resolves them to the sinkhole and the chain ends up dropping
// traffic to 0.0.0.0 while the real IPs stay reachable. See ipresolve.go.
func ApplyFirewall(domains []string) error {
	// Cria a chain; se ja existe, o erro e esperado e ignorado.
	_ = runIptables("-N", chainName)

	if err := runIptables("-F", chainName); err != nil {
		return fmt.Errorf("failed to flush the chain %s: %w", chainName, err)
	}

	// Garante o salto OUTPUT -> OPEN-TURKEY, no topo para ter prioridade.
	if err := runIptables("-C", "OUTPUT", "-j", chainName); err != nil {
		if err := runIptables("-I", "OUTPUT", "-j", chainName); err != nil {
			return fmt.Errorf("failed to insert the jump to chain %s in OUTPUT: %w", chainName, err)
		}
	}

	for _, domain := range domains {
		domain = NormalizarDominio(domain)
		if domain == "" {
			continue
		}

		// Resolve o dominio para todos os IPs atuais. Falhas nao sao fatais: o
		// dominio pode estar fora do ar ou ser invalido.
		ips, err := lookupRealHosts(domain)
		if err != nil {
			continue
		}

		for _, ip := range ips {
			// So IPv4: esta chain e iptables, nao ip6tables.
			if !isIPv4(ip) {
				continue
			}

			if err := runIptables("-A", chainName, "-d", ip, "-j", "DROP"); err != nil {
				return fmt.Errorf("failed to block IP %s of domain %s: %w", ip, domain, err)
			}
		}
	}

	if err := BlockDoH(); err != nil {
		return fmt.Errorf("failed to block the DoH servers: %w", err)
	}

	return nil
}

// RemoveFirewall desfaz o bloqueio. A ordem importa: o iptables se recusa a
// deletar uma chain que ainda e referenciada ou que tem regras.
//
// It is idempotent: errors are ignored because they most likely mean the
// firewall ja estava limpo - que e o estado desejado.
func RemoveFirewall() error {
	_ = runIptables("-D", "OUTPUT", "-j", chainName)
	_ = runIptables("-F", chainName)
	_ = runIptables("-X", chainName)
	return nil
}

// IsFirewallApplied reports whether the chain exists and still contains a DROP
// rule for every expected address.
//
// The old implementation only asked "does the chain have more than two lines?",
// which is not tamper detection: an attacker (or a stray `iptables -F`) could leave
// a single unrelated rule in the chain and the daemon would consider the layer
// healthy forever. The check now requires the jump from OUTPUT and a DROP rule for
// every address the current block list resolves to.
//
// Addresses that fail to resolve are skipped, exactly as in ApplyFirewall: a
// domain that is down must not make the layer look permanently broken and trigger
// an endless reapply (which would also re-run `iptables -F` every 5 seconds).
func IsFirewallApplied(domains []string) bool {
	// The jump makes the chain reachable at all. Without it the DROP rules are
	// inert, so its absence is drift even when every rule is present.
	//
	// `iptables -C` prints nothing on success and exits 1 when the rule is absent,
	// so the pair (err == nil, empty output) is the "jump present" signal. The
	// output check is defensive: a future iptables printing a notice must not be
	// read as success.
	if _, err := runIptablesOutput("-C", "OUTPUT", "-j", chainName); err != nil {
		return false
	}

	// A chain with a jump but no rules also drops nothing.
	if len(regrasDaChain()) == 0 {
		return false
	}

	output, err := runIptablesOutput("-L", chainName, "-n")
	if err != nil {
		return false
	}

	regras := extrairDestinosDrop(output)

	for _, domain := range domains {
		domain = NormalizarDominio(domain)
		if domain == "" {
			continue
		}

		ips, err := lookupRealHosts(domain)
		if err != nil {
			continue
		}

		for _, ip := range ips {
			if !isIPv4(ip) {
				continue
			}
			if !regras[ip] {
				return false
			}
		}
	}

	return true
}

// regrasDaChain returns the rules of our chain, excluding iptables' two header
// lines ("Chain ..." and "target prot opt source destination").
func regrasDaChain() []string {
	output, err := runIptablesOutput("-L", chainName, "-n")
	if err != nil {
		return nil
	}

	// O iptables sempre imprime 2 linhas de cabecalho antes das regras.
	linhas := strings.Split(strings.TrimSpace(output), "\n")
	if len(linhas) <= 2 {
		return nil
	}

	var regras []string
	for _, linha := range linhas[2:] {
		if strings.TrimSpace(linha) != "" {
			regras = append(regras, linha)
		}
	}
	return regras
}

// BlockDoH bloqueia a porta 443 dos servidores DoH conhecidos.
func BlockDoH() error {
	for _, ip := range dohServersIPv4 {
		err := runIptables("-A", chainName, "-d", ip, "-p", "tcp", "--dport", "443", "-j", "DROP")
		if err != nil {
			return fmt.Errorf("failed to block the DoH server %s: %w", ip, err)
		}
	}

	return nil
}

// runIptables executa um comando iptables e devolve stderr nas mensagens.
func runIptables(args ...string) error {
	cmd := exec.Command("iptables", args...)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		stderrStr := strings.TrimSpace(stderr.String())
		if stderrStr != "" {
			return fmt.Errorf(
				"failed to run iptables %s: %s (error: %w)",
				strings.Join(args, " "),
				stderrStr,
				err,
			)
		}
		return fmt.Errorf("failed to run iptables %s: %w", strings.Join(args, " "), err)
	}

	return nil
}

// runIptablesOutput executa iptables e retorna o stdout (para leitura).
func runIptablesOutput(args ...string) (string, error) {
	cmd := exec.Command("iptables", args...)

	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf(
			"failed to run iptables %s: %s (error: %w)",
			strings.Join(args, " "),
			strings.TrimSpace(string(output)),
			err,
		)
	}

	return string(output), nil
}
