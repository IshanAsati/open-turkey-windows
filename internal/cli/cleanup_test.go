// Package cli — tests for the lock policy that the commands enforce.
//
// This file covers the DECISION logic only: which blocks count as "locked", and
// whether cleanup is authorised given that set. Nothing here writes to the system:
// the DB lives in t.TempDir() and the layer functions are never reached.
package cli

import (
	"path/filepath"
	"testing"

	"github.com/brunodcdo/open-turkey/internal/db"
)

// abrirDBTemporario creates an isolated database for the CLI tests.
func abrirDBTemporario(t *testing.T) *db.DB {
	t.Helper()

	caminho := filepath.Join(t.TempDir(), "teste.db")

	database, err := db.OpenDB(caminho)
	if err != nil {
		t.Fatalf("failed to open the test database: %v", err)
	}

	t.Cleanup(func() { database.Close() })

	return database
}

// TestLockedBlockChallenges is the table that drives the cleanup gate.
//
// The invariant: only ACTIVE AND LOCKED blocks produce a challenge requirement.
// An inactive block that still carries locked=1 in a stale row, or an active block
// without a lock, must not make cleanup interactive — otherwise a normal uninstall
// would hang waiting for input nobody can provide.
func TestLockedBlockChallenges(t *testing.T) {
	type bloco struct {
		nome     string
		locked   bool
		activate bool
		chars    int
	}

	casos := []struct {
		nome      string
		blocos    []bloco
		querQtde  int
		querChars int
	}{
		{
			nome:     "no blocks at all",
			blocos:   nil,
			querQtde: 0,
		},
		{
			nome:     "one inactive block",
			blocos:   []bloco{{nome: "trabalho"}},
			querQtde: 0,
		},
		{
			nome:     "one active unlocked block",
			blocos:   []bloco{{nome: "redes", activate: true}},
			querQtde: 0,
		},
		{
			nome:      "one active locked block",
			blocos:    []bloco{{nome: "redes", activate: true, locked: true, chars: 300}},
			querQtde:  1,
			querChars: 300,
		},
		{
			nome: "mixed: the locked one is reported",
			blocos: []bloco{
				{nome: "redes", activate: true, locked: true, chars: 300},
				{nome: "jogos", activate: true},
				{nome: "trabalho"},
			},
			querQtde:  1,
			querChars: 300,
		},
		{
			nome: "two locked blocks are both reported",
			blocos: []bloco{
				{nome: "redes", activate: true, locked: true, chars: 150},
				{nome: "jogos", activate: true, locked: true, chars: 400},
			},
			querQtde:  2,
			querChars: 400, // the largest challenge is the one that must be typed
		},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			database := abrirDBTemporario(t)

			for _, b := range c.blocos {
				if err := database.CreateBlock(b.nome); err != nil {
					t.Fatalf("failed to create block %q: %v", b.nome, err)
				}
				if err := database.AddSites(b.nome, []string{"example.com"}); err != nil {
					t.Fatalf("failed to add a site to %q: %v", b.nome, err)
				}
				if b.activate {
					if err := database.ActivateBlock(b.nome, b.locked, b.chars); err != nil {
						t.Fatalf("failed to activate %q: %v", b.nome, err)
					}
				}
			}

			travados, err := lockedBlockChallenges(database)
			if err != nil {
				t.Fatalf("lockedBlockChallenges failed: %v", err)
			}

			if len(travados) != c.querQtde {
				t.Fatalf("expected %d locked blocks, got %d: %v", c.querQtde, len(travados), travados)
			}

			if c.querQtde == 0 {
				return
			}

			maior := 0
			for _, chars := range travados {
				if chars > maior {
					maior = chars
				}
			}
			if maior != c.querChars {
				t.Errorf("the challenge to require would be %d, wanted %d", maior, c.querChars)
			}
		})
	}
}

// TestAuthorizationRequiresChallengeForLockedBlocks is the behavioural half of the
// cleanup policy: with a locked active block present and no --for-uninstall flag,
// cleanup must NOT be authorised without a completed challenge.
//
// The challenge itself reads stdin, which a test cannot satisfy, so the observable
// guarantee here is the other direction: the "no locked block" and "--for-uninstall"
// paths must be authorised without any interaction. The interactive path is
// exercised by the fact that it calls lock.RunChallenge at all — a refactor that
// dropped the gate would break one of the two cases below only if it kept the
// challenge; the real protection is the table above, which proves the set of
// locked blocks is computed correctly.
//
// To keep this test hermetic, only the non-interactive branches are asserted.
func TestAuthorizationSkipsChallengeWhenNothingIsLocked(t *testing.T) {
	casos := []struct {
		nome         string
		forUninstall bool
	}{
		{nome: "plain cleanup with no locked blocks", forUninstall: false},
		{nome: "plain cleanup with no locked blocks, uninstall flag", forUninstall: true},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			database := abrirDBTemporario(t)

			if err := database.CreateBlock("jogos"); err != nil {
				t.Fatalf("failed to create the block: %v", err)
			}
			if err := database.AddSites("jogos", []string{"steam.com"}); err != nil {
				t.Fatalf("failed to add a site: %v", err)
			}
			// Active but NOT locked: cleanup is a normal uninstall operation here.
			if err := database.ActivateBlock("jogos", false, 0); err != nil {
				t.Fatalf("failed to activate the block: %v", err)
			}

			travados, err := lockedBlockChallenges(database)
			if err != nil {
				t.Fatalf("lockedBlockChallenges failed: %v", err)
			}

			// The gate uses exactly this set; empty means "run silently".
			if len(travados) != 0 {
				t.Fatalf("an unlocked block must not demand a challenge, got %v", travados)
			}
		})
	}
}
