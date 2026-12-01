//go:build windows

// firewall_windows_test.go — testes do parsing de saída do netsh.
//
// A saída do `netsh advfirewall` é LOCALIZADA: os rótulos mudam conforme o
// idioma do Windows ("Rule Name:" vs "Nome da Regra:"). Se a verificação
// dependesse desses rótulos, o daemon acharia que as regras sumiram a cada 5s em
// um Windows em português, e reaplicaria o firewall sem parar.
//
// Por isso a verificação procura apenas os NOSSOS nomes de regra, que são
// literais em qualquer idioma. Estes testes travam essa propriedade.
package blocker

import (
	"strings"
	"testing"
)

// TestExtrairNomesDeRegrasPortugues usa uma saída real de Windows em português.
func TestExtrairNomesDeRegrasPortugues(t *testing.T) {
	saida := `
Nome da Regra:                            Open-Turkey-a1b2c3d4
----------------------------------------------------------------------
Ativada:                              Sim
Direção:                              Saída
Perfis:                               Qualquer
Agrupamento:
IP Local:                             Qualquer
IP Remoto:                            142.250.80.46
Protocolo:                            Qualquer
Ação:                                 Bloquear

Nome da Regra:                            Open-Turkey-doh-9f8e7d6c
----------------------------------------------------------------------
Ação:                                 Bloquear

Nome da Regra:                            Cold Turkey Blocker
----------------------------------------------------------------------
Ação:                                 Permitir
`

	obtidos := extrairNomesDeRegras(saida)

	esperados := []string{"Open-Turkey-a1b2c3d4", "Open-Turkey-doh-9f8e7d6c"}

	if len(obtidos) != len(esperados) {
		t.Fatalf("esperava %d regras, obtive %d: %v", len(esperados), len(obtidos), obtidos)
	}

	for i, esperado := range esperados {
		if obtidos[i] != esperado {
			t.Errorf("posição %d: esperava %q, obtive %q", i, esperado, obtidos[i])
		}
	}

	// A regra de terceiros NÃO pode ser capturada — senão o teardown apagaria
	// regras de outros programas.
	for _, nome := range obtidos {
		if strings.Contains(nome, "Cold Turkey") {
			t.Errorf("regra de terceiros foi capturada: %q", nome)
		}
	}
}

// TestExtrairNomesDeRegrasIngles usa a saída em inglês, para provar que o
// parsing é independente do idioma.
func TestExtrairNomesDeRegrasIngles(t *testing.T) {
	saida := `
Rule Name:                            Open-Turkey-11223344
----------------------------------------------------------------------
Enabled:                              Yes
Direction:                            Out
Action:                               Block
`

	obtidos := extrairNomesDeRegras(saida)

	if len(obtidos) != 1 || obtidos[0] != "Open-Turkey-11223344" {
		t.Errorf("esperava [Open-Turkey-11223344], obtive %v", obtidos)
	}
}

// TestExtrairNomesDeRegrasSaidaVazia cobre o estado sem regras.
func TestExtrairNomesDeRegrasSaidaVazia(t *testing.T) {
	if obtidos := extrairNomesDeRegras(""); len(obtidos) != 0 {
		t.Errorf("esperava lista vazia, obtive %v", obtidos)
	}
}

// TestNomeRegraDeterministico garante que o mesmo IP sempre gera o mesmo nome.
//
// Isso é o que permite a verificação de adulteração funcionar: se o nome
// mudasse entre o apply e o check, o daemon reaplicaria eternamente.
func TestNomeRegraDeterministico(t *testing.T) {
	primeiro := nomeRegra("", "142.250.80.46")
	segundo := nomeRegra("", "142.250.80.46")

	if primeiro != segundo {
		t.Errorf("nome de regra não é determinístico: %q vs %q", primeiro, segundo)
	}

	if !strings.HasPrefix(primeiro, rulePrefix) {
		t.Errorf("nome %q não tem o prefixo %q", primeiro, rulePrefix)
	}
}

// TestNomeRegraDistingueIPv6 garante que IPv6 não quebra o formato do nome.
//
// IPv6 contém ":" e "%", que são problemáticos em nomes de regra do netsh. Por
// isso usamos hash — este teste confirma que o resultado é seguro de usar.
func TestNomeRegraDistingueIPv6(t *testing.T) {
	nome := nomeRegra("", "2606:4700:4700::1111")

	if strings.ContainsAny(nome, ":%") {
		t.Errorf("nome de regra contém caracteres problemáticos: %q", nome)
	}

	if nomeRegra("", "2606:4700:4700::1111") == nomeRegra("", "2606:4700:4700::1001") {
		t.Error("IPs IPv6 diferentes geraram o mesmo nome de regra")
	}
}

// TestNomeRegraSeparaDoH garante que a regra de DoH não colide com a regra
// genérica do mesmo IP (que pode estar bloqueado como domínio também).
func TestNomeRegraSeparaDoH(t *testing.T) {
	generica := nomeRegra("", "8.8.8.8")
	doh := nomeRegra("doh-", "8.8.8.8")

	if generica == doh {
		t.Error("regra de DoH colidiu com a regra genérica do mesmo IP")
	}
}

// TestContemTodos cobre a semântica de verificação do firewall.
//
// Este é o teste que protege contra o bug de reaplicação infinita: a verificação
// precisa tolerar regras EXTRAS (resíduo de um conjunto de IPs antigo) mas
// detectar regras FALTANDO (adulteração).
func TestContemTodos(t *testing.T) {
	casos := []struct {
		nome       string
		existentes []string
		esperados  []string
		quer       bool
	}{
		{
			nome:       "conjuntos iguais",
			existentes: []string{"a", "b"},
			esperados:  []string{"a", "b"},
			quer:       true,
		},
		{
			nome:       "regra extra nao invalida",
			existentes: []string{"a", "b", "c"},
			esperados:  []string{"a", "b"},
			quer:       true,
		},
		{
			nome:       "regra faltando invalida",
			existentes: []string{"a"},
			esperados:  []string{"a", "b"},
			quer:       false,
		},
		{
			nome:       "nenhuma regra existente",
			existentes: nil,
			esperados:  []string{"a"},
			quer:       false,
		},
		{
			nome:       "nada esperado sempre satisfeito",
			existentes: []string{"a"},
			esperados:  nil,
			quer:       true,
		},
		{
			nome:       "conjunto vazio e vazio",
			existentes: nil,
			esperados:  nil,
			quer:       true,
		},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if obtido := contemTodos(c.existentes, c.esperados); obtido != c.quer {
				t.Errorf("contemTodos(%v, %v) = %v; esperado %v",
					c.existentes, c.esperados, obtido, c.quer)
			}
		})
	}
}
