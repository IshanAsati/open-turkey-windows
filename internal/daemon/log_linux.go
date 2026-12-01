//go:build linux

// log_linux.go — log de sinal recebido.
package daemon

import (
	"log"
	"os"
)

func logSignal(sig os.Signal) {
	log.Printf("daemon: sinal recebido (%v), encerrando graciosamente...", sig)
}
