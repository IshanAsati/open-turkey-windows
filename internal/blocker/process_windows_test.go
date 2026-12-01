//go:build windows

// process_windows_test.go — testes da lógica perigosa do kill de processos.
//
// Nenhum destes testes encerra processos de verdade: testamos apenas as funções
// puras de normalização e a deny-list, que são exatamente o que separa um
// bloqueador funcional de uma máquina reiniciando em bugcheck.
package blocker

import "testing"

// TestNormalizarNomeProcesso garante que a comparação é insensível a caixa e ao
// sufixo ".exe".
//
// Isso importa porque o banco guarda o nome curto que o usuário digitou
// ("discord"), enquanto o Windows reporta a imagem como "Discord.exe". Sem essa
// normalização, nenhum bloqueio de app funcionaria.
func TestNormalizarNomeProcesso(t *testing.T) {
	casos := []struct {
		entrada  string
		esperado string
	}{
		{"discord", "discord"},
		{"Discord.exe", "discord"},
		{"DISCORD.EXE", "discord"},
		{"  firefox  ", "firefox"},
		{"firefox.exe", "firefox"},
		{"", ""},
		{"   ", ""},
		// Nome que só tem extensão vira vazio — não deve casar com nada.
		{".exe", ""},
	}

	for _, c := range casos {
		t.Run(c.entrada, func(t *testing.T) {
			if obtido := normalizarNomeProcesso(c.entrada); obtido != c.esperado {
				t.Errorf("normalizarNomeProcesso(%q) = %q; esperado %q",
					c.entrada, obtido, c.esperado)
			}
		})
	}
}

// TestProcessosCriticosNaoSaoAlvo é o teste de segurança mais importante do port.
//
// Se alguém adicionar "explorer" ao deny-list por engano, o Windows fica
// inutilizável. Se alguém REMOVER "lsass", um "block add-app lsass" trava a
// máquina. Este teste trava as duas pontas.
func TestProcessosCriticosNaoSaoAlvo(t *testing.T) {
	// Nomes que NUNCA podem ser encerrados, em qualquer versão do Windows.
	obrigatorios := []string{
		"system", "csrss", "wininit", "winlogon", "services",
		"lsass", "smss", "svchost", "explorer",
	}

	for _, nome := range obrigatorios {
		if !processosCriticos[nome] {
			t.Errorf("%q deveria estar na deny-list de processos críticos", nome)
		}
	}
}

// TestDenylistUsaNomesNormalizados confirma que as chaves do mapa já estão no
// formato que a comparação usa (minúsculas, sem ".exe").
//
// Se alguém escrever "CSRSS.exe" no mapa, a guarda nunca dispararia.
func TestDenylistUsaNomesNormalizados(t *testing.T) {
	for nome := range processosCriticos {
		if normalizado := normalizarNomeProcesso(nome); normalizado != nome {
			t.Errorf("chave %q da deny-list não está normalizada (viraria %q)",
				nome, normalizado)
		}
	}
}

// TestKillBlockedListaVaziaNaoFazNada verifica o caminho trivial.
func TestKillBlockedListaVaziaNaoFazNada(t *testing.T) {
	killed, err := KillBlocked(nil)
	if err != nil {
		t.Fatalf("esperava nenhum erro, obtive: %v", err)
	}
	if killed != 0 {
		t.Errorf("esperava 0 processos mortos, obtive %d", killed)
	}
}

// TestKillBlockedIgnoraDenylist garante que pedir o bloqueio de um processo
// crítico não faz nada — em vez de derrubar o sistema.
func TestKillBlockedIgnoraDenylist(t *testing.T) {
	// "lsass" e "csrss" estão sempre rodando, então este teste realmente
	// exercita a guarda. Se ela falhasse, o teste não terminaria.
	killed, err := KillBlocked([]string{"lsass", "csrss", "winlogon", "services"})
	if err != nil {
		t.Fatalf("esperava nenhum erro, obtive: %v", err)
	}
	if killed != 0 {
		t.Fatalf("ALERTA: %d processos críticos foram encerrados", killed)
	}
}
