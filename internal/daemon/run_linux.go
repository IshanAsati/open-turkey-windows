//go:build linux

// run_linux.go — inicialização do daemon no Linux (systemd).
package daemon

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/brunodcdo/open-turkey/internal/db"
)

// Run abre o banco e roda o loop até receber SIGTERM ou SIGINT.
//
// SIGTERM é o sinal que o systemd envia ao parar o serviço; SIGINT é o Ctrl+C
// de uma execução manual para debug.
func Run() error {
	database, err := db.OpenDB(db.DefaultDBPath)
	if err != nil {
		return err
	}
	defer database.Close()

	stop := make(chan struct{})

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGTERM, syscall.SIGINT)

	go func() {
		sig := <-sigChan
		logSignal(sig)
		close(stop)
	}()

	runLoop(database, stop)
	return nil
}
