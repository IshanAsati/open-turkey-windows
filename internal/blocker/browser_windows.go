//go:build windows

// browser_windows.go - camada 3 no Windows: politicas enterprise no registry.
//
// No Windows os navegadores nao leem JSON de /etc - eles leem politicas de
// HKLM\Software\Policies\<vendor>. Como essa chave so pode ser escrita por
// Administrador/SYSTEM, o usuario nao consegue desativar a politica de dentro
// from inside the browser (not even in private mode), exactly as on Linux.
//
// FORMATO DAS LISTAS (verificado na documentacao oficial):
// Politicas do tipo lista sao representadas por VALORES NUMERADOS a partir de 1,
// dentro de uma SUBCHAVE com o nome da politica:
//
//	HKLM\Software\Policies\Google\Chrome\URLBlocklist
//	    1 = "facebook.com"   (REG_SZ)
//	    2 = "youtube.com"    (REG_SZ)
//
//	HKLM\Software\Policies\Mozilla\Firefox\WebsiteFilter\Block
//	    1 = "*://*.facebook.com/*"
//	    2 = "*://facebook.com/*"
//
// Por isso nao usamos JSON aqui: escrevemos os mesmos padroes gerados em
// domains.go como valores numerados. A verificacao compara o conjunto lido do
// registry com o esperado, igual ao Linux (mesmoConjunto).
//
// DELIBERATE DIFFERENCE FROM LINUX: we include Microsoft Edge, which is the
// navegador padrao do Windows. Um bloqueador que ignora o navegador padrao teria
// um buraco obvio.
package blocker

import (
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// Chaves de politica por navegador. O Chromium e o Edge usam os mesmos filtros
// bare do URLBlocklist; o Firefox usa match-patterns em WebsiteFilter\Block.
const (
	firefoxPoliciesKey  = `Software\Policies\Mozilla\Firefox`
	chromiumPoliciesKey = `Software\Policies\Chromium`
	chromePoliciesKey   = `Software\Policies\Google\Chrome`
	bravePoliciesKey    = `Software\Policies\BraveSoftware\Brave`
	edgePoliciesKey     = `Software\Policies\Microsoft\Edge`
)

// chromiumFamilyKeys lista as chaves que usam URLBlocklist.
var chromiumFamilyKeys = []string{
	chromiumPoliciesKey,
	chromePoliciesKey,
	bravePoliciesKey,
	edgePoliciesKey,
}

// ApplyBrowserPolicies grava as politicas de bloqueio no registry.
func ApplyBrowserPolicies(domains []string) error {
	padroesFirefox := gerarPadroesFirefox(domains)
	filtrosChromium := gerarFiltrosChromium(domains)

	if err := aplicarWebsiteFilterFirefox(padroesFirefox); err != nil {
		return fmt.Errorf("failed to apply the Firefox policy: %w", err)
	}

	for _, chave := range chromiumFamilyKeys {
		if err := aplicarURLBlocklist(chave, filtrosChromium); err != nil {
			return fmt.Errorf("failed to apply the policy in %s: %w", chave, err)
		}
	}

	// Endurecimento extra do Windows: desliga DNS-over-HTTPS nos navegadores.
	// No Linux isso e feito bloqueando os IPs de DoH na porta 443; aqui, alem
	// disso, desligamos o recurso por politica - bem mais confiavel.
	if err := aplicarBloqueioDoH(); err != nil {
		return fmt.Errorf("failed to disable DNS-over-HTTPS: %w", err)
	}

	return nil
}

// RemoveBrowserPolicies remove APENAS o que o Open Turkey escreveu.
//
// Importante: nunca apagamos a chave do vendor inteira - apenas as subchaves
// que criamos. Assim outras politicas configuradas pelo administrador (ou por
// um dominio corporativo) sobrevivem, igual ao merge do Firefox no Linux.
func RemoveBrowserPolicies() error {
	if err := removerChave(`Software\Policies\Mozilla\Firefox\WebsiteFilter\Block`); err != nil {
		return fmt.Errorf("failed to remove the Firefox WebsiteFilter: %w", err)
	}

	for _, chave := range chromiumFamilyKeys {
		if err := removerChave(chave + `\URLBlocklist`); err != nil {
			return fmt.Errorf("failed to remove the URLBlocklist from %s: %w", chave, err)
		}
	}

	if err := removerBloqueioDoH(); err != nil {
		return fmt.Errorf("failed to restore DNS-over-HTTPS: %w", err)
	}

	return nil
}

// IsBrowserPoliciesApplied checks that every expected policy key holds exactly the
// expected set of values. Any value missing, extra or changed makes the daemon
// reapply (tamper detection).
//
// The empty-expected-set case does NOT report drift. Reporting drift there would
// make the daemon reapply the policy layer on every 5-second tick forever -
// including when an active block has apps but no sites. An empty expected set is a
// legitimate state (the daemon removes the policies outright when no active block
// remains), so "applied" just means "no stale policy of ours survives".
func IsBrowserPoliciesApplied(domains []string) bool {
	padroesFirefox := gerarPadroesFirefox(domains)
	filtrosChromium := gerarFiltrosChromium(domains)

	if len(padroesFirefox) == 0 || len(filtrosChromium) == 0 {
		if chaveTemValores(`Software\Policies\Mozilla\Firefox\WebsiteFilter\Block`) {
			return false
		}
		for _, chave := range chromiumFamilyKeys {
			if chaveTemValores(chave + `\URLBlocklist`) {
				return false
			}
		}
		return true
	}

	if !verificarValoresNumerados(`Software\Policies\Mozilla\Firefox\WebsiteFilter\Block`, padroesFirefox) {
		return false
	}

	for _, chave := range chromiumFamilyKeys {
		if !verificarValoresNumerados(chave+`\URLBlocklist`, filtrosChromium) {
			return false
		}
	}

	return true
}

// chaveTemValores reports whether a policy key of ours still holds numbered values.
func chaveTemValores(caminho string) bool {
	chave, err := registry.OpenKey(registry.LOCAL_MACHINE, caminho, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return false
	}
	defer chave.Close()

	nomes, err := chave.ReadValueNames(0)
	if err != nil {
		return false
	}

	return len(nomes) > 0
}

// =============================================================================
// URLs em bloco
// =============================================================================

// aplicarURLBlocklist (re)grava a subchave URLBlocklist com valores 1..N.
func aplicarURLBlocklist(chaveVendor string, filtros []string) error {
	return gravarValoresNumerados(chaveVendor+`\URLBlocklist`, filtros)
}

// aplicarWebsiteFilterFirefox grava Block, preservando Exceptions e o resto.
func aplicarWebsiteFilterFirefox(padroes []string) error {
	return gravarValoresNumerados(`Software\Policies\Mozilla\Firefox\WebsiteFilter\Block`, padroes)
}

// =============================================================================
// DNS-over-HTTPS
// =============================================================================

// aplicarBloqueioDoH desativa DoH na familia Chromium e no Firefox.
func aplicarBloqueioDoH() error {
	for _, chave := range chromiumFamilyKeys {
		if err := gravarString(chave, "DnsOverHttpsMode", "off"); err != nil {
			return err
		}
	}

	// Firefox: DNSOverHTTPS\Enabled = 0 (DWORD) desliga o DoH.
	return gravarDword(firefoxPoliciesKey+`\DNSOverHTTPS`, "Enabled", 0)
}

// removerBloqueioDoH remove apenas os valores que escrevemos.
func removerBloqueioDoH() error {
	for _, chave := range chromiumFamilyKeys {
		if err := removerValor(chave, "DnsOverHttpsMode"); err != nil {
			return err
		}
	}

	return removerValor(firefoxPoliciesKey+`\DNSOverHTTPS`, "Enabled")
}

// =============================================================================
// Helpers de registry
// =============================================================================

// gravarValoresNumerados (re)cria a subchave e grava os valores 1..N.
//
// Recriar em vez de atualizar e o equivalente ao "sobrescrever o arquivo" do
// Linux: garante que valores antigos (de uma lista maior) nao sobrevivam.
func gravarValoresNumerados(caminho string, valores []string) error {
	if err := removerChave(caminho); err != nil {
		return err
	}

	chave, _, err := registry.CreateKey(registry.LOCAL_MACHINE, caminho, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return fmt.Errorf("failed to create HKLM\\%s: %w", caminho, err)
	}
	defer chave.Close()

	for i, valor := range valores {
		nome := fmt.Sprintf("%d", i+1)
		if err := chave.SetStringValue(nome, valor); err != nil {
			return fmt.Errorf("failed to write value %q to HKLM\\%s: %w", nome, caminho, err)
		}
	}

	return nil
}

// verificarValoresNumerados reads values 1..N and compares them as a set.
func verificarValoresNumerados(caminho string, esperados []string) bool {
	chave, err := registry.OpenKey(registry.LOCAL_MACHINE, caminho, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return false
	}
	defer chave.Close()

	nomes, err := chave.ReadValueNames(0)
	if err != nil {
		return false
	}

	var existentes []string
	for _, nome := range nomes {
		valor, _, err := chave.GetStringValue(nome)
		if err != nil {
			continue
		}
		existentes = append(existentes, valor)
	}

	return mesmoConjunto(existentes, esperados)
}

// removerChave apaga uma subchave inteira, se existir.
func removerChave(caminho string) error {
	if err := registry.DeleteKey(registry.LOCAL_MACHINE, caminho); err != nil {
		if err == registry.ErrNotExist {
			return nil
		}
		// DeleteKey fails when the key has subkeys. Ours do not, so
		// isso so aconteceria em adulteracao - removemos em profundidade.
		return removerChaveRecursivo(caminho)
	}
	return nil
}

// removerChaveRecursivo remove subchaves de baixo para cima.
func removerChaveRecursivo(caminho string) error {
	chave, err := registry.OpenKey(registry.LOCAL_MACHINE, caminho, registry.ENUMERATE_SUB_KEYS|registry.WOW64_64KEY)
	if err != nil {
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}

	subchaves, err := chave.ReadSubKeyNames(-1)
	chave.Close()
	if err != nil {
		return err
	}

	for _, sub := range subchaves {
		if err := removerChaveRecursivo(caminho + `\` + sub); err != nil {
			return err
		}
	}

	if err := registry.DeleteKey(registry.LOCAL_MACHINE, caminho); err != nil && err != registry.ErrNotExist {
		return err
	}
	return nil
}

// removerValor apaga um unico valor de uma chave, preservando a chave.
func removerValor(caminho, nome string) error {
	chave, err := registry.OpenKey(registry.LOCAL_MACHINE, caminho, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}
	defer chave.Close()

	if err := chave.DeleteValue(nome); err != nil && err != registry.ErrNotExist {
		return err
	}
	return nil
}

// gravarString grava um valor REG_SZ.
func gravarString(caminho, nome, valor string) error {
	chave, _, err := registry.CreateKey(registry.LOCAL_MACHINE, caminho, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return fmt.Errorf("failed to create HKLM\\%s: %w", caminho, err)
	}
	defer chave.Close()

	if err := chave.SetStringValue(nome, valor); err != nil {
		return fmt.Errorf("failed to write %s em HKLM\\%s: %w", nome, caminho, err)
	}
	return nil
}

// gravarDword grava um valor REG_DWORD.
func gravarDword(caminho, nome string, valor uint32) error {
	chave, _, err := registry.CreateKey(registry.LOCAL_MACHINE, caminho, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return fmt.Errorf("failed to create HKLM\\%s: %w", caminho, err)
	}
	defer chave.Close()

	if err := chave.SetDWordValue(nome, valor); err != nil {
		return fmt.Errorf("failed to write %s em HKLM\\%s: %w", nome, caminho, err)
	}
	return nil
}
