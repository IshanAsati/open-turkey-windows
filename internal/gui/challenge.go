//go:build windows

// challenge.go — the typing-challenge dialog used to unlock a locked block.
//
// WHY IT EXISTS
// Unlocking is the one action that defeats the product's purpose, so the whole
// design goal here is deliberate friction without being hostile. The dialog
// shows the exact text to type, marks where a mistake happened, and refuses to
// tell the user anything except how to try again — the same behaviour as
// lock.RunChallenge, but in a window instead of the terminal.
//
// VISUALS
// Same palette as the rest of the app: slate text on a white card, amber for
// the "this is intentionally annoying" framing, and the teal accent for the
// single primary action. Nothing here is purple.
package gui

import (
	"fmt"
	"strings"

	"github.com/brunodcdo/open-turkey/internal/lock"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// runChallengeDialog shows the challenge and validates the typed text.
//
// length comes from the block's lock_chars column; 0 or less means "use the
// default", which keeps a corrupt row from producing a zero-length challenge
// that passes by accident.
func (a *app) runChallengeDialog(owner walk.Form, blockName string, length int) (bool, error) {
	if length <= 0 {
		length = lock.DefaultLockChars
	}

	challenge, err := lock.GenerateChallenge(length)
	if err != nil {
		return false, err
	}

	var dlg *walk.Dialog
	var input *walk.LineEdit
	var hint *walk.Label
	var btnUnlock, btnCancel *walk.PushButton

	solved := false

	d := Dialog{
		AssignTo:      &dlg,
		Title:         "Unlock block",
		Size:          Size{Width: 760, Height: 520},
		MinSize:       Size{Width: 620, Height: 460},
		Layout:        VBox{Margins: Margins{Left: spaceL, Top: spaceL, Right: spaceL, Bottom: spaceL}, Spacing: spaceM},
		DefaultButton: &btnUnlock,
		CancelButton:  &btnCancel,
		Children: []Widget{
			Label{
				Text: fmt.Sprintf("Unlock \u201c%s\u201d", blockName),
				Font: fontTitle(),
			},
			Label{
				Text: fmt.Sprintf(
					"Type the %d characters below exactly as shown.\n"+
						"The friction is the point: it gives the impulse time to pass.",
					length),
				Font:      fontBody(),
				TextColor: colorTextMuted,
			},

			// The challenge text. Read-only, monospaced and wrapped at 70
			// characters so look-alike glyphs (l / 1 / I) line up in columns.
			TextEdit{
				Text:      formatChallenge(challenge, 70),
				ReadOnly:  true,
				VScroll:   true,
				Font:      Font{Family: "Consolas", PointSize: 10},
				MinSize:   Size{Height: 110},
				MaxSize:   Size{Height: 110},
				TextColor: colorText,
			},

			Label{Text: "Type it here:", Font: fontBodyBold()},

			LineEdit{
				AssignTo: &input,
				Font:     fontMono(),
				MaxLength: 0,
			},

			Label{
				AssignTo:  &hint,
				Text:      "",
				Font:      fontCaption(),
				TextColor: colorDanger,
			},

			VSpacer{Size: spaceXS},

			Composite{
				Layout: HBox{MarginsZero: true, Spacing: spaceS},
				Children: []Widget{
					Label{
						Text:      "Cancel leaves the block active and locked.",
						Font:      fontCaption(),
						TextColor: colorTextMuted,
					},
					HSpacer{},
					PushButton{
						AssignTo:  &btnCancel,
						Text:      "&Cancel",
						MinSize:   Size{Width: 96},
						OnClicked: func() { dlg.Cancel() },
					},
					PushButton{
						AssignTo: &btnUnlock,
						Text:     "&Unlock",
						MinSize:  Size{Width: 110},
						OnClicked: func() {
							typed := input.Text()

							if typed == challenge {
								solved = true
								dlg.Accept()
								return
							}

							// Same diagnostics as the CLI: point at the first
							// divergence so the user knows where they slipped.
							hint.SetText(mismatchMessage(challenge, typed))
							input.SetFocus()
						},
					},
				},
			},
		},
	}

	if err := d.Create(owner); err != nil {
		return false, err
	}

	if err := input.SetFocus(); err != nil {
		// Focus is a nicety, not a requirement: a failure here must not stop
		// the user from typing.
		a.setStatus("Unlock dialog opened.")
	}

	dlg.Run()

	return solved, nil
}

// formatChallenge wraps the challenge text at the given width.
//
// Duplicated from lock.formatChallenge on purpose: that helper is package
// private, and exporting it just for presentation would couple the lock package
// to a widget detail.
func formatChallenge(text string, width int) string {
	if width <= 0 || len(text) <= width {
		return text
	}

	var b strings.Builder
	b.Grow(len(text) + len(text)/width + 1)

	for i := 0; i < len(text); i += width {
		end := i + width
		if end > len(text) {
			end = len(text)
		}

		b.WriteString(text[i:end])
		if end < len(text) {
			b.WriteByte('\n')
		}
	}

	return b.String()
}

// mismatchMessage reports the first difference between the challenge and what
// the user typed.
func mismatchMessage(challenge, typed string) string {
	shortest := len(typed)
	if len(challenge) < shortest {
		shortest = len(challenge)
	}

	for i := 0; i < shortest; i++ {
		if typed[i] != challenge[i] {
			return fmt.Sprintf("Mismatch at character %d: expected %q, got %q.",
				i+1, string(challenge[i]), string(typed[i]))
		}
	}

	if len(typed) < len(challenge) {
		return fmt.Sprintf("Too short: %d of %d characters typed.", len(typed), len(challenge))
	}

	return fmt.Sprintf("Too long: %d characters typed, %d required.", len(typed), len(challenge))
}
