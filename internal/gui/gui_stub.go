// gui_stub.go — versão da GUI para plataformas que não são Windows.
//
// A interface gráfica usa controles nativos do Windows (biblioteca walk), que
// não existem no Linux. Este arquivo mantém o pacote compilável em qualquer SO,
// então `go build ./...` funciona sem tags especiais.
//
// No Linux a GUI não faz sentido: o app é usado via CLI + systemd, e a
// distribuição típica é uma máquina sem sessão gráfica.
//
//go:build !windows

package gui

import "errors"

// ErrUnsupported é retornado em plataformas sem GUI.
var ErrUnsupported = errors.New("a interface gráfica está disponível apenas no Windows; use a CLI")

// Run sempre retorna ErrUnsupported fora do Windows.
func Run() error {
	return ErrUnsupported
}
