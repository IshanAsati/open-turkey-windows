//go:build windows

// gui.go — the Open Turkey main window for Windows.
//
// WHY A GUI AT ALL
// The CLI is fine if you live in a terminal, but most Windows users never open
// one. Without a window the application is simply not usable for them — and a
// blocker nobody uses blocks nothing.
//
// ARCHITECTURAL RULE: THE GUI IS A THIN SHELL.
// It owns no business logic. Every state change goes through the same internal/db
// calls the CLI uses, and every system change goes through the same internal/
// blocker layers, in the same order. That is the only way to keep the two front
// ends from drifting apart. The one place the GUI adds behaviour of its own is
// presentation: colours, spacing, the pickers and the status strip.
//
// SAFETY RULES, IDENTICAL TO THE CLI:
//   - A locked block cannot be stopped by the "Stop" button. Only "Unlock",
//     which requires solving the typing challenge, can deactivate it.
//   - A locked block cannot be edited either; the window says so, and the
//     database remains the final authority, so any error it returns is surfaced
//     rather than swallowed.
//   - The window never offers a shortcut to `cleanup` or to editing the database.
//
// LAYOUT
//
//	+-----------------------------------------------------------------+
//	| mark  Open Turkey / tagline                    [n active][n locked]|
//	+-----------------------------------------------------------------+
//	|  BLOCKS (card)                        |  DETAIL (card)            |
//	|  table of blocks + action bar         |  selected block,          |
//	|                                       |  its websites and apps    |
//	+-----------------------------------------------------------------+
//	| * status message                                                  |
//	+-----------------------------------------------------------------+
//
// Everything visual (palette, spacing, pills, brand mark) lives in theme.go.
package gui

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/brunodcdo/open-turkey/internal/blocker"
	"github.com/brunodcdo/open-turkey/internal/db"
	"github.com/brunodcdo/open-turkey/internal/lock"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// Run opens the main window and returns when the user closes it.
func Run() error {
	// The database lives in %ProgramData%\open-turkey, which the installer
	// creates with a restricted ACL. Creating it here as well makes a
	// development build work on a machine where install.ps1 has not run; the
	// directory ends up writable by administrators only, which is the point.
	if err := os.MkdirAll(filepath.Dir(db.DefaultDBPath), 0o755); err != nil {
		return fmt.Errorf("cannot create the database directory: %w", err)
	}

	database, err := db.OpenDB(db.DefaultDBPath)
	if err != nil {
		return fmt.Errorf("cannot open the database: %w", err)
	}
	defer database.Close()

	a := &app{database: database}

	return a.buildAndRun()
}

// app holds the window state between interactions.
type app struct {
	database *db.DB

	mw     *walk.MainWindow
	table  *walk.TableView
	model  *blockModel
	detail *detailPanel

	// header counters
	activePill *statusPill
	lockPill   *statusPill

	// status strip
	dot       *statusDot
	statusLbl *walk.Label

	// summary above the table
	countsLbl *walk.Label
	emptyLbl  *walk.Label

	// action buttons
	btnNew     *walk.PushButton
	btnStart   *walk.PushButton
	btnStop    *walk.PushButton
	btnUnlock  *walk.PushButton
	btnRefresh *walk.PushButton
	btnDelete  *walk.PushButton

	// pillFont is the bold small font used inside the header pills.
	pillFont *walk.Font

	// selectedName survives a reload so a refresh does not jump to row 0.
	selectedName string
}

// buildAndRun assembles the window and runs its message loop.
func (a *app) buildAndRun() error {
	a.model = &blockModel{}

	a.activePill = newStatusPill("0 active", colorTextMuted, colorSurfaceAlt, 92, 24)
	a.lockPill = newStatusPill("0 locked", colorTextMuted, colorSurfaceAlt, 92, 24)
	a.dot = newStatusDot(colorTextMuted, 9)

	if font, err := walk.NewFont(fontFamily, 8, walk.FontBold); err == nil {
		a.pillFont = font
		a.activePill.SetFont(font)
		a.lockPill.SetFont(font)
	}

	mark := newBrandMark(32)

	mw := MainWindow{
		AssignTo:   &a.mw,
		Title:      "Open Turkey - productivity blocker",
		Background: bgBackground(),
		Font:       Font{Family: fontFamily, PointSize: 9},
		MinSize:    Size{Width: 1000, Height: 660},
		Size:       Size{Width: 1180, Height: 780},
		Layout:     VBox{MarginsZero: true, SpacingZero: true},
		Children: []Widget{
			a.buildHeader(mark),
			newRule(colorBorder).widget(),
			a.buildBody(),
			a.buildStatusStrip(),
		},
	}

	if err := mw.Create(); err != nil {
		return err
	}

	// Table appearance that is only reachable through setters.
	if err := tableTheme(a.table); err != nil {
		a.setStatusWarning("Could not fully apply the table theme: " + err.Error())
	}

	a.table.SizeChanged().Attach(a.resizeColumns)

	// Reload on open and whenever the window regains focus: the daemon or the
	// CLI may have changed the state while the window was in the background.
	a.mw.Starting().Attach(func() {
		a.reload()
		a.resizeColumns()
	})
	a.mw.Activating().Attach(func() { a.reload() })

	a.mw.Run()

	return nil
}

// buildHeader is the brand row at the top of the window.
//
// The height is capped because a custom-painted child (the status pills) is a
// greedy layout item, which would otherwise make the whole header absorb a share
// of any extra window height and leave a large gap under the tagline.
func (a *app) buildHeader(mark *brandMark) Composite {
	return Composite{
		Background: bgSurface(),
		MaxSize:    Size{Height: 84},
		Layout: VBox{
			Margins: Margins{Left: outerMargin, Top: spaceL, Right: outerMargin, Bottom: spaceM},
			Spacing: spaceXS,
		},
		Children: []Widget{
			Composite{
				Layout: HBox{MarginsZero: true, Spacing: spaceM},
				Children: []Widget{
					mark.widget(),
					Composite{
						Layout: VBox{MarginsZero: true, SpacingZero: true},
						Children: []Widget{
							Label{
								Text:      "Open Turkey",
								Font:      fontTitle(),
								TextColor: colorText,
							},
							Label{
								Text:      "Keep distracting websites and applications out of reach on this PC.",
								Font:      fontCaption(),
								TextColor: colorTextMuted,
							},
						},
					},
					HSpacer{},
					a.activePill.widget(),
					hspace(spaceS),
					a.lockPill.widget(),
				},
			},
		},
	}
}
// buildBody is the two-card area: block list on the left, detail on the right.
func (a *app) buildBody() Composite {
	return Composite{
		Background: bgBackground(),
		Layout: VBox{
			Margins:     Margins{Left: outerMargin, Top: spaceL, Right: outerMargin, Bottom: spaceM},
			SpacingZero: true,
		},
		StretchFactor: 1,
		Children: []Widget{
			Composite{
				Layout:        HBox{MarginsZero: true, Spacing: spaceL},
				StretchFactor: 1,
				Children: []Widget{
					a.buildListCard(),
					a.buildDetailCard(),
				},
			},
		},
	}
}

// buildListCard is the left card: the block table plus its action bar.
func (a *app) buildListCard() Composite {
	return outlinedCard(
		VBox{
			Margins: Margins{Left: spaceL, Top: spaceL, Right: spaceL, Bottom: spaceM},
			Spacing: spaceS,
		},
		[]Widget{
			Composite{
				Layout: HBox{MarginsZero: true, Spacing: spaceS},
				Children: []Widget{
					Label{Text: "BLOCKS", Font: fontSection(), TextColor: colorTextMuted},
					HSpacer{},
					Label{
						AssignTo:  &a.countsLbl,
						Text:      "",
						Font:      fontCaption(),
						TextColor: colorTextMuted,
					},
				},
			},

			Label{
				AssignTo:  &a.emptyLbl,
				Text:      "No blocks yet. Use \"+ New block\" below to create your first one.",
				Font:      fontCaption(),
				TextColor: colorTextMuted,
				Visible:   false,
			},

			TableView{
				AssignTo:           &a.table,
				Model:              a.model,
				MultiSelection:     false,
				AlternatingRowBG:   false,
				ColumnsOrderable:   false,
				CustomRowHeight:    30,
				CustomHeaderHeight: 28,
				MinSize:            Size{Height: 220},
				StretchFactor:      1,
				Columns: []TableViewColumn{
					{Title: "Block", Width: 220},
					{Title: "Status", Width: 96},
					{Title: "Protection", Width: 110},
					{Title: "Sites", Width: 62, Alignment: AlignFar},
					{Title: "Apps", Width: 62, Alignment: AlignFar},
				},
				OnCurrentIndexChanged: func() { a.refreshSelection() },
				OnItemActivated:       func() { a.refreshSelection() },
				StyleCell:             statusCellStyler(a.model),
			},

			vspace(spaceXS),
			newRule(colorBorder).widget(),
			vspace(spaceXS),

			Composite{
				Layout: HBox{MarginsZero: true, Spacing: spaceS},
				Children: []Widget{
					PushButton{
						AssignTo:  &a.btnNew,
						Text:      "+ &New block",
						MinSize:   Size{Width: 116},
						OnClicked: a.onCreate,
					},
					PushButton{
						AssignTo:  &a.btnRefresh,
						Text:      "&Refresh",
						MinSize:   Size{Width: 88},
						OnClicked: func() {
							a.reload()
							a.setStatus("Refreshed from the database.")
						},
					},
					HSpacer{},
					PushButton{
						AssignTo:  &a.btnStop,
						Text:      "S&top",
						MinSize:   Size{Width: 84},
						OnClicked: a.onStop,
					},
					PushButton{
						AssignTo:  &a.btnStart,
						Text:      "St&art",
						MinSize:   Size{Width: 84},
						Font:      fontBodyBold(),
						OnClicked: a.onStart,
					},
					PushButton{
						AssignTo:  &a.btnUnlock,
						Text:      "&Unlock",
						MinSize:   Size{Width: 88},
						OnClicked: a.onUnlock,
					},
				},
			},
		},
	)
}

// buildDetailCard is the right card: the selected block's contents.
func (a *app) buildDetailCard() Composite {
	panel := a.buildDetailPanel()

	return outlinedCardFixed(
		380,
		VBox{
			Margins: Margins{Left: spaceL, Top: spaceL, Right: spaceL, Bottom: spaceM},
			Spacing: spaceS,
		},
		[]Widget{
			Composite{
				Layout: HBox{MarginsZero: true, Spacing: spaceS},
				Children: []Widget{
					Label{Text: "DETAIL", Font: fontSection(), TextColor: colorTextMuted},
					HSpacer{},
					PushButton{
						AssignTo:  &a.btnDelete,
						Text:      "Delete block",
						MinSize:   Size{Width: 96},
						OnClicked: a.onDelete,
					},
				},
			},
			newRule(colorBorder).widget(),
			panel,
		},
	)
}

// buildStatusStrip is the bottom strip: a severity dot plus the last message.
//
// Like the header, the height is capped so the strip stays a thin band instead
// of absorbing leftover window height.
func (a *app) buildStatusStrip() Composite {
	return Composite{
		Background: bgSurfaceAlt(),
		MaxSize:    Size{Height: 40},
		Layout: VBox{
			Margins: Margins{Left: outerMargin, Top: 0, Right: outerMargin, Bottom: 0},
			Spacing: spaceXS,
		},
		Children: []Widget{
			newRuleOnAlt(colorBorder).widget(),
			Composite{
				Layout: HBox{MarginsZero: true, Spacing: spaceS},
				Children: []Widget{
					a.dot.widget(),
					Label{
						AssignTo:  &a.statusLbl,
						Text:      "Ready.",
						Font:      fontCaption(),
						TextColor: colorText,
					},
				},
			},
		},
	}
}

// --------------------------------------------------------------------------
// Card helpers
// --------------------------------------------------------------------------

// outlinedCard draws a hairline card out of two composites: a border-coloured
// parent with a 1-unit margin, holding a surface-coloured child. walk composites
// have no corner radius and WS_BORDER draws a hard 3D frame, so this ring is the
// cleanest way to get a flat modern card from native controls.
func outlinedCard(layout Layout, children []Widget) Composite {
	return Composite{
		Background:    SolidColorBrush{Color: colorBorder},
		Layout:        VBox{Margins: Margins{Left: 1, Top: 1, Right: 1, Bottom: 1}, SpacingZero: true},
		StretchFactor: 1,
		Children: []Widget{
			Composite{
				Background:    bgSurface(),
				Layout:        layout,
				StretchFactor: 1,
				Children:      children,
			},
		},
	}
}

// outlinedCardFixed is outlinedCard with a fixed width, used for the detail
// column so it never competes with the table for horizontal space.
func outlinedCardFixed(width int, layout Layout, children []Widget) Composite {
	return Composite{
		Background:    SolidColorBrush{Color: colorBorder},
		MinSize:       Size{Width: width},
		MaxSize:       Size{Width: width},
		StretchFactor: 1,
		Layout:        VBox{Margins: Margins{Left: 1, Top: 1, Right: 1, Bottom: 1}, SpacingZero: true},
		Children: []Widget{
			Composite{
				Background:    bgSurface(),
				Layout:        layout,
				StretchFactor: 1,
				Children:      children,
			},
		},
	}
}

// --------------------------------------------------------------------------
// Reload and selection
// --------------------------------------------------------------------------

// reload re-reads every block and refreshes the whole window.
//
// It returns the detail of the block that ended up selected (nil when there is
// none), which callers use to decide whether a follow-up action is needed.
func (a *app) reload() *blockDetail {
	blocks, err := a.database.ListBlocks()
	if err != nil {
		a.setStatusError("Cannot read the block list: " + err.Error())
		return nil
	}

	rows := make([]blockRow, 0, len(blocks))
	activeCount := 0
	lockedCount := 0

	for _, b := range blocks {
		detail, err := a.database.GetBlock(b.Name)
		if err != nil {
			// A block that vanished between the two queries is not worth
			// interrupting the refresh for.
			continue
		}

		if detail.Active {
			activeCount++
		}
		if detail.Locked {
			lockedCount++
		}

		rows = append(rows, blockRow{
			Name:      b.Name,
			Active:    detail.Active,
			Locked:    detail.Locked,
			LockChars: detail.LockChars,
			SiteCount: b.SiteCount,
			AppCount:  b.AppCount,
		})
	}

	a.model.setRows(rows)

	// Restore the previous selection by name, falling back to the first row.
	target := -1
	if a.selectedName != "" {
		for i, r := range rows {
			if r.Name == a.selectedName {
				target = i
				break
			}
		}
	}
	if target < 0 && len(rows) > 0 {
		target = 0
	}

	if target >= 0 {
		if a.table.CurrentIndex() != target {
			_ = a.table.SetCurrentIndex(target)
		} else {
			// Same row: no index-change event will fire, so refresh explicitly.
			a.refreshSelection()
		}
	} else {
		a.selectedName = ""
		a.refreshSelection()
	}

	a.updateHeaderPills(activeCount, lockedCount)
	a.emptyLbl.SetVisible(len(rows) == 0)

	if len(rows) == 0 {
		a.countsLbl.SetText("")
	} else {
		a.countsLbl.SetText(fmt.Sprintf("%d blocks  |  %d active  |  %d locked",
			len(rows), activeCount, lockedCount))
	}

	return a.detail.current
}

// refreshSelection re-reads the selected block and repaints the detail panel.
func (a *app) refreshSelection() {
	row, ok := a.model.row(a.table.CurrentIndex())
	if !ok {
		a.selectedName = ""
		a.detail.showBlock(nil)
		return
	}

	a.selectedName = row.Name

	detail, err := a.database.GetBlock(row.Name)
	if err != nil {
		a.setStatusError("Cannot read the selected block: " + err.Error())
		a.detail.showBlock(nil)
		return
	}

	a.detail.showBlock(&blockDetail{
		Name:      detail.Name,
		Sites:     detail.Sites,
		Apps:      detail.Apps,
		Active:    detail.Active,
		Locked:    detail.Locked,
		LockChars: detail.LockChars,
	})

	a.resizeColumns()
}

// updateButtons enables only the actions that are valid for the selection.
//
// This is the visual translation of the CLI's rules: a locked block cannot be
// stopped, an inactive block cannot be stopped or unlocked, and a locked block
// cannot be edited.
func (a *app) updateButtons() {
	detail := a.detail.current

	if detail == nil {
		for _, b := range []*walk.PushButton{a.btnStart, a.btnStop, a.btnUnlock, a.btnDelete} {
			if b != nil {
				b.SetEnabled(false)
			}
		}
		return
	}

	editable := detail.editable()

	a.btnStart.SetEnabled(!detail.Active)
	a.btnStop.SetEnabled(detail.Active && !detail.Locked)
	a.btnUnlock.SetEnabled(detail.Active && detail.Locked)
	a.btnDelete.SetEnabled(!detail.Active)

	a.detail.btnAddSite.SetEnabled(editable)
	a.detail.btnAddApp.SetEnabled(editable)
	a.detail.btnRemoveSite.SetEnabled(editable)
	a.detail.btnRemoveApp.SetEnabled(editable)
}

// updatePanelButtons is the hook the detail panel calls when its lists change.
func (a *app) updatePanelButtons() {
	a.updateButtons()
}

// updateHeaderPills refreshes the two at-a-glance counters in the header.
func (a *app) updateHeaderPills(active, locked int) {
	if locked > 0 {
		a.lockPill.SetColors(colorWarning, colorWarningBg)
	} else {
		a.lockPill.SetColors(colorTextMuted, colorSurfaceAlt)
	}
	a.lockPill.SetText(fmt.Sprintf("%d locked", locked))

	if active > 0 {
		a.activePill.SetColors(colorSuccess, colorSuccessBg)
	} else {
		a.activePill.SetColors(colorTextMuted, colorSurfaceAlt)
	}
	a.activePill.SetText(fmt.Sprintf("%d active", active))
}

// resizeColumns keeps the "Block" column filling the leftover width, so the
// numeric columns stay flush against the card's right edge.
func (a *app) resizeColumns() {
	if a.table == nil {
		return
	}

	const fixedWidths = 96 + 110 + 62 + 62

	// ClientBounds is in 1/96" units, matching TableViewColumn widths.
	available := a.table.ClientBounds().Width - fixedWidths - 8
	if available < 120 {
		available = 120
	}

	if columns := a.table.Columns(); columns.Len() > 0 {
		if col := columns.At(0); col.Width() != available {
			_ = col.SetWidth(available)
		}
	}
}

// --------------------------------------------------------------------------
// Actions: block lifecycle
// --------------------------------------------------------------------------

// onStart activates the selected block after asking whether to lock it.
func (a *app) onStart() {
	detail := a.detail.current
	if detail == nil {
		return
	}

	if len(detail.Sites) == 0 && len(detail.Apps) == 0 {
		walk.MsgBox(a.mw, "Block is empty",
			fmt.Sprintf("Block %q has no websites or applications yet.\n\nAdd some first, then start it.", detail.Name),
			walk.MsgBoxIconInformation)
		a.setStatusWarning("Add at least one website or application before starting the block.")
		return
	}

	useLock, ok := a.askLock()
	if !ok {
		return
	}

	lockChars := 0
	if useLock {
		lockChars = lock.DefaultLockChars
	}

	if err := a.database.ActivateBlock(detail.Name, useLock, lockChars); err != nil {
		a.error("Cannot start the block", err)
		return
	}

	// The block is committed in the database at this point. A failure to apply
	// the system layers is reported but does not undo it: the daemon retries.
	if err := a.applyLayers(); err != nil {
		a.error("The block is active, but applying the protection layers failed", err)
	} else if useLock {
		a.setStatusOK(fmt.Sprintf("Block %q started and locked: %d characters to unlock.", detail.Name, lockChars))
	} else {
		a.setStatusOK(fmt.Sprintf("Block %q started.", detail.Name))
	}

	a.reload()
}

// onStop deactivates the selected block, refusing when it is locked.
func (a *app) onStop() {
	detail := a.detail.current
	if detail == nil {
		return
	}

	locked, err := a.database.IsBlockLocked(detail.Name)
	if err != nil {
		a.error("Cannot check the lock state", err)
		return
	}

	// Deliberate redundancy: the button is already disabled in this case.
	// Checking again means the rule holds even if the UI changes.
	if locked {
		walk.MsgBox(a.mw, "Block is locked",
			fmt.Sprintf("Block %q is locked.\n\nUse \"Unlock\" and complete the typing challenge.", detail.Name),
			walk.MsgBoxIconWarning)
		a.setStatusWarning(fmt.Sprintf("Block %q is locked. Unlock it instead.", detail.Name))
		return
	}

	if err := a.database.DeactivateBlock(detail.Name); err != nil {
		a.error("Cannot stop the block", err)
		return
	}

	if err := a.applyOrRemoveLayers(); err != nil {
		a.error("The block stopped, but updating the protection layers failed", err)
	} else {
		a.setStatusOK(fmt.Sprintf("Block %q stopped.", detail.Name))
	}

	a.reload()
}

// onUnlock runs the typing challenge and, on success, deactivates the block.
func (a *app) onUnlock() {
	detail := a.detail.current
	if detail == nil {
		return
	}

	if !detail.Locked {
		walk.MsgBox(a.mw, "Not locked",
			fmt.Sprintf("Block %q is not locked. Use \"Stop\" to deactivate it.", detail.Name),
			walk.MsgBoxIconInformation)
		return
	}

	solved, err := a.runChallengeDialog(a.mw, detail.Name, detail.LockChars)
	if err != nil {
		a.error("Cannot run the unlock challenge", err)
		return
	}

	if !solved {
		a.setStatusWarning("Unlock cancelled. The block remains active and locked.")
		return
	}

	if err := a.database.DeactivateBlock(detail.Name); err != nil {
		a.error("Cannot deactivate the block", err)
		return
	}

	if err := a.applyOrRemoveLayers(); err != nil {
		a.error("The block was unlocked, but updating the protection layers failed", err)
	} else {
		a.setStatusOK(fmt.Sprintf("Block %q unlocked and deactivated.", detail.Name))
	}

	a.reload()
}

// --------------------------------------------------------------------------
// Actions: blocks
// --------------------------------------------------------------------------

// onCreate asks for a name, then optionally opens the pickers straight away.
func (a *app) onCreate() {
	name, addSites, addApps, ok := a.runCreateDialog()
	if !ok {
		return
	}

	if err := a.database.CreateBlock(name); err != nil {
		a.error("Cannot create the block", err)
		return
	}

	a.selectedName = name
	a.reload()

	a.setStatusOK(fmt.Sprintf("Block %q created.", name))

	if addSites {
		a.onAddSites()
	}
	if addApps {
		a.onAddApps()
	}

	if !addSites && !addApps {
		a.setStatus("Block created. Add websites or applications from the detail panel.")
	}
}

// onDelete removes the selected block after a confirmation.
func (a *app) onDelete() {
	detail := a.detail.current
	if detail == nil {
		return
	}

	if detail.Active {
		walk.MsgBox(a.mw, "Block is active",
			fmt.Sprintf("Block %q is active.\n\nStop it before deleting it.", detail.Name),
			walk.MsgBoxIconWarning)
		a.setStatusWarning("Stop the block before deleting it.")
		return
	}

	if walk.MsgBox(a.mw, "Delete block",
		fmt.Sprintf("Delete block %q and its %d website(s) and %d application(s)?\n\nThis cannot be undone.",
			detail.Name, len(detail.Sites), len(detail.Apps)),
		walk.MsgBoxYesNo|walk.MsgBoxIconWarning) != walk.DlgCmdYes {
		return
	}

	if err := a.database.RemoveBlock(detail.Name); err != nil {
		a.refuseWithError("Cannot delete the block", detail.Name, err)
		return
	}

	a.selectedName = ""
	a.reload()
	a.setStatusOK(fmt.Sprintf("Block %q deleted.", detail.Name))
}

// askLock asks whether the block should be activated with the typing lock.
func (a *app) askLock() (bool, bool) {
	res := walk.MsgBox(a.mw, "Start block",
		"Activate this block with the typing lock?\n\n"+
			"Yes  - locked: \"Stop\" is refused and only the typing challenge can unlock it.\n"+
			"No   - unlocked: you can stop it at any time.\n\n"+
			"Choose Yes for the version that survives an impulse.",
		walk.MsgBoxYesNoCancel|walk.MsgBoxIconQuestion)

	switch res {
	case walk.DlgCmdYes:
		return true, true
	case walk.DlgCmdNo:
		return false, true
	default:
		return false, false
	}
}

// --------------------------------------------------------------------------
// System layers
// --------------------------------------------------------------------------

// applyLayers re-applies every layer with the current database state.
func (a *app) applyLayers() error {
	return applyOrRemove(a.database)
}

// applyOrRemoveLayers is the same convergence step under a name that reads
// correctly at the "nothing is active any more" call sites.
func (a *app) applyOrRemoveLayers() error {
	return applyOrRemove(a.database)
}

// applyOrRemove is the convergence used by the CLI and the daemon.
//
// If any block is still active, everything is re-applied with the union of the
// domains and apps. If none is left, the layers are removed. Rebuilding from
// scratch is safer than computing a diff.
func applyOrRemove(database *db.DB) error {
	domains, err := database.GetAllBlockedDomains()
	if err != nil {
		return err
	}

	apps, err := database.GetAllBlockedApps()
	if err != nil {
		return err
	}

	active, err := database.GetActiveBlocks()
	if err != nil {
		return err
	}

	if len(active) == 0 {
		if err := blocker.RemoveHosts(); err != nil {
			return err
		}
		if err := blocker.RemoveFirewall(); err != nil {
			return err
		}
		return blocker.RemoveBrowserPolicies()
	}

	// These may legitimately fail without elevation. Callers surface the error
	// as a status message instead of crashing: the database state is already
	// committed and the daemon will retry.
	if err := blocker.ApplyHosts(domains); err != nil {
		return err
	}
	if err := blocker.ApplyFirewall(domains); err != nil {
		return err
	}
	if err := blocker.ApplyBrowserPolicies(domains); err != nil {
		return err
	}

	if len(apps) > 0 {
		blocker.KillBlocked(apps)
	}

	return nil
}

// --------------------------------------------------------------------------
// Status strip
// --------------------------------------------------------------------------

// setStatus shows a neutral message.
func (a *app) setStatus(msg string) { a.showStatus(msg, colorTextMuted) }

// setStatusOK shows a success message.
func (a *app) setStatusOK(msg string) { a.showStatus(msg, colorSuccess) }

// setStatusWarning shows a warning message.
func (a *app) setStatusWarning(msg string) { a.showStatus(msg, colorWarning) }

// setStatusError shows an error message.
func (a *app) setStatusError(msg string) { a.showStatus(msg, colorDanger) }

// showStatus updates the strip text and its severity dot.
func (a *app) showStatus(msg string, color walk.Color) {
	if a.statusLbl == nil {
		return
	}

	a.statusLbl.SetText(msg)

	if a.dot != nil {
		a.dot.SetColor(color)
	}
}

// error reports a problem in a dialog and mirrors it in the status strip.
func (a *app) error(title string, err error) {
	walk.MsgBox(a.mw, title, err.Error(), walk.MsgBoxIconError)
	a.setStatusError(fmt.Sprintf("%s: %v", title, err))
}
