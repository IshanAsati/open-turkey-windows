//go:build windows

// firewall_integration_test.go — exercita o caminho real do netsh, sem admin.
//
// A leitura de regras NÃO exige elevação (só add/delete exigem), então podemos
// testar a cadeia listarNomesDeRegras → extrairNomesDeRegras → contemTodos
// contra a máquina de verdade. É o teste que pega erros de formato que um mock
// nunca pegaria — como o exit code 1 do netsh quando não há regras.
package blocker

import "testing"

// TestListarNomesDeRegrasRealNaoFalhaSemPermissao garante que a leitura funciona
// numa sessão sem privilégios.
//
// Se este teste começar a falhar com acesso negado, significa que a verificação
// de adulteração do daemon depende de elevação — o que quebraria o `status`.
func TestListarNomesDeRegrasRealNaoFalhaSemPermissao(t *testing.T) {
	nomes, err := listarNomesDeRegras()
	if err != nil {
		t.Fatalf("esperava leitura sem erro sem privilégios, obtive: %v", err)
	}

	// Não sabemos se há regras instaladas nesta máquina, então só validamos que
	// todo nome retornado é realmente nosso.
	for _, nome := range nomes {
		if len(nome) < len(rulePrefix) || nome[:len(rulePrefix)] != rulePrefix {
			t.Errorf("nome fora do nosso prefixo: %q", nome)
		}
	}
}

// TestIsFirewallAppliedNaoReaplicaInfinitamente é o teste de regressão do bug
// mais provável do port.
//
// Se a verificação fosse de igualdade exata contra a resolução DNS atual (que
// pode mudar entre chamadas), o daemon reaplicaria o firewall a cada ciclo de
// 5s. Com a semântica de presença, uma chamada que acabou de ser respondida deve
// ser estável.
func TestIsFirewallAppliedNaoReaplicaInfinitamente(t *testing.T) {
	// Domínio que não resolve: o conjunto esperado é só o do DoH.
	// Chamamos duas vezes e o resultado deve ser consistente.
	primeiro := IsFirewallApplied([]string{"dominio-que-nao-existe.invalid"})
	segundo := IsFirewallApplied([]string{"dominio-que-nao-existe.invalid"})

	if primeiro != segundo {
		t.Errorf("verificação instável: %v e depois %v", primeiro, segundo)
	}
}
