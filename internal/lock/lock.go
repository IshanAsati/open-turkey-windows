// Package lock implements the "typing challenge" mechanism of Open Turkey.
//
// WHAT IS THIS?
//
// This package is the only way to release a locked block. The idea is simple:
// create friction. When you are tempted to reach for something you blocked
// (social media, games, ...), the system makes you type a long random string,
// character by character, with no mistakes.
//
// WHY DOES THAT WORK?
//
// This is not real security. Anyone with access to the source could work around
// it. The point is PSYCHOLOGICAL: the tedious task of typing hundreds of random
// characters gives you time to reconsider whether you actually need to unblock.
// Most of the time you give up - which is exactly what you wanted.
//
// WHY crypto/rand AND NOT math/rand?
//
// math/rand produces "pseudo-random" numbers: they look random but follow a
// predictable pattern once you know the seed. A clever user could predict the
// generated string and paste it instead of typing.
//
// crypto/rand uses the operating system's randomness source (/dev/urandom on
// Linux, BCryptGenRandom on Windows). It is genuinely unpredictable, so nobody
// can guess the string before it is generated. Overkill for our case? Maybe.
// But it is the right thing to do, and the cost is essentially zero.
package lock

import (
	"bufio"
	"crypto/rand"
	"fmt"
	"math/big"
	"os"
	"strings"
)

// DefaultLockChars is the default number of characters in the challenge.
//
// 300 characters is tedious enough to be a real obstacle without being
// impossible. It takes most people a few minutes - enough time for the
// "I need to see Instagram RIGHT NOW" impulse to pass.
const DefaultLockChars = 300

// MinLockChars is the shortest challenge accepted for a locked block.
//
// The friction IS the mechanism, so a challenge of zero (or a handful of)
// characters would be a lock in name only: an empty expected string matches an
// empty line, so pressing Enter would unlock the block. Both activation
// (db.ActivateBlock) and the challenge runner enforce this floor, so an old row
// holding a smaller value is raised instead of honoured.
const MinLockChars = 100

// NormalizeLockChars returns the effective challenge length to store or run.
//
// Blocks without a lock store 0 - the number is meaningless without one. Locked
// blocks are clamped up to MinLockChars.
func NormalizeLockChars(locked bool, length int) int {
	if !locked {
		return 0
	}
	if length < MinLockChars {
		return MinLockChars
	}
	return length
}

// charset is the set of characters used to generate the challenge.
//
// It mixes lowercase letters, uppercase letters, digits and symbols. Mixing
// character classes makes typing slower because you keep switching between
// Shift, numbers and letters. That is intentional - more friction.
const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789!@#$%&*"

// GenerateChallenge returns a random string of the requested length.
//
// How it works, step by step:
//  1. Allocate a byte slice to hold each generated character
//  2. For each position, ask crypto/rand.Int() for a number between 0 and the
//     size of the charset
//  3. Use that number as an index to pick a character
//  4. Repeat 'length' times to build the full string
//
// With a 70-character charset and the default length of 300, the result looks
// like "aB3!kZ$m9Q..." (300 random characters).
func GenerateChallenge(length int) (string, error) {
	// big.NewInt converts the charset size to the type crypto/rand expects.
	// crypto/rand works with big.Int because it was designed for cryptography,
	// where numbers can have hundreds of digits.
	charsetSize := big.NewInt(int64(len(charset)))

	result := make([]byte, length)

	for i := 0; i < length; i++ {
		// rand.Int(rand.Reader, max) returns a number in [0, max).
		// rand.Reader is the operating system's randomness source.
		index, err := rand.Int(rand.Reader, charsetSize)
		if err != nil {
			return "", fmt.Errorf("failed to generate a random character at position %d: %w", i, err)
		}

		// index.Int64() converts the big.Int to a regular int64, used as an
		// index into the charset string.
		result[i] = charset[index.Int64()]
	}

	return string(result), nil
}

// RunChallenge runs the full interactive typing challenge on stdin/stdout.
//
// Flow:
//  1. Generate the random string
//  2. Print it, wrapped to 70-character lines so it stays readable
//  3. Read one line from stdin
//  4. Compare it exactly
//  5. On a match: the unlock is authorised
//  6. On a mismatch: report the first differing position to help next time
//
// The length is clamped up to MinLockChars before the string is generated. A
// stored value of 0 would otherwise produce an empty challenge that an empty line
// satisfies - an instant unlock with no friction at all.
//
// Returns true only when the challenge was completed successfully.
func RunChallenge(length int) (bool, error) {
	length = NormalizeLockChars(true, length)

	challenge, err := GenerateChallenge(length)
	if err != nil {
		return false, fmt.Errorf("failed to generate the challenge: %w", err)
	}

	fmt.Println()
	fmt.Println("=== UNLOCK CHALLENGE ===")
	fmt.Println()
	fmt.Printf("To unlock, type EXACTLY the text below (%d characters):\n", length)
	fmt.Println()
	fmt.Println(formatChallenge(challenge, 70))
	fmt.Println()

	// The default Scanner limit is ~64KB per line. For very large challenges we
	// need a bigger buffer; 1MB covers any reasonable challenge.
	fmt.Print("Type the text above: ")
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)

	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return false, fmt.Errorf("failed to read the user input: %w", err)
		}
		// Scan() returned false without an error: EOF (the user closed the
		// terminal or redirected /dev/null, for example).
		return false, fmt.Errorf("no input - nothing was typed")
	}

	input := scanner.Text()

	if input == challenge {
		fmt.Println()
		fmt.Println("Unlock authorised. Challenge completed successfully.")
		return true, nil
	}

	fmt.Println()
	fmt.Println("Incorrect text. Unlock denied.")

	// Find the first position where the texts differ, so the user knows where
	// the mistake was.
	minLen := len(input)
	if len(challenge) < minLen {
		minLen = len(challenge)
	}

	for i := 0; i < minLen; i++ {
		if input[i] != challenge[i] {
			// Positions are reported starting at 1: "position 0" is meaningless
			// to a normal user.
			fmt.Printf("Mismatch at position %d: expected '%c', got '%c'\n", i+1, challenge[i], input[i])
			return false, nil
		}
	}

	// Reaching this point means one text is a prefix of the other.
	if len(input) < len(challenge) {
		fmt.Printf("Too short: you typed %d characters, %d are required.\n", len(input), len(challenge))
	} else {
		fmt.Printf("Too long: you typed %d characters, %d are required.\n", len(input), len(challenge))
	}

	return false, nil
}

// formatChallenge wraps the challenge text into fixed-width lines.
//
// Without this a 300-character string would be printed as one line running off
// the screen. With lineWidth=70 it becomes four readable lines, which makes it
// much easier to follow along while typing.
func formatChallenge(text string, lineWidth int) string {
	if len(text) <= lineWidth {
		return text
	}

	// strings.Builder is the efficient way to concatenate strings in Go: plain
	// s = s + "x" allocates a new string every time.
	var builder strings.Builder

	for i := 0; i < len(text); i += lineWidth {
		end := i + lineWidth
		if end > len(text) {
			end = len(text)
		}

		builder.WriteString(text[i:end])

		if end < len(text) {
			builder.WriteByte('\n')
		}
	}

	return builder.String()
}
