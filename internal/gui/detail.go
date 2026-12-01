//go:build windows

// detail.go — the right-hand panel that shows and edits the selected block.
//
// WHY A SIDE PANEL AND NOT A MODAL
// Editing a block means adding and removing several sites and apps in a row. A
// modal per change would be slower than the CLI it replaces. The panel stays
// visible next to the table, follows the selection, and keeps the edit buttons
// disabled when the selected block cannot be edited.
//
// LOCKED BLOCKS
// If a block is active AND locked, no edit is allowed: the enforcement layer
// would refuse it anyway, and the user needs to understand that the lock is the
// reason. The panel shows an explicit amber notice instead of silently disabling
// buttons, and every edit path also surfaces the error the database returns
// instead of assuming the write succeeded.
package gui

import (
	"fmt"

	"github.com/brunodcdo/open-turkey/internal/blocker"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// detailPanel is the editable view of one block.
type detailPanel struct {
	app *app

	// widgets owned by the panel
	nameLbl    *walk.Label
	summaryLbl *walk.Label
	lockNotice *walk.Label

	sitesList *walk.ListBox
	appsList  *walk.ListBox
	sitesHint *walk.Label
	appsHint  *walk.Label

	btnAddSite    *walk.PushButton
	btnRemoveSite *walk.PushButton
	btnAddApp     *walk.PushButton
	btnRemoveApp  *walk.PushButton

	// current is the block shown, or nil when nothing is selected.
	current *blockDetail

	// siteModel and appModel back the two list boxes.
	siteModel *stringListModel
	appModel  *stringListModel
}

// blockDetail is the view-model for the panel: the subset of db.BlockDetail the
// UI needs, copied so a refresh cannot race with the panel's own reads.
type blockDetail struct {
	Name      string
	Sites     []string
	Apps      []string
	Active    bool
	Locked    bool
	LockChars int
}

// editable reports whether sites and apps may be changed right now.
//
// Only a locked block is off limits. An active-but-unlocked block is editable:
// the change is pushed to the system layers immediately.
func (d *blockDetail) editable() bool {
	return d != nil && !d.Locked
}

// buildDetailPanel constructs the panel widget tree.
func (a *app) buildDetailPanel() Composite {
	a.detail = &detailPanel{
		app:       a,
		siteModel: &stringListModel{},
		appModel:  &stringListModel{},
	}

	return Composite{
		Background:    bgSurface(),
		StretchFactor: 1,
		Layout: VBox{
			MarginsZero: true,
			Spacing:     spaceS,
		},
		Children: []Widget{
			// ---- Header: block name + state ----
			Label{
				AssignTo:  &a.detail.nameLbl,
				Text:      "No block selected",
				Font:      Font{Family: fontFamily, PointSize: 12, Bold: true},
				TextColor: colorText,
			},
			Label{
				AssignTo:  &a.detail.summaryLbl,
				Text:      "Select a block on the left to see what it blocks.",
				Font:      fontCaption(),
				TextColor: colorTextMuted,
			},
			Label{
				AssignTo:  &a.detail.lockNotice,
				Text:      "",
				Font:      fontCaption(),
				TextColor: colorWarning,
				Visible:   false,
			},

			vspace(spaceXS),

			// ---- Websites ----
			Composite{
				Layout: HBox{MarginsZero: true, Spacing: spaceXS},
				Children: []Widget{
					Label{Text: "WEBSITES", Font: fontSection(), TextColor: colorTextMuted},
					Label{
						AssignTo:  &a.detail.sitesHint,
						Text:      "",
						Font:      fontCaption(),
						TextColor: colorTextMuted,
					},
					HSpacer{},
					PushButton{
						AssignTo:  &a.detail.btnAddSite,
						Text:      "Add...",
						MinSize:   Size{Width: 64},
						OnClicked: a.onAddSites,
					},
					PushButton{
						AssignTo:  &a.detail.btnRemoveSite,
						Text:      "Remove",
						MinSize:   Size{Width: 72},
						OnClicked: a.onRemoveSite,
					},
				},
			},
			ListBox{
				AssignTo:                 &a.detail.sitesList,
				Model:                    a.detail.siteModel,
				MultiSelection:           true,
				MinSize:                  Size{Height: 84},
				StretchFactor:            1,
				OnSelectedIndexesChanged: func() { a.updatePanelButtons() },
			},

			// ---- Applications ----
			Composite{
				Layout: HBox{MarginsZero: true, Spacing: spaceXS},
				Children: []Widget{
					Label{Text: "APPLICATIONS", Font: fontSection(), TextColor: colorTextMuted},
					Label{
						AssignTo:  &a.detail.appsHint,
						Text:      "",
						Font:      fontCaption(),
						TextColor: colorTextMuted,
					},
					HSpacer{},
					PushButton{
						AssignTo:  &a.detail.btnAddApp,
						Text:      "Add...",
						MinSize:   Size{Width: 64},
						OnClicked: a.onAddApps,
					},
					PushButton{
						AssignTo:  &a.detail.btnRemoveApp,
						Text:      "Remove",
						MinSize:   Size{Width: 72},
						OnClicked: a.onRemoveApp,
					},
				},
			},
			ListBox{
				AssignTo:                 &a.detail.appsList,
				Model:                    a.detail.appModel,
				MultiSelection:           true,
				MinSize:                  Size{Height: 84},
				StretchFactor:            1,
				OnSelectedIndexesChanged: func() { a.updatePanelButtons() },
			},
		},
	}
}

// showBlock fills the panel with a block's details, or clears it for nil.
func (d *detailPanel) showBlock(detail *blockDetail) {
	d.current = detail

	if detail == nil {
		d.nameLbl.SetText("No block selected")
		d.summaryLbl.SetText("Select a block on the left to see what it blocks.")
		d.lockNotice.SetVisible(false)
		d.sitesHint.SetText("")
		d.appsHint.SetText("")
		d.siteModel.setItems(nil)
		d.appModel.setItems(nil)
		d.app.updatePanelButtons()
		return
	}

	d.nameLbl.SetText(detail.Name)

	d.siteModel.setItems(detail.Sites)
	d.appModel.setItems(detail.Apps)

	d.sitesHint.SetText(fmt.Sprintf("(%d)", len(detail.Sites)))
	d.appsHint.SetText(fmt.Sprintf("(%d)", len(detail.Apps)))

	switch {
	case detail.Locked:
		d.summaryLbl.SetText(fmt.Sprintf("Active and locked - %d characters to unlock.", detail.LockChars))
		d.lockNotice.SetText("Locked: unlock it first to change the websites or applications.")
		d.lockNotice.SetVisible(true)
	case detail.Active:
		d.summaryLbl.SetText("Active. Changes apply immediately.")
		d.lockNotice.SetVisible(false)
	default:
		d.summaryLbl.SetText("Inactive - not blocking anything right now.")
		d.lockNotice.SetVisible(false)
	}

	d.app.updatePanelButtons()
}

// --------------------------------------------------------------------------
// Actions
// --------------------------------------------------------------------------

// onAddSites opens the website picker and writes the chosen domains.
func (a *app) onAddSites() {
	detail := a.detail.current
	if detail == nil {
		return
	}

	if !detail.editable() {
		a.refuseEdit(detail)
		return
	}

	selected, ok := a.runWebsitePicker(a.mw, nil)
	if !ok || len(selected) == 0 {
		return
	}

	// The picker already normalised the domains; normalise once more so the
	// guarantee holds even if a future caller passes raw text.
	domains := make([]string, 0, len(selected))
	existing := make(map[string]bool, len(detail.Sites))
	for _, site := range detail.Sites {
		existing[site] = true
	}
	for _, domain := range selected {
		normalized := blocker.NormalizarDominio(domain)
		if normalized == "" || existing[normalized] {
			continue
		}
		domains = append(domains, normalized)
	}

	if len(domains) == 0 {
		a.setStatus("Those websites are already in the block.")
		return
	}

	if err := a.database.AddSites(detail.Name, domains); err != nil {
		a.refuseWithError("Cannot add websites", detail.Name, err)
		return
	}

	if err := a.afterEdit(detail.Name); err != nil {
		a.error("Websites added, but updating the protection layers failed", err)
		return
	}

	a.setStatusOK(fmt.Sprintf("Added %d website(s) to %q.", len(domains), detail.Name))
}

// onRemoveSite removes the highlighted websites from the block.
func (a *app) onRemoveSite() {
	detail := a.detail.current
	if detail == nil {
		return
	}

	if !detail.editable() {
		a.refuseEdit(detail)
		return
	}

	indexes := a.detail.sitesList.SelectedIndexes()
	if len(indexes) == 0 {
		a.setStatus("Select one or more websites to remove.")
		return
	}

	domains := make([]string, 0, len(indexes))
	for _, index := range indexes {
		if index >= 0 && index < len(detail.Sites) {
			domains = append(domains, detail.Sites[index])
		}
	}

	if len(domains) == 0 {
		return
	}

	if err := a.database.RemoveSites(detail.Name, domains); err != nil {
		a.refuseWithError("Cannot remove websites", detail.Name, err)
		return
	}

	if err := a.afterEdit(detail.Name); err != nil {
		a.error("Websites removed, but updating the protection layers failed", err)
		return
	}

	a.setStatusOK(fmt.Sprintf("Removed %d website(s) from %q.", len(domains), detail.Name))
}

// onAddApps opens the application picker and writes the chosen process names.
func (a *app) onAddApps() {
	detail := a.detail.current
	if detail == nil {
		return
	}

	if !detail.editable() {
		a.refuseEdit(detail)
		return
	}

	selected, ok := a.runAppPicker(a.mw, nil)
	if !ok || len(selected) == 0 {
		return
	}

	existing := make(map[string]bool, len(detail.Apps))
	for _, app := range detail.Apps {
		existing[app] = true
	}

	names := make([]string, 0, len(selected))
	for _, name := range selected {
		if existing[name] {
			continue
		}
		names = append(names, name)
	}

	if len(names) == 0 {
		a.setStatus("Those applications are already in the block.")
		return
	}

	if err := a.database.AddApps(detail.Name, names); err != nil {
		a.refuseWithError("Cannot add applications", detail.Name, err)
		return
	}

	if err := a.afterEdit(detail.Name); err != nil {
		a.error("Applications added, but updating the protection layers failed", err)
		return
	}

	a.setStatusOK(fmt.Sprintf("Added %d application(s) to %q.", len(names), detail.Name))
}

// onRemoveApp removes the highlighted applications from the block.
func (a *app) onRemoveApp() {
	detail := a.detail.current
	if detail == nil {
		return
	}

	if !detail.editable() {
		a.refuseEdit(detail)
		return
	}

	indexes := a.detail.appsList.SelectedIndexes()
	if len(indexes) == 0 {
		a.setStatus("Select one or more applications to remove.")
		return
	}

	names := make([]string, 0, len(indexes))
	for _, index := range indexes {
		if index >= 0 && index < len(detail.Apps) {
			names = append(names, detail.Apps[index])
		}
	}

	if len(names) == 0 {
		return
	}

	if err := a.database.RemoveApps(detail.Name, names); err != nil {
		a.refuseWithError("Cannot remove applications", detail.Name, err)
		return
	}

	if err := a.afterEdit(detail.Name); err != nil {
		a.error("Applications removed, but updating the protection layers failed", err)
		return
	}

	a.setStatusOK(fmt.Sprintf("Removed %d application(s) from %q.", len(names), detail.Name))
}

// afterEdit re-reads the block and, when it is active, pushes the new set of
// domains and apps to the system layers.
//
// Mirrors the CLI exactly: only an active block needs a re-apply, because the
// layers are the union of every active block and an inactive block contributes
// nothing.
func (a *app) afterEdit(blockName string) error {
	active, err := a.database.IsBlockActive(blockName)
	if err != nil {
		return err
	}

	reloaded := a.reload()

	if !active {
		return nil
	}

	// A block that lost its last site and app would stay "active" while blocking
	// nothing, and the daemon would keep re-applying it. Deactivate it, exactly
	// like the CLI does after a remove.
	if reloaded != nil && len(reloaded.Sites) == 0 && len(reloaded.Apps) == 0 {
		if err := a.database.DeactivateBlock(blockName); err != nil {
			return err
		}
		a.reload()
		a.setStatusOK(fmt.Sprintf("Block %q is now empty and was deactivated.", blockName))
		return nil
	}

	return a.applyLayers()
}

// refuseEdit explains why a locked block cannot be edited.
func (a *app) refuseEdit(detail *blockDetail) {
	walk.MsgBox(a.mw, "Block is locked",
		fmt.Sprintf("Block %q is active and locked.\n\nUnlock it first: use \"Unlock\" and complete the typing challenge.", detail.Name),
		walk.MsgBoxIconWarning)

	a.setStatusWarning(fmt.Sprintf("Block %q is locked. Unlock it first to edit.", detail.Name))
}

// refuseWithError surfaces a database error and, when the failure is a lock
// refusal, adds the "unlock it first" explanation.
//
// The enforcement code is being hardened at the database layer, so the GUI must
// not assume a write succeeded just because the buttons were enabled: it reports
// whatever came back.
func (a *app) refuseWithError(title, blockName string, err error) {
	message := err.Error()

	// The database speaks Portuguese. Rather than show a raw foreign string in an
	// English UI, detect the lock case and give the user the actionable sentence;
	// anything else is shown verbatim so a real bug is not masked.
	if a.databaseLocked(blockName) {
		message = fmt.Sprintf(
			"Block %q is locked, so it cannot be changed.\n\nUnlock it first, then try again.",
			blockName)
	}

	walk.MsgBox(a.mw, title, message, walk.MsgBoxIconWarning)
	a.setStatusError(fmt.Sprintf("%s: %v", title, err))
}

// databaseLocked reports whether a block is locked right now, ignoring errors
// (an unreadable state must not hide the original problem).
func (a *app) databaseLocked(blockName string) bool {
	locked, err := a.database.IsBlockLocked(blockName)
	if err != nil {
		return false
	}
	return locked
}

// --------------------------------------------------------------------------
// List model
// --------------------------------------------------------------------------

// stringListModel is a minimal walk.ListModel over a []string.
//
// A custom model (rather than a bare []string) lets the panel replace the
// contents in place with ItemsReset, instead of re-creating the widget and
// stealing focus on every refresh.
type stringListModel struct {
	walk.ListModelBase
	items []string
}

// setItems replaces the contents and repaints.
func (m *stringListModel) setItems(items []string) {
	m.items = items
	m.PublishItemsReset()
}

// ItemCount implements walk.ListModel.
func (m *stringListModel) ItemCount() int { return len(m.items) }

// Value implements walk.ListModel.
func (m *stringListModel) Value(index int) interface{} {
	if index < 0 || index >= len(m.items) {
		return ""
	}
	return m.items[index]
}
