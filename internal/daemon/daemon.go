// Package daemon implementa o loop principal do serviço em segundo plano.
//
// O daemon tem uma responsabilidade simples e crucial: garantir que todas as
// camadas de bloqueio estejam sempre aplicadas.
//
// A cada 5 segundos ele verifica se alguém (ou algum programa) removeu ou alterou
// as regras — editando o arquivo de hosts, limpando o firewall ou apagando as
// políticas de navegador. Se detectar alteração, reaplica.
//
// Também mata processos de apps bloqueados a cada ciclo, impedindo que o usuário
// simplesmente reabra o app enquanto o bloqueio está ativo.
//
// O loop é comum aos dois sistemas. O que muda é como o serviço é iniciado e
// encerrado: systemd/SIGTERM no Linux (run_linux.go) e SCM no Windows
// (run_windows.go).
package daemon

import (
	"log"
	"time"

	"github.com/brunodcdo/open-turkey/internal/blocker"
	"github.com/brunodcdo/open-turkey/internal/db"
)

// runLoop é o coração do daemon, independente de plataforma.
//
// Executa um ciclo imediatamente ao iniciar (para o bloqueio valer na hora) e
// depois a cada 5 segundos, até o canal stop ser fechado.
func runLoop(database *db.DB, stop <-chan struct{}) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	log.Println("daemon: iniciando loop de fiscalização do Open Turkey")

	// Ciclo inicial imediato: ao subir o serviço, as regras já são aplicadas
	// sem esperar os primeiros 5 segundos.
	if err := enforce(database); err != nil {
		log.Printf("daemon: erro no ciclo inicial de fiscalização: %v", err)
	}

	for {
		select {
		case <-ticker.C:
			if err := enforce(database); err != nil {
				log.Printf("daemon: erro no ciclo de fiscalização: %v", err)
			}

		case <-stop:
			log.Println("daemon: encerrando graciosamente...")
			return
		}
	}
}

// enforce executa um único ciclo de fiscalização.
//
// Verifica cada camada e reaplica apenas o que estiver divergente. Se uma camada
// falhar, as outras ainda são verificadas: um erro no firewall não deve impedir o
// bloqueio pelo arquivo de hosts, por exemplo.
func enforce(database *db.DB) error {
	activeBlocks, err := database.GetActiveBlocks()
	if err != nil {
		return err
	}

	// Unifica domínios e apps de todos os blocos ativos.
	//
	// The union matters: with two active blocks, the layers must carry the domains
	// of both. Deactivating one block re-runs this with the remaining list, so the
	// other block keeps working.
	domains, apps := activeContent(activeBlocks)

	// Sem blocos ativos, garantimos estado limpo. Isso evita regras órfãs
	// penduradas após o término de um bloqueio.
	if len(activeBlocks) == 0 {
		// Erros são ignorados de propósito: o objetivo é convergir para o estado
		// limpo, e uma camada já limpa retorna erro por "não existir".
		blocker.RemoveHosts()
		blocker.RemoveFirewall()
		blocker.RemoveBrowserPolicies()
		return nil
	}

	// Each layer below is checked and repaired independently, never short-circuited:
	// a failure in the firewall must not leave the hosts layer broken, because the
	// hosts layer is the one that affects every program on the machine.
	//
	// Note on an active block with neither sites nor apps: every Is*Applied check
	// treats an empty expected set as "already applied" (nothing to enforce), so this
	// loop does not churn in that state. The layers are only rewritten when the
	// expected content actually differs from what is on disk.

	// --- Camada 1: arquivo de hosts ---
	if !blocker.IsHostsApplied(domains) {
		log.Println("daemon: hosts file is out of date, reapplying the block")
		if err := blocker.ApplyHosts(domains); err != nil {
			log.Printf("daemon: failed to apply the hosts layer: %v", err)
		}
	}

	// --- Camada 2: firewall ---
	if !blocker.IsFirewallApplied(domains) {
		log.Println("daemon: firewall rules are missing, reapplying them")
		if err := blocker.ApplyFirewall(domains); err != nil {
			log.Printf("daemon: failed to apply the firewall layer: %v", err)
		}
	}

	// --- Camada 3: políticas de navegador ---
	if !blocker.IsBrowserPoliciesApplied(domains) {
		log.Println("daemon: browser policies are out of date, reapplying them")
		if err := blocker.ApplyBrowserPolicies(domains); err != nil {
			log.Printf("daemon: failed to apply the browser policy layer: %v", err)
		}
	}

	// --- Camada 4: encerrar processos bloqueados ---
	if len(apps) > 0 {
		killed, err := blocker.KillBlocked(apps)
		if err != nil {
			log.Printf("daemon: failed to terminate blocked processes: %v", err)
		}
		if killed > 0 {
			log.Printf("daemon: terminated %d blocked process(es)", killed)
		}
	}

	return nil
}

// activeContent returns the union of the sites and apps of every active block.
//
// This is the "several blocks can be active at once" rule, expressed as a pure
// function so it can be unit tested without touching the system: turning on a
// second block must EXTEND what is enforced, never replace it, and turning one off
// must leave the others enforced.
//
// Duplicates are harmless downstream (the hosts writer and the policy generators
// deduplicate), so this stays a plain concatenation rather than a set.
func activeContent(blocks []db.ActiveBlockDetail) (domains, apps []string) {
	for _, block := range blocks {
		domains = append(domains, block.Sites...)
		apps = append(apps, block.Apps...)
	}
	return domains, apps
}
