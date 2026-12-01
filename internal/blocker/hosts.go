// hosts.go — camada 1: arquivo de hosts, compartilhado entre Linux e Windows.
//
// COMO FUNCIONA:
//
// Quando você digita "facebook.com", o sistema precisa descobrir o IP real. Para
// isso faz uma consulta DNS. MAS, antes de consultar a internet, o sistema SEMPRE
// verifica primeiro o arquivo de hosts — uma "lista telefônica local". Se o
// domínio está lá, o IP do arquivo é usado e o DNS externo nem é consultado.
//
// O truque: mapeamos os domínios bloqueados para 0.0.0.0 (endereço que não
// existe como destino). A conexão falha na hora, sem esperar timeout.
// Usamos 0.0.0.0 e não 127.0.0.1 porque localhost pode ter um servidor rodando
// e mostraria uma página confusa.
//
// Nossa seção é delimitada por marcadores, então nunca tocamos nas entradas
// originais do sistema:
//
//	# BEGIN OPEN-TURKEY
//	0.0.0.0 facebook.com
//	0.0.0.0 www.facebook.com
//	# END OPEN-TURKEY
//
// Este arquivo é comum aos dois sistemas. O que muda por plataforma (caminho do
// arquivo, quebra de linha e como descarregar o cache DNS) está em
// hosts_linux.go e hosts_windows.go.
package blocker

import (
	"fmt"
	"log"
	"os"
	"strings"
)

// beginMarker e endMarker delimitam a seção gerenciada pelo Open Turkey.
const (
	beginMarker = "# BEGIN OPEN-TURKEY"
	endMarker   = "# END OPEN-TURKEY"
)

// ApplyHosts bloqueia os domínios no arquivo de hosts da plataforma.
//
// Para cada domínio adicionamos DUAS entradas — com e sem "www." — porque o
// sistema trata "facebook.com" e "www.facebook.com" como hosts diferentes.
func ApplyHosts(domains []string) error {
	if err := applyHostsAt(hostsPath, domains); err != nil {
		return err
	}

	// Descarregar o cache é importante no Windows (sem isso o domínio já
	// consultado continuaria resolvendo para o IP real até o TTL expirar).
	// Mas é melhor-esforço: o arquivo já foi escrito, e falhar aqui não deve
	// desfazer a camada nem abortar o restante da ativação.
	if err := flushDNSCache(); err != nil {
		log.Printf("blocker: warning: could not flush the DNS cache: %v", err)
	}

	return nil
}

// RemoveHosts remove apenas a nossa seção, preservando o resto do arquivo.
func RemoveHosts() error {
	if err := removeHostsAt(hostsPath); err != nil {
		return err
	}

	if err := flushDNSCache(); err != nil {
		log.Printf("blocker: warning: could not flush the DNS cache: %v", err)
	}

	return nil
}

// IsHostsApplied verifica se TODOS os domínios esperados estão na nossa seção.
func IsHostsApplied(domains []string) bool {
	return isHostsAppliedAt(hostsPath, domains)
}

// isHostsAppliedAt é a implementação testável: verifica qualquer caminho.
//
// The comparison is per ENTRY (address + hostname pair), never a substring search.
// That difference is a genuine tamper-detection bug rather than a nicety:
// "0.0.0.0 example.com" is a substring of "0.0.0.0 example.com.br", so the old
// substring check reported example.com as blocked as soon as a look-alike longer
// domain was present. The daemon then never repaired the missing entry and
// example.com stayed reachable for the whole duration of the block.
func isHostsAppliedAt(caminho string, domains []string) bool {
	conteudo, err := os.ReadFile(caminho)
	if err != nil {
		return false
	}

	texto := string(conteudo)

	if !strings.Contains(texto, beginMarker) || !strings.Contains(texto, endMarker) {
		return false
	}

	mapeados := hostsDaSecao(texto)

	for _, dominio := range domains {
		dominio = NormalizarDominio(dominio)
		if dominio == "" {
			continue
		}

		if !mapeados[dominio] {
			return false
		}

		if strings.HasPrefix(dominio, "www.") {
			if !mapeados[strings.TrimPrefix(dominio, "www.")] {
				return false
			}
		} else {
			if !mapeados["www."+dominio] {
				return false
			}
		}
	}

	return true
}

// hostsDaSecao returns the set of hostnames that our section maps to a sinkhole.
//
// Only lines whose first field is one of our sinkhole addresses count, so a
// hand-edited line pointing a blocked domain at a real IP is reported as drift
// instead of being mistaken for a healthy entry.
func hostsDaSecao(conteudo string) map[string]bool {
	resultado := make(map[string]bool)

	for _, linha := range strings.Split(extrairSecaoOpenTurkey(conteudo), "\n") {
		campos := strings.Fields(linha)
		if len(campos) < 2 || !isSinkholeIP(campos[0]) {
			continue
		}

		for _, host := range campos[1:] {
			if normalizado := NormalizarDominio(host); normalizado != "" {
				resultado[normalizado] = true
			}
		}
	}

	return resultado
}

// applyHostsAt é a implementação testável: opera em qualquer caminho.
//
// Deliberadamente NÃO descarrega o cache DNS — quem faz isso é ApplyHosts. Isso
// mantém esta função pura o suficiente para testar sem privilégios.
func applyHostsAt(caminho string, domains []string) error {
	conteudo, err := os.ReadFile(caminho)
	if err != nil {
		return fmt.Errorf("failed to read the file %s: %w", caminho, err)
	}

	conteudoLimpo := removerSecaoOpenTurkey(string(conteudo))

	var secao strings.Builder
	secao.WriteString(beginMarker + lineEnding)

	for _, dominio := range domains {
		dominio = NormalizarDominio(dominio)
		if dominio == "" {
			continue
		}

		secao.WriteString(fmt.Sprintf("0.0.0.0 %s%s", dominio, lineEnding))

		// Se já começa com "www.", adicionamos a versão sem; senão, a versão
		// com. Isso evita "www.www.facebook.com".
		if strings.HasPrefix(dominio, "www.") {
			secao.WriteString(fmt.Sprintf("0.0.0.0 %s%s", strings.TrimPrefix(dominio, "www."), lineEnding))
		} else {
			secao.WriteString(fmt.Sprintf("0.0.0.0 www.%s%s", dominio, lineEnding))
		}
	}

	secao.WriteString(endMarker + lineEnding)

	conteudoFinal := conteudoLimpo
	if conteudoFinal != "" && !strings.HasSuffix(conteudoFinal, "\n") {
		conteudoFinal += lineEnding
	}
	conteudoFinal += secao.String()

	if err := os.WriteFile(caminho, []byte(conteudoFinal), 0644); err != nil {
		return fmt.Errorf("failed to write the file %s: %w", caminho, err)
	}

	return nil
}

// removeHostsAt é a implementação testável de RemoveHosts.
func removeHostsAt(caminho string) error {
	conteudo, err := os.ReadFile(caminho)
	if err != nil {
		return fmt.Errorf("failed to read the file %s: %w", caminho, err)
	}

	conteudoLimpo := removerSecaoOpenTurkey(string(conteudo))

	if err := os.WriteFile(caminho, []byte(conteudoLimpo), 0644); err != nil {
		return fmt.Errorf("failed to write the file %s: %w", caminho, err)
	}

	return nil
}

// removerSecaoOpenTurkey remove tudo entre os marcadores (inclusive).
//
// O strings.TrimSpace na comparação dos marcadores é o que torna o código
// tolerante a CRLF: a linha lida ainda pode terminar com "\r", e o TrimSpace
// a descarta antes de comparar.
func removerSecaoOpenTurkey(conteudo string) string {
	linhas := strings.Split(conteudo, "\n")
	var resultado []string

	dentroSecao := false

	for _, linha := range linhas {
		if strings.TrimSpace(linha) == beginMarker {
			dentroSecao = true
			continue
		}

		if strings.TrimSpace(linha) == endMarker {
			dentroSecao = false
			continue
		}

		if !dentroSecao {
			resultado = append(resultado, linha)
		}
	}

	textoFinal := strings.Join(resultado, "\n")
	textoFinal = strings.TrimRight(textoFinal, "\r\n ")

	if textoFinal != "" {
		textoFinal += "\n"
	}

	return textoFinal
}

// extrairSecaoOpenTurkey retorna apenas o conteúdo entre os marcadores.
func extrairSecaoOpenTurkey(conteudo string) string {
	linhas := strings.Split(conteudo, "\n")
	var secao []string
	dentroSecao := false

	for _, linha := range linhas {
		if strings.TrimSpace(linha) == beginMarker {
			dentroSecao = true
			continue
		}
		if strings.TrimSpace(linha) == endMarker {
			break
		}
		if dentroSecao {
			secao = append(secao, linha)
		}
	}

	return strings.Join(secao, "\n")
}
