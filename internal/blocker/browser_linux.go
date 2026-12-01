//go:build linux

// browser_linux.go - camada 3 no Linux: arquivos de politica em /etc.
//
// Navegadores enterprise (Firefox, Chromium, Chrome, Brave) leem arquivos JSON
// de diretorios do sistema. Como sao root-owned, o usuario nao consegue
// disable them from inside the browser - not even in private mode.
//
// O Firefox usa um arquivo compartilhado (policies.json), entao fazemos merge
// so other policies are not erased. The Chromium family reads every .json in
// managed/, entao temos um arquivo so nosso (open-turkey.json).
package blocker

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const (
	// firefoxPolicyPath e o arquivo de politicas do Firefox.
	firefoxPolicyPath = "/etc/firefox/policies/policies.json"

	// chromiumPolicyPath e o arquivo de politicas do Chromium.
	chromiumPolicyPath = "/etc/chromium/policies/managed/open-turkey.json"

	// chromePolicyPath e o arquivo de politicas do Google Chrome.
	chromePolicyPath = "/etc/opt/chrome/policies/managed/open-turkey.json"

	// bravePolicyPath e o arquivo de politicas do Brave.
	bravePolicyPath = "/etc/brave/policies/managed/open-turkey.json"
)

// ApplyBrowserPolicies cria as politicas de bloqueio para todos os navegadores.
//
// ATTENTION - Firefox and Chromium use DIFFERENT pattern formats, and treating
// como iguais ja causou bug em producao (subdominios como folha.uol.com.br
// passavam pelo Brave/Chrome). Por isso geramos DOIS conjuntos - ver
// gerarPadroesFirefox e gerarFiltrosChromium em domains.go.
func ApplyBrowserPolicies(domains []string) error {
	padroesFirefox := gerarPadroesFirefox(domains)
	filtrosChromium := gerarFiltrosChromium(domains)

	if err := aplicarPoliticaFirefox(padroesFirefox); err != nil {
		return fmt.Errorf("failed to apply the Firefox policy: %w", err)
	}

	// Chromium, Chrome e Brave compartilham o formato URLBlocklist e diferem
	// apenas no diretorio.
	for caminho, navegador := range map[string]string{
		chromiumPolicyPath: "Chromium",
		chromePolicyPath:   "Google Chrome",
		bravePolicyPath:    "Brave",
	} {
		if err := aplicarPoliticaChromium(caminho, filtrosChromium); err != nil {
			return fmt.Errorf("failed to apply the %s policy: %w", navegador, err)
		}
	}

	return nil
}

// RemoveBrowserPolicies remove as politicas de bloqueio de todos os navegadores.
//
// Firefox: o arquivo pode conter outras politicas, entao removemos apenas o
// WebsiteFilter (e so apagamos o arquivo se ele ficar vazio).
// Chromium/Chrome/Brave: basta deletar o nosso arquivo.
func RemoveBrowserPolicies() error {
	if err := removerPoliticaFirefox(); err != nil {
		return fmt.Errorf("failed to remove the Firefox policy: %w", err)
	}

	for caminho, navegador := range map[string]string{
		chromiumPolicyPath: "Chromium",
		chromePolicyPath:   "Google Chrome",
		bravePolicyPath:    "Brave",
	} {
		if err := removerArquivoPolitica(caminho); err != nil {
			return fmt.Errorf("failed to remove the %s policy: %w", navegador, err)
		}
	}

	return nil
}

// IsBrowserPoliciesApplied reports whether every browser that has a policies
// directory on this machine holds exactly the expected set of patterns.
//
// A browser is only inspected when its policy directory exists: that is the
// "is it installed?" heuristic, and a browser that is not installed cannot be
// drifted.
//
// The empty-expected-set case deliberately does NOT return false. Returning false
// there means "the layer is drifted", so the daemon would reapply it on every tick
// forever - including when an active block has only apps and no sites. The daemon
// removes the policies outright when no active block remains, so an empty expected
// set is a legitimate state, not drift.
func IsBrowserPoliciesApplied(domains []string) bool {
	padroesFirefox := gerarPadroesFirefox(domains)
	filtrosChromium := gerarFiltrosChromium(domains)

	if len(padroesFirefox) == 0 || len(filtrosChromium) == 0 {
		// Nothing expected: the layer is "applied" as long as no stale policy of
		// ours survives. A surviving policy would keep blocking domains the user
		// already removed from every block.
		return !politicaFirefoxTemBlock() && !algumaPoliticaChromiumExiste()
	}

	if diretorioExiste(filepath.Dir(firefoxPolicyPath)) {
		if !verificarPoliticaFirefox(padroesFirefox) {
			return false
		}
	}

	for caminho := range map[string]string{
		chromiumPolicyPath: "",
		chromePolicyPath:   "",
		bravePolicyPath:    "",
	} {
		if diretorioExiste(filepath.Dir(caminho)) {
			if !verificarPoliticaChromium(caminho, filtrosChromium) {
				return false
			}
		}
	}

	return true
}

// politicaFirefoxTemBlock reports whether policies.json still carries a
// WebsiteFilter.Block list of ours.
func politicaFirefoxTemBlock() bool {
	conteudo, err := os.ReadFile(firefoxPolicyPath)
	if err != nil {
		return false
	}

	var politicaRaiz map[string]interface{}
	if err := json.Unmarshal(conteudo, &politicaRaiz); err != nil {
		return false
	}

	policies, ok := politicaRaiz["policies"].(map[string]interface{})
	if !ok {
		return false
	}

	websiteFilter, ok := policies["WebsiteFilter"].(map[string]interface{})
	if !ok {
		return false
	}

	return len(extrairStringsDeInterface(websiteFilter["Block"])) > 0
}

// algumaPoliticaChromiumExiste reports whether any of our Chromium-family policy
// files survived.
func algumaPoliticaChromiumExiste() bool {
	for _, caminho := range []string{chromiumPolicyPath, chromePolicyPath, bravePolicyPath} {
		if _, err := os.Stat(caminho); err == nil {
			return true
		}
	}
	return false
}

// aplicarPoliticaFirefox faz MERGE: preserva outras politicas no mesmo arquivo
// e substitui apenas WebsiteFilter.Block pelo estado atual.
func aplicarPoliticaFirefox(padroes []string) error {
	dir := filepath.Dir(firefoxPolicyPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory %s: %w", dir, err)
	}

	politicaRaiz := make(map[string]interface{})

	conteudoExistente, err := os.ReadFile(firefoxPolicyPath)
	if err == nil && len(conteudoExistente) > 0 {
		if err := json.Unmarshal(conteudoExistente, &politicaRaiz); err != nil {
			politicaRaiz = make(map[string]interface{})
		}
	}

	policies, ok := politicaRaiz["policies"].(map[string]interface{})
	if !ok {
		policies = make(map[string]interface{})
	}

	websiteFilter, ok := policies["WebsiteFilter"].(map[string]interface{})
	if !ok {
		websiteFilter = make(map[string]interface{})
	}

	// Substituimos o Block por inteiro (sem merge) - merge impediria remocoes.
	blocksFinais := make([]string, 0, len(padroes))
	for _, p := range padroes {
		blocksFinais = append(blocksFinais, p)
	}

	websiteFilter["Block"] = blocksFinais
	policies["WebsiteFilter"] = websiteFilter
	politicaRaiz["policies"] = policies

	return gravarJSON(firefoxPolicyPath, politicaRaiz)
}

// removerPoliticaFirefox remove apenas o WebsiteFilter, preservando o resto.
func removerPoliticaFirefox() error {
	conteudo, err := os.ReadFile(firefoxPolicyPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("failed to read %s: %w", firefoxPolicyPath, err)
	}

	var politicaRaiz map[string]interface{}
	if err := json.Unmarshal(conteudo, &politicaRaiz); err != nil {
		return os.Remove(firefoxPolicyPath)
	}

	policies, ok := politicaRaiz["policies"].(map[string]interface{})
	if !ok {
		return nil
	}

	delete(policies, "WebsiteFilter")

	if len(policies) == 0 {
		if err := os.Remove(firefoxPolicyPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("failed to remove %s: %w", firefoxPolicyPath, err)
		}
		return nil
	}

	politicaRaiz["policies"] = policies
	return gravarJSON(firefoxPolicyPath, politicaRaiz)
}

// verificarPoliticaFirefox exige igualdade de conjunto em WebsiteFilter.Block.
func verificarPoliticaFirefox(padroesEsperados []string) bool {
	conteudo, err := os.ReadFile(firefoxPolicyPath)
	if err != nil {
		return false
	}

	var politicaRaiz map[string]interface{}
	if err := json.Unmarshal(conteudo, &politicaRaiz); err != nil {
		return false
	}

	policies, ok := politicaRaiz["policies"].(map[string]interface{})
	if !ok {
		return false
	}

	websiteFilter, ok := policies["WebsiteFilter"].(map[string]interface{})
	if !ok {
		return false
	}

	blocksExistentes := extrairStringsDeInterface(websiteFilter["Block"])

	return mesmoConjunto(blocksExistentes, padroesEsperados)
}

// aplicarPoliticaChromium grava o arquivo exclusivo do Open Turkey.
func aplicarPoliticaChromium(caminhoArquivo string, padroes []string) error {
	dir := filepath.Dir(caminhoArquivo)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory %s: %w", dir, err)
	}

	politica := map[string]interface{}{
		"URLBlocklist": padroes,
	}

	return gravarJSON(caminhoArquivo, politica)
}

// verificarPoliticaChromium exige igualdade de conjunto em URLBlocklist.
func verificarPoliticaChromium(caminhoArquivo string, padroesEsperados []string) bool {
	conteudo, err := os.ReadFile(caminhoArquivo)
	if err != nil {
		return false
	}

	var politica map[string]interface{}
	if err := json.Unmarshal(conteudo, &politica); err != nil {
		return false
	}

	blocksExistentes := extrairStringsDeInterface(politica["URLBlocklist"])

	return mesmoConjunto(blocksExistentes, padroesEsperados)
}

// removerArquivoPolitica deleta um arquivo de politica (idempotente).
func removerArquivoPolitica(caminhoArquivo string) error {
	err := os.Remove(caminhoArquivo)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove %s: %w", caminhoArquivo, err)
	}
	return nil
}

// gravarJSON serializa um mapa Go para JSON indentado e grava em 0644.
func gravarJSON(caminhoArquivo string, dados interface{}) error {
	jsonBytes, err := json.MarshalIndent(dados, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to serialise JSON: %w", err)
	}

	jsonBytes = append(jsonBytes, '\n')

	if err := os.WriteFile(caminhoArquivo, jsonBytes, 0644); err != nil {
		return fmt.Errorf("failed to write %s: %w", caminhoArquivo, err)
	}

	return nil
}

// diretorioExiste e a heuristica de "navegador instalado" no Linux.
func diretorioExiste(caminho string) bool {
	info, err := os.Stat(caminho)
	if err != nil {
		return false
	}
	return info.IsDir()
}
