//go:build windows

// firewall_windows.go - camada 2 no Windows: Windows Defender Firewall.
//
// EQUIVALENCE WITH IPTABLES:
// No Linux criamos uma chain "OPEN-TURKEY" e jogamos todo o trafego de saida
// it. Windows has no chains, and `netsh advfirewall` has NO
// `group=` parameter (checked against `add rule ?` on this machine). The fix is
// to create one OUTBOUND RULE per destination IP, with a deterministic name:
//
//	Open-Turkey-<hash8>       -> block rule for one IP
//	Open-Turkey-doh-<hash8>   -> DoH block rule on port 443
//
// O prefixo "Open-Turkey-" e o nosso identificador: como os nomes sao nossos,
// podemos listar e comparar conjuntos sem depender de rotulos localizados do
// netsh (que mudam conforme o idioma do Windows). Isso mantem a verificacao de
// adulteracao funcionando em qualquer locale.
//
// IMPORTANT DIFFERENCE (and an improvement): we block IPv4 AND IPv6. The
// remoteip= aceita os dois. No Linux o ip6tables ficou de fora, o que deixava um
// buraco; aqui nao ha motivo para repetir essa limitacao.
package blocker

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os/exec"
	"sort"
	"strings"
)

// rulePrefix identifica todas as regras que pertencem ao Open Turkey.
const rulePrefix = "Open-Turkey-"

// dohServersIPv4 - mesmos servidores DoH do Linux. Bloqueamos a porta 443 deles
// para que o navegador nao resolva nomes por fora do arquivo de hosts.
var dohServersIPv4 = []string{
	"1.1.1.1",
	"1.0.0.1",
	"8.8.8.8",
	"8.8.4.4",
	"9.9.9.9",
	"149.112.112.112",
}

// ApplyFirewall recreates every outbound blocking rule.
//
// Addresses come from lookupRealHosts, NOT from net.LookupHost: by the time this
// runs, layer 1 has already pointed the same domains at 0.0.0.0 in the hosts file,
// so a plain lookup resolves them to the sinkhole and the resulting rules block
// nothing real. See ipresolve.go.
func ApplyFirewall(domains []string) error {
	// Passo 1: apagar tudo que e nosso. Isso torna o apply idempotente e evita
	// que regras antigas de IPs que mudaram fiquem orfas.
	if err := removerTodasAsRegras(); err != nil {
		return err
	}

	// Passo 2: uma regra de bloqueio por IP resolvido.
	for _, domain := range domains {
		domain = NormalizarDominio(domain)
		if domain == "" {
			continue
		}

		ips, err := lookupRealHosts(domain)
		if err != nil {
			// Dominio pode estar fora do ar; nao e erro fatal.
			continue
		}

		for _, ip := range ips {
			if err := adicionarRegra(nomeRegra("", ip), ip, "", ""); err != nil {
				return fmt.Errorf("failed to block IP %s of domain %s: %w", ip, domain, err)
			}
		}
	}

	// Passo 3: bloqueio de DoH.
	if err := BlockDoH(); err != nil {
		return fmt.Errorf("failed to block the DoH servers: %w", err)
	}

	return nil
}

// RemoveFirewall apaga todas as regras do Open Turkey (idempotente).
func RemoveFirewall() error {
	return removerTodasAsRegras()
}

// IsFirewallApplied verifica se as regras esperadas estao presentes.
//
// The check is for PRESENCE (every expected name exists), not for exact
// exata. Isso e deliberado e importa:
//
//   - Se alguem apagar uma regra, o nome esperado some → reaplicamos. É o que o
//     daemon precisa detectar.
//   - Se o DNS rotaciona IPs, a comparacao exata falharia a cada ciclo de 5s e
//     o firewall seria reaplicado sem parar. Com presenca, so reaplicamos quando
//     falta algo de fato.
//
// Regras orfas (de IPs que o dominio deixou de usar) sao limpas no proximo
// ApplyFirewall, que sempre apaga tudo antes de recriar. Um pequeno excesso de
// bloqueio temporario e preferivel a reescrever o firewall continuamente.
//
// A verificacao e feita por NOME de regra, nao por conteudo: como os nomes sao
// deterministic (derived from the IP), comparing names suffices and is immune to
// localizacao do Windows.
func IsFirewallApplied(domains []string) bool {
	esperados, err := nomesEsperados(domains)
	if err != nil {
		return false
	}

	existentes, err := listarNomesDeRegras()
	if err != nil {
		return false
	}

	return contemTodos(existentes, esperados)
}

// BlockDoH bloqueia a porta 443 dos servidores DoH conhecidos.
func BlockDoH() error {
	for _, ip := range dohServersIPv4 {
		if err := adicionarRegra(nomeRegra("doh-", ip), ip, "TCP", "443"); err != nil {
			return fmt.Errorf("failed to block the DoH server %s: %w", ip, err)
		}
	}
	return nil
}

// =============================================================================
// Helpers
// =============================================================================

// nomeRegra gera um nome de regra deterministico e curto a partir do IP.
//
// Usamos hash8 em vez do IP cru porque IPv6 contem ":" e "%", que sao
// problematicos em nomes de regra do netsh. O prefixo "doh-" separa as regras de
// DoH das regras de dominio.
func nomeRegra(prefixo, ip string) string {
	sum := sha256.Sum256([]byte(prefixo + ip))
	return rulePrefix + prefixo + hex.EncodeToString(sum[:4])
}

// nomesEsperados calcula o conjunto de nomes de regra que ApplyFirewall deve
// produzir para os dominios informados.
func nomesEsperados(domains []string) ([]string, error) {
	conjunto := make(map[string]bool)

	for _, domain := range domains {
		domain = NormalizarDominio(domain)
		if domain == "" {
			continue
		}

		// Same resolver as ApplyFirewall: the hosts file already sinks these
		// domains, so net.LookupHost here would compare sinkhole-derived rule names
		// against rules that were created from sinkhole addresses - the check would
		// pass while the real IPs stayed reachable.
		ips, err := lookupRealHosts(domain)
		if err != nil {
			continue
		}

		for _, ip := range ips {
			conjunto[nomeRegra("", ip)] = true
		}
	}

	for _, ip := range dohServersIPv4 {
		conjunto[nomeRegra("doh-", ip)] = true
	}

	nomes := make([]string, 0, len(conjunto))
	for nome := range conjunto {
		nomes = append(nomes, nome)
	}
	sort.Strings(nomes)
	return nomes, nil
}

// adicionarRegra cria uma regra de saida que bloqueia o IP informado.
//
// Se protocolo/porta forem vazios, a regra bloqueia todo o trafego para o IP
// (equivalente ao "iptables -d <ip> -j DROP").
func adicionarRegra(nome, ip, protocolo, porta string) error {
	args := []string{
		"advfirewall", "firewall", "add", "rule",
		"name=" + nome,
		"dir=out",
		"action=block",
		"remoteip=" + ip,
		"profile=any",
		"enable=yes",
	}

	if protocolo != "" {
		args = append(args, "protocol="+protocolo)
	}
	if porta != "" {
		args = append(args, "remoteport="+porta)
	}

	return runNetsh(args...)
}

// listarNomesDeRegras retorna os nomes das nossas regras de saida atualmente
// existentes.
//
// Estrategia: listar as regras de saida e varrer a saida crua procurando os
// nossos nomes. Como o nome e nosso e unico no sistema, nao precisamos parsear
// rotulos como "Rule Name:"/"Nome da Regra:" - o que quebraria em Windows em
// Portuguese. The names appear literally in any language.
//
// O netsh retorna exit 1 quando nenhuma regra casa. A mensagem e LOCALIZADA
// ("No rules match the specified criteria." / "Nenhuma regra corresponde..."),
// entao nao da para testar por texto. Tratamos esse caso pela saida: se nenhum
// nome nosso apareceu, o conjunto e vazio - que e exatamente o que queremos.
func listarNomesDeRegras() ([]string, error) {
	saida, err := runNetshOutput("advfirewall", "firewall", "show", "rule",
		"name=all", "dir=out", "type=static")

	encontrados := extrairNomesDeRegras(saida)
	sort.Strings(encontrados)

	if err != nil {
		// O netsh retorna exit 1 quando nenhuma regra casa. Nesse caso a saida
		// e apenas a mensagem localizada de "nenhuma regra" e nao encontramos
		// nenhum nome nosso - entao o conjunto e legitimamente vazio.
		if len(encontrados) == 0 {
			return nil, nil
		}
		// Encontramos regras mas o comando falhou: e erro de verdade.
		return nil, fmt.Errorf("failed to list the firewall rules: %w", err)
	}

	return encontrados, nil
}

// extrairNomesDeRegras e pura (sem I/O) para poder ser testada sem admin.
//
// Percorre as linhas e devolve cada token que comeca com o nosso prefixo,
// respeitando o tamanho maximo do nome.
func extrairNomesDeRegras(saida string) []string {
	conjunto := make(map[string]bool)

	for _, linha := range strings.Split(saida, "\n") {
		for _, campo := range strings.Fields(linha) {
			if !strings.HasPrefix(campo, rulePrefix) {
				continue
			}
			// Rule names are at most 255 characters; ours are short.
			// Isso tambem descarta lixo acidental.
			if len(campo) > 64 {
				continue
			}
			conjunto[campo] = true
		}
	}

	nomes := make([]string, 0, len(conjunto))
	for nome := range conjunto {
		nomes = append(nomes, nome)
	}
	sort.Strings(nomes)
	return nomes
}

// removerTodasAsRegras apaga as nossas regras de saida uma a uma.
//
// Nao existe "apagar por prefixo": as regras do netsh sao identificadas por
// nome, entao enumeramos e apagamos cada uma.
//
// It is idempotent: with no rules present it does nothing.
func removerTodasAsRegras() error {
	nomes, err := listarNomesDeRegras()
	if err != nil {
		return err
	}

	for _, nome := range nomes {
		if err := runNetsh("advfirewall", "firewall", "delete", "rule", "name="+nome); err != nil {
			return fmt.Errorf("failed to remove rule %s: %w", nome, err)
		}
	}

	return nil
}

// runNetsh executa um comando netsh e devolve stderr nas mensagens.
func runNetsh(args ...string) error {
	cmd := exec.Command("netsh", args...)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		stderrStr := strings.TrimSpace(stderr.String())
		if stderrStr != "" {
			return fmt.Errorf("failed to run netsh %s: %s (error: %w)",
				strings.Join(args, " "), stderrStr, err)
		}
		return fmt.Errorf("failed to run netsh %s: %w", strings.Join(args, " "), err)
	}

	return nil
}

// runNetshOutput executa netsh e retorna a saida combinada.
//
// O `netsh advfirewall firewall show rule` retorna exit 1 quando nenhuma regra
// matches the criteria. That is NOT an error for us - it means an empty set.
// Como a mensagem e localizada, nao da para detecta-la por texto. Por isso
// devolvemos a saida junto do erro e deixamos o chamador decidir: o unico
// consumidor (listarNomesDeRegras) so falha se o erro for real E nenhum nome
// nosso tiver aparecido.
func runNetshOutput(args ...string) (string, error) {
	cmd := exec.Command("netsh", args...)

	output, err := cmd.CombinedOutput()
	if err != nil {
		// Retornamos saida E erro para que o chamador possa distinguir
		// "sem regras" (exit 1 com mensagem informativa) de uma falha real.
		return string(output), err
	}

	return string(output), nil
}
