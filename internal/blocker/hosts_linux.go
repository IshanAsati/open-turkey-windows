//go:build linux

// hosts_linux.go - detalhes do arquivo de hosts no Linux.
package blocker

// hostsPath e o arquivo de hosts do Linux, lido pelo sistema antes de qualquer
// consulta DNS.
const hostsPath = "/etc/hosts"

// lineEnding e a quebra de linha usada no arquivo.
const lineEnding = "\n"

// flushDNSCache is a no-op on Linux: glibc and the resolvers do not keep a
// cache de DNS no nivel do sistema que precise ser invalidado para que o
// arquivo de hosts passe a valer.
func flushDNSCache() error {
	return nil
}
