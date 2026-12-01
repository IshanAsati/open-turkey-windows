package blocker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// escreverArquivo é um helper para montar o arquivo de hosts de teste.
func escreverArquivo(t *testing.T, caminho, conteudo string) {
	t.Helper()

	if err := os.WriteFile(caminho, []byte(conteudo), 0644); err != nil {
		t.Fatalf("failed to prepare the test file: %v", err)
	}
}

// lerArquivo devolve o conteúdo atual do arquivo.
func lerArquivo(t *testing.T, caminho string) string {
	t.Helper()

	conteudo, err := os.ReadFile(caminho)
	if err != nil {
		t.Fatalf("failed to read the test file: %v", err)
	}

	return string(conteudo)
}

// TestApplyHostsPreservaEntradasDoSistema garante que só mexemos na nossa seção.
//
// É a propriedade mais importante do módulo: se quebrar, o Open Turkey
// corromperia o arquivo de hosts de todos os usuários.
func TestApplyHostsPreservaEntradasDoSistema(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "hosts")

	original := "127.0.0.1 localhost\n::1 localhost\n10.0.0.5 servidor-interno\n"
	escreverArquivo(t, caminho, original)

	if err := applyHostsAt(caminho, []string{"facebook.com"}); err != nil {
		t.Fatalf("applyHostsAt retornou erro: %v", err)
	}

	resultado := lerArquivo(t, caminho)

	for _, linha := range []string{"127.0.0.1 localhost", "::1 localhost", "10.0.0.5 servidor-interno"} {
		if !strings.Contains(resultado, linha) {
			t.Errorf("entrada do sistema %q foi perdida. Conteúdo:\n%s", linha, resultado)
		}
	}

	if !strings.Contains(resultado, beginMarker) || !strings.Contains(resultado, endMarker) {
		t.Errorf("marcadores ausentes no resultado:\n%s", resultado)
	}
}

// TestApplyHostsAdicionaVersaoComESemWWW cobre a dupla entrada por domínio.
func TestApplyHostsAdicionaVersaoComESemWWW(t *testing.T) {
	casos := []struct {
		nome     string
		entrada  []string
		esperado []string
	}{
		{
			nome:     "dominio sem www ganha a versao com www",
			entrada:  []string{"facebook.com"},
			esperado: []string{"0.0.0.0 facebook.com", "0.0.0.0 www.facebook.com"},
		},
		{
			nome:     "dominio com www ganha a versao sem www",
			entrada:  []string{"www.facebook.com"},
			esperado: []string{"0.0.0.0 www.facebook.com", "0.0.0.0 facebook.com"},
		},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			caminho := filepath.Join(t.TempDir(), "hosts")
			escreverArquivo(t, caminho, "127.0.0.1 localhost\n")

			if err := applyHostsAt(caminho, c.entrada); err != nil {
				t.Fatalf("applyHostsAt retornou erro: %v", err)
			}

			resultado := lerArquivo(t, caminho)

			for _, linha := range c.esperado {
				if !strings.Contains(resultado, linha) {
					t.Errorf("linha %q ausente. Conteúdo:\n%s", linha, resultado)
				}
			}

			// Não deve haver "www.www."
			if strings.Contains(resultado, "www.www.") {
				t.Errorf("prefixo www duplicado. Conteúdo:\n%s", resultado)
			}
		})
	}
}

// TestApplyHostsSubstituiSecaoAnterior garante idempotência: aplicar duas vezes
// com listas diferentes não acumula lixo da primeira.
func TestApplyHostsSubstituiSecaoAnterior(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "hosts")
	escreverArquivo(t, caminho, "127.0.0.1 localhost\n")

	if err := applyHostsAt(caminho, []string{"facebook.com"}); err != nil {
		t.Fatalf("primeira aplicação falhou: %v", err)
	}

	if err := applyHostsAt(caminho, []string{"youtube.com"}); err != nil {
		t.Fatalf("segunda aplicação falhou: %v", err)
	}

	resultado := lerArquivo(t, caminho)

	if strings.Contains(resultado, "facebook.com") {
		t.Errorf("domínio da lista anterior sobreviveu:\n%s", resultado)
	}

	if !strings.Contains(resultado, "0.0.0.0 youtube.com") {
		t.Errorf("domínio novo ausente:\n%s", resultado)
	}

	if strings.Count(resultado, beginMarker) != 1 {
		t.Errorf("esperava exatamente uma seção, encontrei %d:\n%s",
			strings.Count(resultado, beginMarker), resultado)
	}
}

// TestRemoveHostsLimpaApenas Nossa Secao verifica o teardown.
func TestRemoveHostsLimpaApenasNossaSecao(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "hosts")
	escreverArquivo(t, caminho, "127.0.0.1 localhost\n")

	if err := applyHostsAt(caminho, []string{"facebook.com"}); err != nil {
		t.Fatalf("aplicação falhou: %v", err)
	}

	if err := removeHostsAt(caminho); err != nil {
		t.Fatalf("remoção falhou: %v", err)
	}

	resultado := lerArquivo(t, caminho)

	if strings.Contains(resultado, beginMarker) || strings.Contains(resultado, "facebook.com") {
		t.Errorf("seção do Open Turkey não foi removida:\n%s", resultado)
	}

	if !strings.Contains(resultado, "127.0.0.1 localhost") {
		t.Errorf("entrada do sistema foi removida junto:\n%s", resultado)
	}
}

// TestSecaoToleraCRLF é o caso do Windows.
//
// O arquivo de hosts do Windows usa CRLF. Como o código divide por "\n", cada
// linha chega com um "\r" sobrando. O strings.TrimSpace na comparação dos
// marcadores é o que garante que a remoção funcione nesse cenário — este teste
// trava essa garantia.
func TestSecaoToleraCRLF(t *testing.T) {
	conteudo := "# Copyright (c) 1993-2009 Microsoft Corp.\r\n" +
		"127.0.0.1 localhost\r\n" +
		beginMarker + "\r\n" +
		"0.0.0.0 facebook.com\r\n" +
		"0.0.0.0 www.facebook.com\r\n" +
		endMarker + "\r\n"

	resultado := removerSecaoOpenTurkey(conteudo)

	if strings.Contains(resultado, beginMarker) || strings.Contains(resultado, "facebook.com") {
		t.Errorf("seção CRLF não foi removida. Conteúdo:\n%q", resultado)
	}

	if !strings.Contains(resultado, "127.0.0.1 localhost") {
		t.Errorf("entrada do sistema foi removida junto. Conteúdo:\n%q", resultado)
	}
}

// TestIsHostsAppliedDetectaAdulteracao cobre a lógica de fiscalização do daemon.
//
// Estes são os casos que fazem o daemon reaplicar: arquivo ausente, marcadores
// removidos, domínio faltando. E o caso positivo, que evita reaplicar sem
// necessidade.
func TestIsHostsAppliedDetectaAdulteracao(t *testing.T) {
	domains := []string{"facebook.com"}

	t.Run("estado correto", func(t *testing.T) {
		caminho := filepath.Join(t.TempDir(), "hosts")
		escreverArquivo(t, caminho, "127.0.0.1 localhost\n")
		if err := applyHostsAt(caminho, domains); err != nil {
			t.Fatalf("aplicação falhou: %v", err)
		}

		if !isHostsAppliedAt(caminho, domains) {
			t.Error("esperava true para a seção recém-aplicada")
		}
	})

	t.Run("marcadores removidos", func(t *testing.T) {
		caminho := filepath.Join(t.TempDir(), "hosts")
		escreverArquivo(t, caminho, "127.0.0.1 localhost\n")

		if isHostsAppliedAt(caminho, domains) {
			t.Error("esperava false quando não há seção")
		}
	})

	t.Run("dominio removido manualmente", func(t *testing.T) {
		caminho := filepath.Join(t.TempDir(), "hosts")
		escreverArquivo(t, caminho, beginMarker+"\n0.0.0.0 facebook.com\n"+endMarker+"\n")

		// Falta a versão com www.
		if isHostsAppliedAt(caminho, domains) {
			t.Error("esperava false quando falta a entrada com www")
		}
	})

	t.Run("arquivo inexistente", func(t *testing.T) {
		caminho := filepath.Join(t.TempDir(), "nao-existe")
		if isHostsAppliedAt(caminho, domains) {
			t.Error("esperava false para arquivo inexistente")
		}
	})
}
