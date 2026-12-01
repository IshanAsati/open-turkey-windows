//go:build windows

// picker_web.go — the website picker dialog.
//
// WHAT IT DOES
// Offers a curated, categorised list of common distractions with checkboxes,
// plus a free-text box for any other domain. Every domain leaving this dialog
// has been through catalog.NormalizeDomain (a direct call to
// blocker.NormalizarDominio), so the value written to the database always
// matches what the enforcement layers compare against.
package gui

import (
	"strings"

	"github.com/brunodcdo/open-turkey/internal/catalog"
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// runWebsitePicker shows the website picker on top of owner.
//
// preSelected domains are ticked on open. The bool is false when the user
// cancels; nothing should be written in that case.
func (a *app) runWebsitePicker(owner walk.Form, preSelected []string) ([]string, bool) {
	// Build the rows in category order so the list reads as a catalogue rather
	// than an alphabetical dump. The Category column carries the heading, which
	// keeps the widget a single sortable table instead of six nested composites.
	grouped := catalog.SitesByCategory()

	items := make([]checkItem, 0, len(catalog.CuratedSites()))
	for _, category := range catalog.SiteCategories() {
		for _, site := range grouped[category] {
			items = append(items, checkItem{
				key:       site.Domain,
				primary:   site.Display,
				secondary: category,
				detail:    site.Domain,
			})
		}
	}

	model := newCheckModel(items)

	var dlg *walk.Dialog
	var search *walk.LineEdit
	var custom *walk.LineEdit
	var table *walk.TableView
	var summary *walk.Label
	var customHint *walk.Label
	var btnAdd, btnCancel *walk.PushButton

	confirmed := false

	// customDomains collects domains typed into the free-text box, normalised.
	// They are added to the result on top of the ticked rows, and also shown in
	// the hint line so the user can see exactly what the canonical form is.
	customDomains := make([]string, 0, 4)
	customSeen := make(map[string]bool)

	// pre-tick the entries that already belong to the block under edit
	pre := make([]string, 0, len(preSelected))
	for _, domain := range preSelected {
		normalized := catalog.NormalizeDomain(domain)
		if normalized == "" {
			continue
		}
		pre = append(pre, normalized)
	}
	model.setCheckedKeys(pre)

	updateSummary := func() {
		n := model.checkedCount() + len(customDomains)
		summary.SetText(countLabel(n, "site", "sites"))
		btnAdd.SetEnabled(n > 0)
	}

	var addCustom func()
	addCustom = func() {
		raw := custom.Text()
		if strings.TrimSpace(raw) == "" {
			return
		}

		normalized := catalog.NormalizeDomain(raw)
		if normalized == "" {
			customHint.SetText("That does not look like a domain. Example: example.com")
			customHint.SetTextColor(colorDanger)
			return
		}

		if !customSeen[normalized] {
			customSeen[normalized] = true
			customDomains = append(customDomains, normalized)
		}

		custom.SetText("")

		if len(customDomains) == 1 {
			customHint.SetText("Will also block: " + normalized)
		} else {
			list := make([]string, 0, len(customDomains))
			list = append(list, customDomains...)
			customHint.SetText("Will also block: " + strings.Join(list, ", "))
		}
		customHint.SetTextColor(colorTextMuted)

		updateSummary()
	}

	d := Dialog{
		AssignTo:      &dlg,
		Title:         "Add websites",
		Size:          Size{Width: 760, Height: 620},
		MinSize:       Size{Width: 660, Height: 520},
		Layout:        VBox{Margins: Margins{Left: spaceL, Top: spaceL, Right: spaceL, Bottom: spaceL}, Spacing: spaceM},
		DefaultButton: &btnAdd,
		CancelButton:  &btnCancel,
		Children: []Widget{
			// Header
			Label{
				Text: "Choose the websites to block",
				Font: fontTitle(),
			},
			Label{
				Text:      "Tick the sites you want blocked. Domains are normalised before saving: no \"www.\", no paths, lower case.",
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
						CueBanner: "Filter by site or category...",
						OnTextChanged: func() {
							model.setFilter(search.Text())
						},
					},
					PushButton{
						Text: "Clear",
						OnClicked: func() {
							search.SetText("")
							model.setFilter("")
						},
					},
				},
			},

			// Site table
			TableView{
				AssignTo:            &table,
				Model:               model,
				CheckBoxes:          true,
				MultiSelection:      true,
				AlternatingRowBG:    true,
				ColumnsOrderable:    false,
				LastColumnStretched: true,
				CustomRowHeight:     28,
				Columns: []TableViewColumn{
					{Title: "Website", Width: 240},
					{Title: "Category", Width: 160},
					{Title: "Domain", Width: 240},
				},
				OnItemActivated: func() {
					if idx := table.CurrentIndex(); idx >= 0 {
						_ = model.SetChecked(idx, !model.Checked(idx))
						table.Invalidate()
						updateSummary()
					}
				},
				StyleCell: checkModelStyler(model, 2),
			},

			// Custom domain row
			Composite{
				Layout: HBox{MarginsZero: true, Spacing: spaceS},
				Children: []Widget{
					Label{Text: "Add a domain:", Font: fontBody()},
					LineEdit{
						AssignTo:  &custom,
						CueBanner: "example.com",
						OnKeyPress: func(key walk.Key) {
							if key == walk.KeyReturn {
								addCustom()
							}
						},
					},
					PushButton{
						Text:      "Add",
						MinSize:   Size{Width: 72},
						OnClicked: addCustom,
					},
				},
			},
			Label{
				AssignTo:  &customHint,
				Text:      "Custom domains are added in addition to the ticked rows.",
				Font:      fontCaption(),
				TextColor: colorTextMuted,
			},

			// Footer
			Composite{
				Layout: HBox{MarginsZero: true, Spacing: spaceS},
				Children: []Widget{
					Label{
						AssignTo:  &summary,
						Text:      "0 sites selected",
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
							// A half-typed domain in the free-text box would
							// otherwise be silently dropped; pick it up first.
							addCustom()
							confirmed = true
							dlg.Accept()
						},
					},
				},
			},
		},
	}

	if err := d.Create(owner); err != nil {
		a.error("Cannot open the website picker", err)
		return nil, false
	}

	updateSummary()

	dlg.Run()

	if !confirmed {
		return nil, false
	}

	result := make([]string, 0, len(customDomains)+8)
	result = append(result, model.checkedKeys()...)
	result = append(result, customDomains...)

	return dedupeStrings(result), true
}

// dedupeStrings removes duplicates while keeping the first occurrence order.
//
// The website picker needs this because a curated row and a hand-typed domain
// can name the same host; writing it twice would make RemoveSites report a
// "not found" on the second copy.
func dedupeStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))

	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}

	return out
}
