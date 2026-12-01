// Package daemon — tests for the pure parts of the enforcement loop.
//
// enforce() itself touches the hosts file, the firewall and the registry, so it
// cannot run in a unit test without elevated privileges. What CAN be tested is the
// decision logic it feeds: which content must be enforced given the active blocks.
// That is where the "several blocks at once" regressions would live.
package daemon

import (
	"sort"
	"testing"

	"github.com/brunodcdo/open-turkey/internal/db"
)

// TestActiveContentIsTheUnion asserts that turning on a second block extends the
// enforced set instead of replacing it, and that turning one off leaves the other.
func TestActiveContentIsTheUnion(t *testing.T) {
	casos := []struct {
		nome         string
		blocos       []db.ActiveBlockDetail
		querDominios []string
		querApps     []string
	}{
		{
			nome:         "no active blocks yields nothing",
			blocos:       nil,
			querDominios: nil,
			querApps:     nil,
		},
		{
			nome: "a single block",
			blocos: []db.ActiveBlockDetail{
				{BlockName: "redes", Sites: []string{"facebook.com"}, Apps: []string{"discord"}},
			},
			querDominios: []string{"facebook.com"},
			querApps:     []string{"discord"},
		},
		{
			nome: "two blocks are merged, not replaced",
			blocos: []db.ActiveBlockDetail{
				{BlockName: "redes", Sites: []string{"facebook.com"}, Apps: []string{"discord"}},
				{BlockName: "jogos", Sites: []string{"steam.com"}, Apps: []string{"steam"}},
			},
			querDominios: []string{"facebook.com", "steam.com"},
			querApps:     []string{"discord", "steam"},
		},
		{
			nome: "a block with only apps contributes no domains",
			blocos: []db.ActiveBlockDetail{
				{BlockName: "redes", Sites: []string{"facebook.com"}},
				{BlockName: "apps", Apps: []string{"discord"}},
			},
			querDominios: []string{"facebook.com"},
			querApps:     []string{"discord"},
		},
		{
			nome: "a block with no content contributes nothing",
			blocos: []db.ActiveBlockDetail{
				{BlockName: "redes", Sites: []string{"facebook.com"}},
				{BlockName: "vazio"},
			},
			querDominios: []string{"facebook.com"},
			querApps:     nil,
		},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			dominios, apps := activeContent(c.blocos)

			if !mesmosElementos(dominios, c.querDominios) {
				t.Errorf("domains = %v, wanted %v", dominios, c.querDominios)
			}
			if !mesmosElementos(apps, c.querApps) {
				t.Errorf("apps = %v, wanted %v", apps, c.querApps)
			}
		})
	}
}

// mesmosElementos compares two string slices as multisets (the daemon does not
// promise an order, and injectivity is what callers actually depend on).
func mesmosElementos(obtidos, esperados []string) bool {
	if len(obtidos) != len(esperados) {
		return false
	}

	a := append([]string(nil), obtidos...)
	b := append([]string(nil), esperados...)
	sort.Strings(a)
	sort.Strings(b)

	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestActiveContentDeactivateOneKeepsTheOther is the specific sequence from the
// requirement: two blocks on, one off, the remaining content must still be there.
func TestActiveContentDeactivateOneKeepsTheOther(t *testing.T) {
	redes := db.ActiveBlockDetail{
		BlockName: "redes",
		Sites:     []string{"facebook.com"},
		Apps:      []string{"discord"},
	}
	jogos := db.ActiveBlockDetail{
		BlockName: "jogos",
		Sites:     []string{"steam.com"},
		Apps:      []string{"steam"},
	}

	// Both active.
	dominios, apps := activeContent([]db.ActiveBlockDetail{redes, jogos})
	if len(dominios) != 2 || len(apps) != 2 {
		t.Fatalf("with both blocks active expected 2 domains and 2 apps, got %v and %v", dominios, apps)
	}

	// One deactivated: the database simply stops returning it.
	dominios, apps = activeContent([]db.ActiveBlockDetail{redes})
	if !mesmosElementos(dominios, []string{"facebook.com"}) {
		t.Errorf("deactivating one block changed the remaining domains: %v", dominios)
	}
	if !mesmosElementos(apps, []string{"discord"}) {
		t.Errorf("deactivating one block changed the remaining apps: %v", apps)
	}

	// Neither active.
	dominios, apps = activeContent(nil)
	if len(dominios) != 0 || len(apps) != 0 {
		t.Errorf("with no active blocks expected nothing, got %v and %v", dominios, apps)
	}
}
