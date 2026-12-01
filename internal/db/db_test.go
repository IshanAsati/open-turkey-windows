// Package db — tests for the block lifecycle.
//
// They use a temporary SQLite file, so they run on any OS and need no root. They
// cover exactly what the port must not break: the schema, activation, and the
// queries that feed the blocking layers — plus the LOCK INVARIANTS, which are the
// core product promise: a locked active block cannot be edited, cannot be emptied
// into a deactivation, and cannot be removed.
package db

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/brunodcdo/open-turkey/internal/lock"
)

// abrirTemporario cria um banco isolado em t.TempDir().
func abrirTemporario(t *testing.T) *DB {
	t.Helper()

	caminho := filepath.Join(t.TempDir(), "teste.db")

	database, err := OpenDB(caminho)
	if err != nil {
		t.Fatalf("erro ao abrir o banco de teste: %v", err)
	}

	t.Cleanup(func() { database.Close() })

	return database
}

// TestCicloDeVidaDoBloco percorre o fluxo completo usado pelo CLI.
func TestCicloDeVidaDoBloco(t *testing.T) {
	database := abrirTemporario(t)

	if err := database.CreateBlock("redes-sociais"); err != nil {
		t.Fatalf("erro ao criar o bloco: %v", err)
	}

	if err := database.AddSites("redes-sociais", []string{"facebook.com", "instagram.com"}); err != nil {
		t.Fatalf("erro ao adicionar sites: %v", err)
	}

	if err := database.AddApps("redes-sociais", []string{"discord"}); err != nil {
		t.Fatalf("erro ao adicionar apps: %v", err)
	}

	detalhe, err := database.GetBlock("redes-sociais")
	if err != nil {
		t.Fatalf("erro ao buscar o bloco: %v", err)
	}

	if len(detalhe.Sites) != 2 {
		t.Errorf("esperava 2 sites, obtive %d: %v", len(detalhe.Sites), detalhe.Sites)
	}
	if len(detalhe.Apps) != 1 {
		t.Errorf("esperava 1 app, obtive %d: %v", len(detalhe.Apps), detalhe.Apps)
	}
	if detalhe.Active {
		t.Error("o bloco não deveria estar ativo ainda")
	}

	// Ativação é o que o daemon usa para decidir o que bloquear.
	if err := database.ActivateBlock("redes-sociais", true, 300); err != nil {
		t.Fatalf("erro ao ativar o bloco: %v", err)
	}

	ativo, err := database.IsBlockActive("redes-sociais")
	if err != nil {
		t.Fatalf("erro ao verificar atividade: %v", err)
	}
	if !ativo {
		t.Error("o bloco deveria estar ativo")
	}

	travado, err := database.IsBlockLocked("redes-sociais")
	if err != nil {
		t.Fatalf("erro ao verificar trava: %v", err)
	}
	if !travado {
		t.Error("o bloco deveria estar travado")
	}

	// As consultas "achatadas" alimentam as camadas de bloqueio.
	dominios, err := database.GetAllBlockedDomains()
	if err != nil {
		t.Fatalf("erro ao buscar domínios: %v", err)
	}
	if len(dominios) != 2 {
		t.Errorf("esperava 2 domínios bloqueados, obtive %d: %v", len(dominios), dominios)
	}

	apps, err := database.GetAllBlockedApps()
	if err != nil {
		t.Fatalf("erro ao buscar apps: %v", err)
	}
	if len(apps) != 1 || apps[0] != "discord" {
		t.Errorf("esperava [discord], obtive %v", apps)
	}

	// Remoção bloqueada enquanto ativo.
	if err := database.RemoveBlock("redes-sociais"); err == nil {
		t.Error("esperava erro ao remover um bloco ativo")
	}

	if err := database.DeactivateBlock("redes-sociais"); err != nil {
		t.Fatalf("erro ao desativar: %v", err)
	}

	if err := database.RemoveBlock("redes-sociais"); err != nil {
		t.Fatalf("erro ao remover o bloco inativo: %v", err)
	}
}

// TestCascadeRemoveSitesEApps garante que ON DELETE CASCADE funciona.
// Isso depende do PRAGMA foreign_keys = ON em OpenDB. Se ele deixar de ser
// aplicado, o banco acumula linhas órfãs de sites/apps de blocos removidos — e
// o daemon passaria a bloquear domínios que o usuário já tinha apagado.
func TestCascadeRemoveSitesEApps(t *testing.T) {
	database := abrirTemporario(t)

	if err := database.CreateBlock("jogos"); err != nil {
		t.Fatalf("erro ao criar o bloco: %v", err)
	}
	if err := database.AddSites("jogos", []string{"steam.com"}); err != nil {
		t.Fatalf("erro ao adicionar site: %v", err)
	}
	if err := database.AddApps("jogos", []string{"steam"}); err != nil {
		t.Fatalf("erro ao adicionar app: %v", err)
	}

	if err := database.RemoveBlock("jogos"); err != nil {
		t.Fatalf("erro ao remover o bloco: %v", err)
	}

	var sites int
	if err := database.conn.QueryRow("SELECT COUNT(*) FROM sites").Scan(&sites); err != nil {
		t.Fatalf("erro ao contar sites: %v", err)
	}
	if sites != 0 {
		t.Errorf("esperava 0 sites órfãos, obtive %d", sites)
	}

	var apps int
	if err := database.conn.QueryRow("SELECT COUNT(*) FROM apps").Scan(&apps); err != nil {
		t.Fatalf("erro ao contar apps: %v", err)
	}
	if apps != 0 {
		t.Errorf("esperava 0 apps órfãos, obtive %d", apps)
	}
}

// TestDefaultDBPathPorSO confirma que o caminho do banco é coerente com a
// plataforma — é o que garante que o pacote instalado grava em /var/lib no Linux
// e em ProgramData no Windows.
func TestDefaultDBPathPorSO(t *testing.T) {
	if DefaultDBPath == "" {
		t.Fatal("DefaultDBPath está vazio")
	}

	if !filepath.IsAbs(DefaultDBPath) {
		t.Errorf("DefaultDBPath deveria ser absoluto, obtive %q", DefaultDBPath)
	}

	if filepath.Base(DefaultDBPath) != "open-turkey.db" {
		t.Errorf("nome do arquivo inesperado em %q", DefaultDBPath)
	}
}

// --------------------------------------------------------------------------
// Lock invariants
//
// These are the tests that matter for the product promise. Before the guard was
// added, every one of these cases succeeded — which meant a locked block could be
// edited down to nothing and deactivated without ever completing the typing
// challenge. That is a complete bypass of the lock, so each case is locked down
// here.
// --------------------------------------------------------------------------

// prepararBloco creates a block with one site, in the requested state.
//
// state is one of: "inactive", "active-unlocked", "active-locked".
func prepararBloco(t *testing.T, database *DB, name, state string) {
	t.Helper()

	if err := database.CreateBlock(name); err != nil {
		t.Fatalf("failed to create block %q: %v", name, err)
	}
	if err := database.AddSites(name, []string{"example.com"}); err != nil {
		t.Fatalf("failed to add the initial site: %v", err)
	}

	if state == "inactive" {
		return
	}

	locked := state == "active-locked"
	if err := database.ActivateBlock(name, locked, 300); err != nil {
		t.Fatalf("failed to activate block %q: %v", name, err)
	}
}

// prepararBlocoComApp is prepararBloco plus a seeded app, added BEFORE activation
// (a locked block refuses new apps, which is the guard working). Needed by the
// RemoveApps case, which must have an app to remove.
func prepararBlocoComApp(t *testing.T, database *DB, name, state string) {
	t.Helper()

	if err := database.CreateBlock(name); err != nil {
		t.Fatalf("failed to create block %q: %v", name, err)
	}
	if err := database.AddSites(name, []string{"example.com"}); err != nil {
		t.Fatalf("failed to add the initial site: %v", err)
	}
	if err := database.AddApps(name, []string{"discord"}); err != nil {
		t.Fatalf("failed to add the initial app: %v", err)
	}

	if state == "inactive" {
		return
	}

	locked := state == "active-locked"
	if err := database.ActivateBlock(name, locked, 300); err != nil {
		t.Fatalf("failed to activate block %q: %v", name, err)
	}
}

// TestLockedBlockRejectsListEdits is the table-driven core of the lock invariant.
//
// It runs the same four mutating operations against a locked active block, an
// unlocked active block and an inactive block, and asserts that only the locked
// case is refused. The unlocked and inactive cases must keep working — that is the
// "we did not break normal editing" half of the guarantee.
func TestLockedBlockRejectsListEdits(t *testing.T) {
	type operacao struct {
		nome  string
		chave []string // input that must be accepted on an editable block
		run   func(database *DB, blockName string, input []string) error
	}

	operacoes := []operacao{
		{
			nome:  "AddSites",
			chave: []string{"outro.com"},
			run:   func(database *DB, name string, in []string) error { return database.AddSites(name, in) },
		},
		{
			nome:  "AddApps",
			chave: []string{"discord"},
			run:   func(database *DB, name string, in []string) error { return database.AddApps(name, in) },
		},
		{
			nome:  "RemoveSites",
			chave: []string{"example.com"},
			run:   func(database *DB, name string, in []string) error { return database.RemoveSites(name, in) },
		},
		{
			nome:  "RemoveApps",
			chave: []string{"discord"},
			run:   func(database *DB, name string, in []string) error { return database.RemoveApps(name, in) },
		},
	}

	casos := []struct {
		estado       string
		querBloquear bool
	}{
		{estado: "active-locked", querBloquear: true},
		{estado: "active-unlocked", querBloquear: false},
		{estado: "inactive", querBloquear: false},
	}

	for _, c := range casos {
		for _, op := range operacoes {
			t.Run(c.estado+"/"+op.nome, func(t *testing.T) {
				database := abrirTemporario(t)
				const bloco = "teste"

				// RemoveApps needs an app that already exists. It has to be seeded
				// BEFORE activation, because adding an app to a locked block is itself
				// refused — which is the guard doing its job.
				if op.nome == "RemoveApps" {
					prepararBlocoComApp(t, database, bloco, c.estado)
				} else {
					prepararBloco(t, database, bloco, c.estado)
				}

				err := op.run(database, bloco, op.chave)

				if c.querBloquear {
					if err == nil {
						t.Fatalf("a locked active block accepted %s — this is a lock bypass", op.nome)
					}
					if !errors.Is(err, ErrBlockLocked) {
						t.Errorf("%s was refused but the error is not ErrBlockLocked: %v", op.nome, err)
					}

					// The refusal must not have mutated anything.
					detalhe, err := database.GetBlock(bloco)
					if err != nil {
						t.Fatalf("failed to read the block back: %v", err)
					}
					if len(detalhe.Sites) != 1 || detalhe.Sites[0] != "example.com" {
						t.Errorf("sites changed after a refused %s: %v", op.nome, detalhe.Sites)
					}
					if op.nome == "RemoveApps" {
						if len(detalhe.Apps) != 1 || detalhe.Apps[0] != "discord" {
							t.Errorf("apps changed after a refused %s: %v", op.nome, detalhe.Apps)
						}
					} else if len(detalhe.Apps) != 0 {
						t.Errorf("apps changed after a refused %s: %v", op.nome, detalhe.Apps)
					}

					if !detalhe.Active {
						t.Errorf("the locked block was deactivated by a refused %s", op.nome)
					}
					return
				}

				if err != nil {
					t.Fatalf("%s failed on an editable block (%s): %v", op.nome, c.estado, err)
				}
			})
		}
	}
}

// TestLockedBlockRejectsBlockRemoval covers the delete path, which would otherwise
// cascade the active_blocks row away and silently unblock the user.
func TestLockedBlockRejectsBlockRemoval(t *testing.T) {
	casos := []struct {
		estado       string
		querBloquear bool
	}{
		{estado: "active-locked", querBloquear: true},
		{estado: "active-unlocked", querBloquear: true}, // active blocks are never removable
		{estado: "inactive", querBloquear: false},
	}

	for _, c := range casos {
		t.Run(c.estado, func(t *testing.T) {
			database := abrirTemporario(t)
			const bloco = "teste"

			prepararBloco(t, database, bloco, c.estado)

			err := database.RemoveBlock(bloco)

			if c.querBloquear {
				if err == nil {
					t.Fatalf("RemoveBlock accepted an active block (%s)", c.estado)
				}
				if c.estado == "active-locked" && !errors.Is(err, ErrBlockLocked) {
					t.Errorf("a locked block should report ErrBlockLocked, got: %v", err)
				}

				// The block must still exist and still be active.
				detalhe, err := database.GetBlock(bloco)
				if err != nil {
					t.Fatalf("the block disappeared after a refused removal: %v", err)
				}
				if !detalhe.Active {
					t.Error("the block was deactivated by a refused removal")
				}
				return
			}

			if err != nil {
				t.Fatalf("failed to remove an inactive block: %v", err)
			}
			if _, err := database.GetBlock(bloco); err == nil {
				t.Error("the inactive block still exists after removal")
			}
		})
	}
}

// TestEmptyingALockedBlockDoesNotDeactivateIt is the specific exploit from the
// original report, at the data layer.
//
// The CLI deactivates an active-but-empty block as a tidy-up. If that path runs on
// a locked block, emptying the block becomes a free unlock: the user strips every
// site and the layers come down without the typing challenge. Both halves are
// asserted here — the removal is refused AND the "deactivate if empty" helper
// refuses too.
func TestEmptyingALockedBlockDoesNotDeactivateIt(t *testing.T) {
	database := abrirTemporario(t)
	const bloco = "teste"

	prepararBloco(t, database, bloco, "active-locked")

	// Step 1: the removal itself is refused.
	if err := database.RemoveSites(bloco, []string{"example.com"}); err == nil {
		t.Fatal("removing the last site of a locked block succeeded — lock bypass")
	}

	// Step 2: even if the block were somehow empty, the tidy-up deactivation must
	// refuse while it is locked.
	deactivated, err := database.DeactivateBlockIfEmpty(bloco)
	if err == nil && deactivated {
		t.Fatal("DeactivateBlockIfEmpty deactivated a locked block — lock bypass")
	}

	ativo, err := database.IsBlockActive(bloco)
	if err != nil {
		t.Fatalf("failed to check the active state: %v", err)
	}
	if !ativo {
		t.Fatal("the locked block is no longer active after an attempted emptying")
	}

	// The block must still be blocking its original domain.
	dominios, err := database.GetAllBlockedDomains()
	if err != nil {
		t.Fatalf("failed to read the blocked domains: %v", err)
	}
	if len(dominios) != 1 || dominios[0] != "example.com" {
		t.Errorf("expected the original domain to still be blocked, got %v", dominios)
	}
}

// TestEmptyingAnUnlockedBlockStillDeactivatesIt preserves the existing tidy-up
// behaviour: an active block with no content left is deactivated so the layers can
// be removed. This is the "we did not break normal editing" counterpart to the test
// above.
func TestEmptyingAnUnlockedBlockStillDeactivatesIt(t *testing.T) {
	for _, estado := range []string{"active-unlocked", "inactive"} {
		t.Run(estado, func(t *testing.T) {
			database := abrirTemporario(t)
			const bloco = "teste"

			prepararBloco(t, database, bloco, estado)

			if err := database.RemoveSites(bloco, []string{"example.com"}); err != nil {
				t.Fatalf("removing the last site of an editable block failed: %v", err)
			}

			deactivated, err := database.DeactivateBlockIfEmpty(bloco)
			if err != nil {
				t.Fatalf("DeactivateBlockIfEmpty failed: %v", err)
			}

			if estado == "active-unlocked" {
				if !deactivated {
					t.Error("an emptied active block should have been deactivated")
				}
				ativo, err := database.IsBlockActive(bloco)
				if err != nil {
					t.Fatalf("failed to check the active state: %v", err)
				}
				if ativo {
					t.Error("the emptied block is still active")
				}
				return
			}

			// A block that is not active has nothing to deactivate.
			if deactivated {
				t.Error("an inactive block cannot be deactivated")
			}
		})
	}
}

// TestDeactivateBlockIfEmptyKeepsNonEmptyBlocks makes sure the helper does not
// deactivate a block that still has content.
func TestDeactivateBlockIfEmptyKeepsNonEmptyBlocks(t *testing.T) {
	database := abrirTemporario(t)
	const bloco = "teste"

	prepararBloco(t, database, bloco, "active-unlocked")
	if err := database.AddSites(bloco, []string{"outro.com"}); err != nil {
		t.Fatalf("failed to add a second site: %v", err)
	}

	deactivated, err := database.DeactivateBlockIfEmpty(bloco)
	if err != nil {
		t.Fatalf("DeactivateBlockIfEmpty failed: %v", err)
	}
	if deactivated {
		t.Error("a non-empty block must not be deactivated")
	}
}

// TestCascadeStillWorksAfterUnlock confirms the cascade delete survives the new
// guards: once the lock is satisfied the block is removable and leaves nothing
// behind. This is the path "unlock, then remove" that the CLI documents.
func TestCascadeStillWorksAfterUnlock(t *testing.T) {
	database := abrirTemporario(t)
	const bloco = "teste"

	prepararBloco(t, database, bloco, "active-locked")
	if err := database.AddApps(bloco, []string{"discord"}); err != nil {
		// Adding while locked is refused; that is the guard working. Seed the app by
		// unlocking first, which is exactly what a real user must do.
		if !errors.Is(err, ErrBlockLocked) {
			t.Fatalf("unexpected error adding an app to a locked block: %v", err)
		}
		if err := database.DeactivateBlock(bloco); err != nil {
			t.Fatalf("failed to deactivate: %v", err)
		}
		if err := database.AddApps(bloco, []string{"discord"}); err != nil {
			t.Fatalf("failed to add the app after unlocking: %v", err)
		}
		if err := database.ActivateBlock(bloco, true, 300); err != nil {
			t.Fatalf("failed to re-activate: %v", err)
		}
	}

	// Still locked: removal is refused.
	if err := database.RemoveBlock(bloco); err == nil {
		t.Fatal("a locked block was removed")
	}

	// Satisfy the lock (this is what unlock does after the challenge), then remove.
	if err := database.DeactivateBlock(bloco); err != nil {
		t.Fatalf("failed to deactivate after the challenge: %v", err)
	}
	if err := database.RemoveBlock(bloco); err != nil {
		t.Fatalf("failed to remove the unlocked block: %v", err)
	}

	var sites, apps int
	if err := database.conn.QueryRow("SELECT COUNT(*) FROM sites").Scan(&sites); err != nil {
		t.Fatalf("failed to count sites: %v", err)
	}
	if err := database.conn.QueryRow("SELECT COUNT(*) FROM apps").Scan(&apps); err != nil {
		t.Fatalf("failed to count apps: %v", err)
	}
	if sites != 0 || apps != 0 {
		t.Errorf("orphan rows survived the cascade: %d sites, %d apps", sites, apps)
	}

	var active int
	if err := database.conn.QueryRow("SELECT COUNT(*) FROM active_blocks").Scan(&active); err != nil {
		t.Fatalf("failed to count active rows: %v", err)
	}
	if active != 0 {
		t.Errorf("orphan active_blocks rows survived the cascade: %d", active)
	}
}

// TestActivateBlockEnforcesMinimumChallenge guards the other half of "the lock must
// be real": a locked block activated with --lock-chars 0 (or a tiny value) would
// have an empty challenge, and an empty expected string matches an empty line, so
// pressing Enter would unlock it.
func TestActivateBlockEnforcesMinimumChallenge(t *testing.T) {
	casos := []struct {
		nome      string
		locked    bool
		pedido    int
		querChars int
	}{
		{nome: "no lock ignores the length", locked: false, pedido: 300, querChars: 0},
		{nome: "zero is raised to the floor", locked: true, pedido: 0, querChars: lock.MinLockChars},
		{nome: "negative is raised to the floor", locked: true, pedido: -50, querChars: lock.MinLockChars},
		{nome: "below the floor is raised", locked: true, pedido: lock.MinLockChars - 1, querChars: lock.MinLockChars},
		{nome: "at the floor is kept", locked: true, pedido: lock.MinLockChars, querChars: lock.MinLockChars},
		{nome: "above the floor is kept", locked: true, pedido: 500, querChars: 500},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			database := abrirTemporario(t)
			const bloco = "teste"

			prepararBloco(t, database, bloco, "inactive")
			if err := database.ActivateBlock(bloco, c.locked, c.pedido); err != nil {
				t.Fatalf("failed to activate: %v", err)
			}

			detalhe, err := database.GetBlock(bloco)
			if err != nil {
				t.Fatalf("failed to read the block: %v", err)
			}

			if detalhe.LockChars != c.querChars {
				t.Errorf("lock chars = %d, wanted %d", detalhe.LockChars, c.querChars)
			}
			if detalhe.Locked != c.locked {
				t.Errorf("locked = %v, wanted %v", detalhe.Locked, c.locked)
			}
		})
	}
}

// TestUpdateSiteDomainRespectsTheLock covers the rewrite path used by
// cmd/fix-domains for normalising domains.
//
// Rewriting a site's text is an unblocking primitive in disguise: changing
// "facebook.com" to anything else makes Facebook reachable again. It must therefore
// obey the same invariant as add/remove.
func TestUpdateSiteDomainRespectsTheLock(t *testing.T) {
	casos := []struct {
		estado       string
		querBloquear bool
	}{
		{estado: "active-locked", querBloquear: true},
		{estado: "active-unlocked", querBloquear: false},
		{estado: "inactive", querBloquear: false},
	}

	for _, c := range casos {
		t.Run(c.estado, func(t *testing.T) {
			database := abrirTemporario(t)
			const bloco = "teste"

			prepararBloco(t, database, bloco, c.estado)

			sites, err := database.GetAllSitesRaw()
			if err != nil {
				t.Fatalf("failed to read the raw sites: %v", err)
			}
			if len(sites) != 1 {
				t.Fatalf("expected exactly 1 site, got %d", len(sites))
			}

			err = database.UpdateSiteDomain(sites[0].ID, "outro.com")

			if c.querBloquear {
				if err == nil {
					t.Fatal("a locked block allowed its site to be rewritten — lock bypass")
				}
				if !errors.Is(err, ErrBlockLocked) {
					t.Errorf("expected ErrBlockLocked, got: %v", err)
				}

				detalhe, err := database.GetBlock(bloco)
				if err != nil {
					t.Fatalf("failed to read the block back: %v", err)
				}
				if len(detalhe.Sites) != 1 || detalhe.Sites[0] != "example.com" {
					t.Errorf("the site was rewritten despite the lock: %v", detalhe.Sites)
				}
				return
			}

			if err != nil {
				t.Fatalf("an editable block refused the rewrite: %v", err)
			}

			detalhe, err := database.GetBlock(bloco)
			if err != nil {
				t.Fatalf("failed to read the block back: %v", err)
			}
			if len(detalhe.Sites) != 1 || detalhe.Sites[0] != "outro.com" {
				t.Errorf("the rewrite did not apply: %v", detalhe.Sites)
			}
		})
	}
}

// TestUpdateSiteDomainUnknownID keeps the error meaningful for a bad ID.
func TestUpdateSiteDomainUnknownID(t *testing.T) {
	database := abrirTemporario(t)

	if err := database.UpdateSiteDomain(9999, "example.com"); err == nil {
		t.Error("expected an error for an unknown site id")
	}
}

// TestUnionOfActiveBlocks feeds the multi-block requirement: activating a second
// block must add to the blocked set rather than replace it, and deactivating one
// must leave the other's content enforced. The daemon relies on both queries
// returning the union across all active blocks.
func TestUnionOfActiveBlocks(t *testing.T) {
	database := abrirTemporario(t)

	if err := database.CreateBlock("redes"); err != nil {
		t.Fatalf("failed to create the first block: %v", err)
	}
	if err := database.AddSites("redes", []string{"facebook.com"}); err != nil {
		t.Fatalf("failed to add the first site: %v", err)
	}
	if err := database.AddApps("redes", []string{"discord"}); err != nil {
		t.Fatalf("failed to add the first app: %v", err)
	}

	if err := database.CreateBlock("jogos"); err != nil {
		t.Fatalf("failed to create the second block: %v", err)
	}
	if err := database.AddSites("jogos", []string{"steam.com"}); err != nil {
		t.Fatalf("failed to add the second site: %v", err)
	}
	if err := database.AddApps("jogos", []string{"steam"}); err != nil {
		t.Fatalf("failed to add the second app: %v", err)
	}

	if err := database.ActivateBlock("redes", true, 300); err != nil {
		t.Fatalf("failed to activate the first block: %v", err)
	}
	if err := database.ActivateBlock("jogos", false, 0); err != nil {
		t.Fatalf("failed to activate the second block: %v", err)
	}

	dominios, err := database.GetAllBlockedDomains()
	if err != nil {
		t.Fatalf("failed to read the blocked domains: %v", err)
	}
	if len(dominios) != 2 {
		t.Errorf("expected the union of 2 domains, got %d: %v", len(dominios), dominios)
	}

	apps, err := database.GetAllBlockedApps()
	if err != nil {
		t.Fatalf("failed to read the blocked apps: %v", err)
	}
	if len(apps) != 2 {
		t.Errorf("expected the union of 2 apps, got %d: %v", len(apps), apps)
	}

	// Deactivating the unlocked block must not strip the locked one.
	if err := database.DeactivateBlock("jogos"); err != nil {
		t.Fatalf("failed to deactivate the second block: %v", err)
	}

	dominios, err = database.GetAllBlockedDomains()
	if err != nil {
		t.Fatalf("failed to read the blocked domains: %v", err)
	}
	if len(dominios) != 1 || dominios[0] != "facebook.com" {
		t.Errorf("deactivating one block stripped the other: %v", dominios)
	}

	apps, err = database.GetAllBlockedApps()
	if err != nil {
		t.Fatalf("failed to read the blocked apps: %v", err)
	}
	if len(apps) != 1 || apps[0] != "discord" {
		t.Errorf("deactivating one block stripped the other's apps: %v", apps)
	}

	// And the remaining block is still the locked one, so stop must still refuse.
	travado, err := database.IsBlockLocked("redes")
	if err != nil {
		t.Fatalf("failed to read the lock state: %v", err)
	}
	if !travado {
		t.Error("the remaining block should still be locked")
	}
}

// TestBlockIsEmptyCountsSitesAndApps covers the helper that decides whether a block
// has content, since every "tidy-up deactivation" depends on it being accurate.
func TestBlockIsEmptyCountsSitesAndApps(t *testing.T) {
	casos := []struct {
		nome  string
		sites []string
		apps  []string
		quer  bool
	}{
		{nome: "nothing at all", quer: true},
		{nome: "only sites", sites: []string{"example.com"}, quer: false},
		{nome: "only apps", apps: []string{"discord"}, quer: false},
		{nome: "both", sites: []string{"example.com"}, apps: []string{"discord"}, quer: false},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			database := abrirTemporario(t)

			if err := database.CreateBlock("teste"); err != nil {
				t.Fatalf("failed to create the block: %v", err)
			}
			if len(c.sites) > 0 {
				if err := database.AddSites("teste", c.sites); err != nil {
					t.Fatalf("failed to add sites: %v", err)
				}
			}
			if len(c.apps) > 0 {
				if err := database.AddApps("teste", c.apps); err != nil {
					t.Fatalf("failed to add apps: %v", err)
				}
			}

			vazio, err := database.blockIsEmpty("teste")
			if err != nil {
				t.Fatalf("blockIsEmpty failed: %v", err)
			}
			if vazio != c.quer {
				t.Errorf("blockIsEmpty = %v, wanted %v", vazio, c.quer)
			}
		})
	}
}
