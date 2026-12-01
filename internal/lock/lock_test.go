// Package lock — tests for the challenge length policy.
//
// The lock is the product's core friction mechanism, so the shortest accepted
// challenge is a security-relevant number, not a cosmetic one: a length of 0
// generates an empty expected string, and an empty line matches it, so pressing
// Enter would unlock the block. NormalizeLockChars is the single place that floor
// is applied.
package lock

import "testing"

// TestNormalizeLockChars pins the floor and the "no lock means no length" rule.
func TestNormalizeLockChars(t *testing.T) {
	casos := []struct {
		nome   string
		locked bool
		pedido int
		quer   int
	}{
		{nome: "unlocked ignores the requested length", locked: false, pedido: 300, quer: 0},
		{nome: "unlocked with zero stays zero", locked: false, pedido: 0, quer: 0},
		{nome: "locked with zero gets the floor", locked: true, pedido: 0, quer: MinLockChars},
		{nome: "locked with a negative gets the floor", locked: true, pedido: -1, quer: MinLockChars},
		{nome: "locked just below the floor gets the floor", locked: true, pedido: MinLockChars - 1, quer: MinLockChars},
		{nome: "locked exactly at the floor is kept", locked: true, pedido: MinLockChars, quer: MinLockChars},
		{nome: "locked above the floor is kept", locked: true, pedido: 750, quer: 750},
		{nome: "the default is above the floor", locked: true, pedido: DefaultLockChars, quer: DefaultLockChars},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if obtido := NormalizeLockChars(c.locked, c.pedido); obtido != c.quer {
				t.Errorf("NormalizeLockChars(%v, %d) = %d, wanted %d", c.locked, c.pedido, obtido, c.quer)
			}
		})
	}
}

// TestDefaultIsAboveTheFloor guards against someone lowering the default below the
// floor, which would make the documented default silently clamped.
func TestDefaultIsAboveTheFloor(t *testing.T) {
	if DefaultLockChars < MinLockChars {
		t.Errorf("DefaultLockChars (%d) must not be below MinLockChars (%d)", DefaultLockChars, MinLockChars)
	}
}

// TestGenerateChallengeLength makes sure the generator honours the requested size
// and produces different strings on each call.
func TestGenerateChallengeLength(t *testing.T) {
	const tamanho = 64

	primeiro, err := GenerateChallenge(tamanho)
	if err != nil {
		t.Fatalf("GenerateChallenge failed: %v", err)
	}
	if len(primeiro) != tamanho {
		t.Errorf("challenge length = %d, wanted %d", len(primeiro), tamanho)
	}

	segundo, err := GenerateChallenge(tamanho)
	if err != nil {
		t.Fatalf("GenerateChallenge failed: %v", err)
	}
	if primeiro == segundo {
		t.Error("two challenges were identical; the generator is not random")
	}

	// Every character must come from the documented charset.
	for _, r := range primeiro {
		if !containsRune(charset, r) {
			t.Fatalf("challenge contains %q, which is not in the charset", r)
		}
	}
}

// containsRune reports whether s contains r.
func containsRune(s string, r rune) bool {
	for _, c := range s {
		if c == r {
			return true
		}
	}
	return false
}

// TestFormatChallenge covers the line wrapping used only for readability.
func TestFormatChallenge(t *testing.T) {
	casos := []struct {
		nome    string
		texto   string
		largura int
		quer    string
	}{
		{nome: "fits on one line", texto: "abc", largura: 10, quer: "abc"},
		{nome: "exactly the width", texto: "abcde", largura: 5, quer: "abcde"},
		{nome: "wraps in two", texto: "abcdef", largura: 3, quer: "abc\ndef"},
		{nome: "wraps with a remainder", texto: "abcdefg", largura: 3, quer: "abc\ndef\ng"},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if obtido := formatChallenge(c.texto, c.largura); obtido != c.quer {
				t.Errorf("formatChallenge(%q, %d) = %q, wanted %q", c.texto, c.largura, obtido, c.quer)
			}
		})
	}
}
