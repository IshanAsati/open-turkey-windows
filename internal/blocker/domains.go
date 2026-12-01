// domains.go - pure domain and blocking-pattern logic.
//
// This file has NO build tag: it is the portable core shared between Linux and
// Windows. Nothing here touches the filesystem, the registry or the firewall -
// only string transformations, which is why the tests run on any OS.
//
// The functions here feed every blocking layer:
//   - NormalizarDominio    -> used by the CLI, the DB and the hosts layer
//   - gerarPadroesFirefox  -> WebsiteFilter match-patterns
//   - gerarFiltrosChromium -> URLBlocklist bare filters
package blocker

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// removerPrefixoWWW strips a leading "www." from a host, but only when at least
// two labels remain. Without that guard, a single-label host such as "www.com"
// (a real registrable domain) would collapse to "com" - and the bare Chromium
// filter / the Firefox wildcard "*://*.com/*" would then match the whole ".com".
func removerPrefixoWWW(host string) string {
	semWWW := strings.TrimPrefix(host, "www.")
	if strings.Contains(semWWW, ".") {
		return semWWW
	}
	return host
}

// gerarPadroesFirefox converte dominios em match-patterns para a politica
// WebsiteFilter do Firefox.
//
// Para cada dominio, gera dois padroes:
//   - *://*.domain.com/*  -> subdomains (www, m, app, etc.)
//   - *://domain.com/*    -> root domain
//
// O formato *://.../* e o esperado pelo WebsiteFilter do Firefox:
//   - *://  -> any protocol (http, https, etc.)
//   - *.    -> any subdomain
//   - /*    -> any path inside the site
//
// IMPORTANT: this format does NOT apply to the Chromium/Chrome/Brave URLBlocklist
// (que descarta esses curingas) - para essa familia, use gerarFiltrosChromium.
func gerarPadroesFirefox(domains []string) []string {
	conjunto := make(map[string]bool)

	for _, dominio := range domains {
		host := NormalizarDominio(dominio)
		if host == "" {
			continue
		}

		// Padrao 1: bloqueia o host exato (ex: *://facebook.com/*)
		conjunto[fmt.Sprintf("*://%s/*", host)] = true

		// Padrao 2: bloqueia subdominios. Se o host comeca com "www.",
		// geramos o wildcard em cima do host sem www (evita "*.www.*").
		base := removerPrefixoWWW(host)
		conjunto[fmt.Sprintf("*://*.%s/*", base)] = true
	}

	padroes := make([]string, 0, len(conjunto))
	for p := range conjunto {
		padroes = append(padroes, p)
	}
	sort.Strings(padroes)
	return padroes
}

// gerarFiltrosChromium converts domains into URLBlocklist filters, as used by
// Chromium, Google Chrome, Brave and Microsoft Edge.
//
// The URLBlocklist does not use match-patterns like Firefox. The format is
// "[scheme://][.]host[:port][/path][@query]" and a bare filter such as
// "uol.com.br" already matches the root domain AND every subdomain (www, m,
// folha, ...) AND every path. Wildcards such as "*://*.host/*" are INVALID
// and the browser silently drops them - that was the bug that let
// subdomains (e.g. folha.uol.com.br) through even with uol.com.br blocked.
// Ref.: https://www.chromium.org/administrators/url-blocklist-filter-format/
//
// That is why we generate ONE filter per domain, always the base host: we drop a
// "www." prefix because the bare filter already covers root and subdomains,
// and a leading "." would restrict exactly what we want to catch.
func gerarFiltrosChromium(domains []string) []string {
	conjunto := make(map[string]bool)

	for _, dominio := range domains {
		host := NormalizarDominio(dominio)
		if host == "" {
			continue
		}

		// O filtro bare "dominio.com" ja cobre "www.dominio.com" e demais
		// subdominios, entao normalizamos removendo o "www." da entrada.
		host = removerPrefixoWWW(host)

		conjunto[host] = true
	}

	filtros := make([]string, 0, len(conjunto))
	for f := range conjunto {
		filtros = append(filtros, f)
	}
	sort.Strings(filtros)
	return filtros
}

// NormalizarDominio reduces a user entry to the canonical host used by
// todas as camadas: minusculas, sem scheme, sem caminho, sem porta e sem ponto
// Every layer. It is exported because the CLI and cmd/fix-domains need it too.
func NormalizarDominio(entrada string) string {
	s := strings.TrimSpace(strings.ToLower(entrada))
	if s == "" {
		return ""
	}

	// Se for uma URL completa, extraimos o host.
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err == nil && u != nil && u.Host != "" {
			s = u.Host
		}
	}

	// Remove qualquer caminho (ex: "example.com/foo").
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}

	// Remove porta (ex: "example.com:443").
	if i := strings.LastIndexByte(s, ':'); i >= 0 && !strings.Contains(s, "]") {
		s = s[:i]
	}

	s = strings.TrimSpace(strings.TrimSuffix(s, "."))
	if s == "" {
		return ""
	}

	return s
}

// mesmoConjunto reports whether two slices hold the SAME set of
// strings, ignoring order and duplicates. The expected slice is already deduped
// e ordenados dos geradores, basta comparar o tamanho do conjunto existente com
// o numero de esperados e confirmar que todo esperado esta presente.
func mesmoConjunto(existentes, esperados []string) bool {
	conjuntoExistente := make(map[string]bool, len(existentes))
	for _, e := range existentes {
		conjuntoExistente[e] = true
	}

	if len(conjuntoExistente) != len(esperados) {
		return false
	}

	for _, e := range esperados {
		if !conjuntoExistente[e] {
			return false
		}
	}

	return true
}

// contemTodos retorna true se todos os itens de esperados estao em existentes.
//
// Usado na verificacao do firewall: queremos saber se falta alguma regra (o que
// indica adulteracao), nao se ha regras extras (que sao apenas residuo de um
// conjunto de IPs anterior e serao limpas no proximo apply).
func contemTodos(existentes, esperados []string) bool {
	conjuntoExistente := make(map[string]bool, len(existentes))
	for _, e := range existentes {
		conjuntoExistente[e] = true
	}

	for _, e := range esperados {
		if !conjuntoExistente[e] {
			return false
		}
	}

	return true
}

// sinkholeIPs are the addresses our own hosts section maps blocked domains to.
// They are not real destinations: a firewall rule pointing at them protects
// nothing, and a rule that expects them to be blocked is not evidence of drift.
// See resolverVisivel in ipresolve.go for why this matters.
var sinkholeIPs = map[string]bool{
	"0.0.0.0":   true,
	"::":        true,
	"::0":       true,
	"127.0.0.1": true,
	"::1":       true,
}

// isSinkholeIP reports whether an address returned by the resolver is actually one
// of our own hosts-file redirections rather than the domain's real address.
func isSinkholeIP(ip string) bool {
	return sinkholeIPs[ip]
}

// extrairDestinosDrop extracts the destination address of every DROP rule from
// `iptables -L <chain> -n` output.
//
// This lives here (no build tag) rather than in firewall_linux.go because it is
// pure string handling with no iptables dependency, so it can be unit tested on any
// OS - and because the drift check it feeds is the part most likely to regress.
//
// The output is whitespace-separated columns whose first field is the target and
// whose last field is the destination. IPv6 text contains ":", so the address is
// taken verbatim instead of parsed.
func extrairDestinosDrop(output string) map[string]bool {
	destinos := make(map[string]bool)

	for i, linha := range strings.Split(output, "\n") {
		// The first two lines are headers and never carry our rules.
		if i < 2 {
			continue
		}

		campos := strings.Fields(linha)
		if len(campos) < 2 {
			continue
		}

		if campos[0] != "DROP" {
			continue
		}

		destinos[campos[len(campos)-1]] = true
	}

	return destinos
}

// extrairStringsDeInterface converte um valor interface{} (que pode ser
// um array JSON decodificado) em um slice de strings Go.
//
// Quando decodificamos JSON generico com json.Unmarshal em um
// map[string]interface{}, os arrays viram []interface{} (nao []string).
// Cada elemento do array e um interface{} que precisa ser convertido
// para string individualmente.
func extrairStringsDeInterface(valor interface{}) []string {
	array, ok := valor.([]interface{})
	if !ok {
		return nil
	}

	var resultado []string
	for _, item := range array {
		if str, ok := item.(string); ok {
			resultado = append(resultado, str)
		}
	}

	return resultado
}
