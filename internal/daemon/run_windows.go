//go:build windows

// run_windows.go — inicialização do daemon no Windows.
//
// DOIS MODOS DE EXECUÇÃO:
//
//  1. Como SERVIÇO (produção). O Gerenciador de Serviços (SCM) inicia o processo
//     e a comunicação é por eventos de controle, não por sinais. O service.Run
//     bloqueia até o serviço parar.
//
//  2. Como CONSOLE (debug). Se o processo não foi iniciado pelo SCM, service.Run
//     falha com ERROR_FAILED_SERVICE_CONTROLLER_CONNECT. Nesse caso caímos para
//     modo console, e Ctrl+C encerra — igual ao Linux. Isso permite rodar
//     `open-turkey daemon` direto no terminal para investigar problemas.
//
// LOG: um serviço não tem console, então stderr é descartado. Redirecionamos o
// log para o Event Log do Windows. Se a fonte não estiver registrada (execução
// sem instalador), mantemos stderr para não perder as mensagens.
package daemon

import (
	"log"
	"os"
	"os/signal"

	"github.com/brunodcdo/open-turkey/internal/db"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
)

// serviceName precisa bater exatamente com o nome criado pelo sc.exe no
// install.ps1.
const serviceName = "OpenTurkey"

// Run inicia o daemon como serviço Windows, com fallback para modo console.
func Run() error {
	database, err := db.OpenDB(db.DefaultDBPath)
	if err != nil {
		return err
	}
	defer database.Close()

	// service.IsWindowsService informa se fomos iniciados pelo SCM.
	isService, err := svc.IsWindowsService()
	if err != nil {
		return err
	}

	if isService {
		return runAsService(database)
	}

	return runAsConsole(database)
}

// runAsService registra o handler e entrega o controle ao SCM.
func runAsService(database *db.DB) error {
	// Um serviço não tem stdout/stderr útil: manda o log para o Event Log.
	evento, err := eventlog.Open(serviceName)
	if err == nil {
		defer evento.Close()
		log.SetOutput(&eventLogWriter{evento: evento})
	}

	return svc.Run(serviceName, &handler{database: database})
}

// handler implementa svc.Handler: traduz eventos do SCM em controle do loop.
type handler struct {
	database *db.DB
}

// Execute roda o loop e traduz SERVICE_CONTROL_STOP em encerramento limpo.
//
// O contrato do pacote svc: Execute deve rodar enquanto o serviço estiver ativo e
// retornar quando ele parar. Mudanças de estado são reportadas por Change.
func (h *handler) Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const aceitos = svc.AcceptStop | svc.AcceptShutdown

	changes <- svc.Status{State: svc.StartPending}

	stop := make(chan struct{})

	// O loop roda em goroutine para que esta função possa responder ao SCM.
	go func() {
		runLoop(h.database, stop)
		// Sinaliza ao SCM que o loop terminou por conta própria.
		changes <- svc.Status{State: svc.StopPending}
	}()

	changes <- svc.Status{State: svc.Running, Accepts: aceitos}

	for {
		select {
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				// O SCM pergunta "qual é o seu estado?"; respondemos com o atual.
				changes <- c.CurrentStatus

			case svc.Stop, svc.Shutdown:
				log.Printf("daemon: serviço recebeu parada do SCM, encerrando...")
				changes <- svc.Status{State: svc.StopPending}
				close(stop)
				// Retorna o código de erro 0 = parada normal.
				return false, 0
			}
		}
	}
}

// runAsConsole roda o daemon no terminal, com Ctrl+C para parar.
func runAsConsole(database *db.DB) error {
	log.Println("daemon: modo console (não iniciado pelo Gerenciador de Serviços)")

	stop := make(chan struct{})

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt)

	go func() {
		<-sigChan
		close(stop)
	}()

	runLoop(database, stop)
	return nil
}

// eventLogWriter adapta o eventlog para a interface io.Writer usada por log.SetOutput.
type eventLogWriter struct {
	evento *eventlog.Log
}

// Write envia a mensagem ao Event Log como evento informativo.
//
// Sempre retorna len(p), nil: falha de log não pode derrubar o daemon — o
// bloqueio é mais importante que a telemetria.
func (w *eventLogWriter) Write(p []byte) (int, error) {
	_ = w.evento.Info(1, string(p))
	return len(p), nil
}
