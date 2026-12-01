//go:build windows

// hosts_windows.go - detalhes do arquivo de hosts no Windows.
package blocker

import (
	"os"
	"os/exec"
	"path/filepath"
)

// hostsPath e o arquivo de hosts do Windows.
//
// It is the exact equivalent of /etc/hosts: Windows reads this file before
// DNS. A pasta e protegida por ACL (so Administradores/SYSTEM escrevem), o que
// substitui a protecao de permissoes POSIX do Linux.
var hostsPath = func() string {
	if raiz := os.Getenv("SystemRoot"); raiz != "" {
		return filepath.Join(raiz, "System32", "drivers", "etc", "hosts")
	}
	// Fallback para o caso raro de SystemRoot nao estar definido.
	return `C:\Windows\System32\drivers\etc\hosts`
}()

// lineEnding e a quebra de linha convencional do arquivo de hosts no Windows.
const lineEnding = "\r\n"

// flushDNSCache descarrega o cache do resolvedor DNS do Windows.
//
// Sem isso, um dominio ja consultado continuaria resolvendo para o IP real mesmo
// depois de entrar na nossa secao do arquivo de hosts, e o bloqueio so valeria
// apos o TTL do cache expirar. O Linux nao tem esse problema no mesmo grau.
func flushDNSCache() error {
	return exec.Command("ipconfig", "/flushdns").Run()
}
