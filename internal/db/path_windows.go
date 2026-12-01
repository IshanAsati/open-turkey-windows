//go:build windows

// path_windows.go - localizacao do banco no Windows.
package db

import (
	"os"
	"path/filepath"
)

// DefaultDBPath fica em %ProgramData%\open-turkey - o equivalente Windows de
// /var/lib: dados de maquina, nao por usuario.
//
// A pasta e criada pelo instalador com ACL restrita (Administradores/SYSTEM
// escrevem, Usuarios so leem), reproduzindo a protecao que o root da no Linux.
// Sem isso, o usuario poderia editar o banco e desativar bloqueios.
var DefaultDBPath = filepath.Join(programData(), "open-turkey", "open-turkey.db")

// programData devolve %ProgramData% com um fallback para o caminho convencional.
func programData() string {
	if dir := os.Getenv("ProgramData"); dir != "" {
		return dir
	}
	return `C:\ProgramData`
}
