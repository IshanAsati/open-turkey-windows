//go:build windows

// create.go — the "new block" dialog.
//
// A block is just a name plus a bag of sites and apps, so the dialog asks for the
// name and then offers to open the two pickers straight away. Doing it in one
// flow avoids the dead end of creating an empty block and having to find it in
// the table before it can be filled.
package gui

import (
	"strings"
	"unicode"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// runCreateDialog asks for the new block's name.
//
// Returns the trimmed name and whether the pickers should open immediately. The
// bool is false when the user cancels.
func (a *app) runCreateDialog() (name string, addSites, addApps, ok bool) {
	var dlg *walk.Dialog
	var nameEdit *walk.LineEdit
	var hint *walk.Label
	var sitesCheck, appsCheck *walk.CheckBox
	var btnCreate, btnCancel *walk.PushButton

	confirmed := false

	d := Dialog{
		AssignTo:      &dlg,
		Title:         "New block",
		Size:          Size{Width: 520, Height: 300},
		MinSize:       Size{Width: 480, Height: 280},
		Layout:        VBox{Margins: Margins{Left: spaceL, Top: spaceL, Right: spaceL, Bottom: spaceL}, Spacing: spaceM},
		DefaultButton: &btnCreate,
		CancelButton:  &btnCancel,
		Children: []Widget{
			Label{
				Text: "Create a block",
				Font: fontTitle(),
			},
			Label{
				Text:      "A block is a named group of websites and applications. Give it a name you will recognise.",
				Font:      fontCaption(),
				TextColor: colorTextMuted,
			},

			Label{Text: "Name", Font: fontBodyBold()},
			LineEdit{
				AssignTo:  &nameEdit,
				CueBanner: "e.g. social, evenings, deep-work",
				MaxLength: 64,
			},

			Label{
				AssignTo:  &hint,
				Text:      "Letters, digits, spaces, dashes and underscores.",
				Font:      fontCaption(),
				TextColor: colorTextMuted,
			},

			newRule(colorBorder).widget(),

			Label{Text: "After creating the block:", Font: fontBody()},
			CheckBox{
				AssignTo: &sitesCheck,
				Text:     "Pick websites now",
				Checked:  true,
			},
			CheckBox{
				AssignTo: &appsCheck,
				Text:     "Pick applications now",
				Checked:  true,
			},

			VSpacer{Size: spaceS},

			Composite{
				Layout: HBox{MarginsZero: true, Spacing: spaceS},
				Children: []Widget{
					HSpacer{},
					PushButton{
						AssignTo:  &btnCancel,
						Text:      "&Cancel",
						MinSize:   Size{Width: 96},
						OnClicked: func() { dlg.Cancel() },
					},
					PushButton{
						AssignTo: &btnCreate,
						Text:     "&Create",
						MinSize:  Size{Width: 110},
						OnClicked: func() {
							cleaned, problem := validateBlockName(nameEdit.Text())
							if problem != "" {
								hint.SetText(problem)
								hint.SetTextColor(colorDanger)
								nameEdit.SetFocus()
								return
							}

							name = cleaned
							addSites = sitesCheck.Checked()
							addApps = appsCheck.Checked()
							confirmed = true
							dlg.Accept()
						},
					},
				},
			},
		},
	}

	if err := d.Create(a.mw); err != nil {
		a.error("Cannot open the new block dialog", err)
		return "", false, false, false
	}

	_ = nameEdit.SetFocus()

	dlg.Run()

	if !confirmed {
		return "", false, false, false
	}

	return name, addSites, addApps, true
}

// validateBlockName trims the input and rejects names the rest of the system
// cannot handle.
//
// The rules are deliberately the same shape the CLI accepts: anything that is a
// reasonable directory-free identifier. A blank name is rejected because the
// database would accept it and every later lookup by name would be ambiguous.
func validateBlockName(raw string) (string, string) {
	name := strings.TrimSpace(raw)

	switch {
	case name == "":
		return "", "Enter a name for the block."
	case len(name) > 64:
		return "", "Keep the name under 64 characters."
	}

	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			continue
		}
		switch r {
		case ' ', '-', '_', '.':
			continue
		}
		return "", "Use only letters, digits, spaces, dashes, underscores and dots."
	}

	return name, ""
}
