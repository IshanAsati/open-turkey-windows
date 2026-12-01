//go:build windows

// picker_app.go — the application picker dialog.
//
// WHAT IT DOES
// Shows every app the user could block, as a checkbox table with a live search
// box, and returns the chosen process names. The list merges two sources:
//
//  1. A curated catalogue of common distractions (Discord, Slack, Steam, ...)
//     so the picker is useful even on a freshly installed machine where nothing
//     is running yet.
//  2. The live process list from CreateToolhelp32Snapshot, so anything actually
//     running right now is pickable even if nobody thought to curate it.
//
// NAMES ARE NORMALISED. Every returned name is lower case with no ".exe", which
// is exactly the form internal/blocker compares against when it enumerates
// image names and the form the database stores.
package gui

import (
	"fmt"

	"github.com/brunodcdo/open-turkey/internal/catalog"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// appPickerResult is what the dialog hands back to the caller.
type appPickerResult struct {
	// Names are normalised process names, deduplicated, in list order.
	Names []string
}

// runAppPicker shows the app picker on top of owner and returns the selection.
//
// preSelected names are ticked when the dialog opens, so reopening the picker
// on a block shows what is already blocked. The bool is false when the user
// cancels; nothing should be written in that case.
func (a *app) runAppPicker(owner walk.Form, preSelected []string) ([]string, bool) {
	apps, scanErr := catalog.ListApps()

	// Convert the catalogue into table rows. The "State" column says whether
	// the app is running right now, which is the single most useful signal when
	// deciding what to block.
	items := make([]checkItem, 0, len(apps))
	for _, app := range apps {
		items = append(items, checkItem{
			key:       app.Name,
			primary:   app.Display,
			secondary: app.Category,
			detail:    appStateText(app.Running, app.Source),
			running:   app.Running,
		})
	}

	model := newCheckModel(items)

	// Pre-tick what the block already contains. Only tick names that exist in
	// the list; a block may reference an app that is neither curated nor
	// running, and silently ticking nothing is better than adding a ghost row.
	known := make(map[string]bool, len(items))
	for _, item := range items {
		known[item.key] = true
	}
	pre := make([]string, 0, len(preSelected))
	for _, name := range preSelected {
		normalized := catalog.NormalizeProcess(name)
		if known[normalized] {
			pre = append(pre, normalized)
		}
	}
	model.setCheckedKeys(pre)

	var dlg *walk.Dialog
	var search *walk.LineEdit
	var table *walk.TableView
	var summary *walk.Label
	var btnAdd, btnCancel *walk.PushButton

	confirmed := false

	updateSummary := func() {
		n := model.checkedCount()
		summary.SetText(countLabel(n, "app", "apps"))
		btnAdd.SetEnabled(n > 0)
	}

	d := Dialog{
		AssignTo:      &dlg,
		Title:         "Add applications",
		Size:          Size{Width: 720, Height: 560},
		MinSize:       Size{Width: 620, Height: 460},
		Layout:        VBox{Margins: Margins{Left: spaceL, Top: spaceL, Right: spaceL, Bottom: spaceL}, Spacing: spaceM},
		DefaultButton: &btnAdd,
		CancelButton:  &btnCancel,
		Children: []Widget{
			// Header
			Label{
				Text: "Choose the applications to block",
				Font: fontTitle(),
			},
			Label{
				Text:      "Tick every app you want this block to close. Running apps are listed first-class; the name without \".exe\" is what gets saved.",
				Font:      fontCaption(),
				TextColor: colorTextMuted,
			},

			// Search row
			Composite{
				Layout: HBox{MarginsZero: true, Spacing: spaceS},
				Children: []Widget{
					Label{Text: "Search:", Font: fontBody()},
					LineEdit{
						AssignTo:  &search,
						CueBanner: "Filter by name or category...",
						OnTextChanged: func() {
							model.setFilter(search.Text())
							updateSummary()
						},
					},
					PushButton{
						Text: "Clear",
						OnClicked: func() {
							search.SetText("")
							model.setFilter("")
							updateSummary()
						},
					},
				},
			},

			// Table
			TableView{
				AssignTo:              &table,
				Model:                 model,
				CheckBoxes:            true,
				MultiSelection:        true,
				AlternatingRowBG:      true,
				ColumnsOrderable:      false,
				LastColumnStretched:   true,
				CustomRowHeight:       28,
				Columns: []TableViewColumn{
					{Title: "Application", Width: 260},
					{Title: "Category", Width: 160},
					{Title: "State", Width: 150},
				},
				OnItemActivated: func() {
					// Double-clicking a row toggles it, mirroring the checkbox.
					if idx := table.CurrentIndex(); idx >= 0 {
						_ = model.SetChecked(idx, !model.Checked(idx))
						table.Invalidate()
						updateSummary()
					}
				},
				StyleCell: checkModelStyler(model, 2),
			},

			// Footer
			Composite{
				Layout: HBox{MarginsZero: true, Spacing: spaceS},
				Children: []Widget{
					Label{
						AssignTo:  &summary,
						Text:      "0 apps selected",
						Font:      fontBodyBold(),
						TextColor: colorText,
					},
					HSpacer{},
					PushButton{
						AssignTo:  &btnCancel,
						Text:      "&Cancel",
						MinSize:   Size{Width: 96},
						OnClicked: func() { dlg.Cancel() },
					},
					PushButton{
						AssignTo: &btnAdd,
						Text:     "&Add selected",
						MinSize:  Size{Width: 128},
						OnClicked: func() {
							confirmed = true
							dlg.Accept()
						},
					},
				},
			},
		},
	}

	if err := d.Create(owner); err != nil {
		a.error("Cannot open the application picker", err)
		return nil, false
	}

	// The scan failure is informational: the curated list is still shown.
	if scanErr != nil {
		a.setStatus("Could not read the running process list; showing the built-in catalogue only.")
	}

	updateSummary()

	dlg.Run()

	if !confirmed {
		return nil, false
	}

	return model.checkedKeys(), true
}

// appStateText renders the State column of the app picker.
func appStateText(running bool, source catalog.AppSource) string {
	switch {
	case running && source == catalog.SourceCurated:
		return "Running"
	case running:
		return "Running"
	case source == catalog.SourceCurated:
		return "Not running"
	default:
		return ""
	}
}

// describeApps renders a short human summary of a list of process names for
// status messages, e.g. "discord, slack and 3 more".
func describeApps(names []string) string {
	if len(names) == 0 {
		return "nothing"
	}
	if len(names) <= 3 {
		out := ""
		for i, n := range names {
			if i > 0 {
				out += ", "
			}
			out += n
		}
		return out
	}
	return fmt.Sprintf("%s, %s and %d more", names[0], names[1], len(names)-2)
}
