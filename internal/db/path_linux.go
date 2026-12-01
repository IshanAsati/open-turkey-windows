//go:build linux

// path_linux.go - localizacao do banco no Linux.
package db

// DefaultDBPath segue o Filesystem Hierarchy Standard: /var/lib e onde ficam os
// dados persistentes de aplicacoes. A pasta e criada pelo instalador como root,
// entao um usuario comum nao consegue adulterar o banco.
const DefaultDBPath = "/var/lib/open-turkey/open-turkey.db"
