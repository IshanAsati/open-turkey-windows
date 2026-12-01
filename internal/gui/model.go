//go:build windows

// model.go — the data models behind the block table and the picker tables.
//
// There are two kinds of model here:
//
//   - blockModel backs the main block table. It is a plain read-only
//     walk.TableModel: every change comes from the database and the whole table
//     is reset, which is far simpler than incremental events and cannot drift.
//   - checkModel backs both pickers. It adds a checkbox state on top of the same
//     read-only idea: the state lives in a set keyed by the item's stable name,
//     so filtering the list with the search box never loses a tick.
package gui

import (
	"fmt"
	"strings"

	"github.com/lxn/walk"
)

// --------------------------------------------------------------------------
// Main table
// --------------------------------------------------------------------------

// blockRow is one row of the block table: a block and its current state.
type blockRow struct {
	Name        string
	Active      bool
	Locked      bool
	LockChars   int
	SiteCount   int
	AppCount    int
}

// statusText is the value shown in the Status column.
func (r blockRow) statusText() string {
	if r.Active {
		return "Active"
	}
	return "Inactive"
}

// protectionText is the value shown in the Protection column.
//
// Inactive blocks are "Off" rather than a dash: the placeholder "—" that the
// first version used rendered as mojibake in some Windows fonts, and a word is
// clearer anyway.
func (r blockRow) protectionText() string {
	switch {
	case !r.Active:
		return "Off"
	case r.Locked:
		return "Locked"
	default:
		return "Unlocked"
	}
}

// blockModel adapts a slice of blockRow to walk.TableView.
type blockModel struct {
	walk.TableModelBase
	rows []blockRow
}

// setRows replaces the contents and tells the table to repaint.
func (m *blockModel) setRows(rows []blockRow) {
	m.rows = rows
	m.PublishRowsReset()
}

// RowCount implements walk.TableModel.
func (m *blockModel) RowCount() int {
	return len(m.rows)
}

// Value implements walk.TableModel: the text of each cell.
//
// Column order matches the TableViewColumn list in gui.go:
// 0 Block, 1 Status, 2 Protection, 3 Sites, 4 Apps.
func (m *blockModel) Value(row, col int) interface{} {
	if row < 0 || row >= len(m.rows) {
		return ""
	}

	r := m.rows[row]

	switch col {
	case 0:
		return r.Name
	case 1:
		return r.statusText()
	case 2:
		return r.protectionText()
	case 3:
		return r.SiteCount
	case 4:
		return r.AppCount
	default:
		return ""
	}
}

// row returns the row at index, or false when out of range.
func (m *blockModel) row(index int) (blockRow, bool) {
	if index < 0 || index >= len(m.rows) {
		return blockRow{}, false
	}
	return m.rows[index], true
}

// --------------------------------------------------------------------------
// Picker table
// --------------------------------------------------------------------------

// checkItem is one selectable entry in a picker table.
type checkItem struct {
	// key is the stable identity of the item: a process name for apps, a
	// domain for websites. Ticks are stored against it, not against the row
	// index, so filtering cannot corrupt the selection.
	key string

	// primary, secondary and detail are the three visible columns.
	primary   string
	secondary string
	detail    string

	// running marks live processes / enabled rows worth highlighting.
	running bool
}

// checkModel is a filterable, checkable walk.TableModel.
//
// items holds the full list; rows holds the currently visible subset. The
// ItemChecker implementation maps a visible row back to its key, so the tick
// state follows the item across filter changes.
type checkModel struct {
	walk.TableModelBase

	items  []checkItem
	rows   []checkItem
	filter string
	checks map[string]bool
}

// newCheckModel builds a model from the full item list with every row unticked.
func newCheckModel(items []checkItem) *checkModel {
	m := &checkModel{
		items:  items,
		checks: make(map[string]bool, len(items)),
	}
	m.applyFilter()
	return m
}

// setFilter applies a case-insensitive substring filter and rebuilds the
// visible rows.
func (m *checkModel) setFilter(filter string) {
	m.filter = strings.TrimSpace(strings.ToLower(filter))
	m.applyFilter()
	m.PublishRowsReset()
}

// applyFilter recomputes rows from items and the current filter.
func (m *checkModel) applyFilter() {
	if m.filter == "" {
		m.rows = append(m.rows[:0], m.items...)
		return
	}

	m.rows = m.rows[:0]
	for _, item := range m.items {
		if item.matches(m.filter) {
			m.rows = append(m.rows, item)
		}
	}
}

// matches reports whether the item contains the (already lower-cased) needle in
// any of its visible columns.
func (i checkItem) matches(needle string) bool {
	return strings.Contains(strings.ToLower(i.primary), needle) ||
		strings.Contains(strings.ToLower(i.secondary), needle) ||
		strings.Contains(strings.ToLower(i.detail), needle)
}

// checkedCount returns how many items are ticked, including ticked items that
// the current filter hides.
func (m *checkModel) checkedCount() int {
	n := 0
	for _, checked := range m.checks {
		if checked {
			n++
		}
	}
	return n
}

// checkedKeys returns the ticked keys in item order, which is the order the
// picker shows them in and therefore the order the user expects.
func (m *checkModel) checkedKeys() []string {
	keys := make([]string, 0, len(m.checks))
	for _, item := range m.items {
		if m.checks[item.key] {
			keys = append(keys, item.key)
		}
	}
	return keys
}

// setCheckedKeys ticks exactly the given keys and clears everything else.
func (m *checkModel) setCheckedKeys(keys []string) {
	m.checks = make(map[string]bool, len(keys))
	for _, k := range keys {
		m.checks[k] = true
	}
	m.PublishRowsReset()
}

// RowCount implements walk.TableModel.
func (m *checkModel) RowCount() int {
	return len(m.rows)
}

// Value implements walk.TableModel.
func (m *checkModel) Value(row, col int) interface{} {
	if row < 0 || row >= len(m.rows) {
		return ""
	}

	item := m.rows[row]

	switch col {
	case 0:
		return item.primary
	case 1:
		return item.secondary
	case 2:
		return item.detail
	default:
		return ""
	}
}

// Checked implements walk.ItemChecker.
func (m *checkModel) Checked(index int) bool {
	if index < 0 || index >= len(m.rows) {
		return false
	}
	return m.checks[m.rows[index].key]
}

// SetChecked implements walk.ItemChecker. walk calls this when the user clicks a
// checkbox or presses space on the current row.
func (m *checkModel) SetChecked(index int, checked bool) error {
	if index < 0 || index >= len(m.rows) {
		return nil
	}
	m.checks[m.rows[index].key] = checked
	return nil
}

// itemAt returns the item at a visible row index.
func (m *checkModel) itemAt(index int) (checkItem, bool) {
	if index < 0 || index >= len(m.rows) {
		return checkItem{}, false
	}
	return m.rows[index], true
}

// --------------------------------------------------------------------------
// Picker column styling
// --------------------------------------------------------------------------

// checkModelStyler colours the "state" column of a picker table: running
// processes and custom rows get the teal accent, everything else stays slate.
func checkModelStyler(model *checkModel, stateColumn int) func(style *walk.CellStyle) {
	return func(style *walk.CellStyle) {
		if style.Col() != stateColumn {
			return
		}

		item, ok := model.itemAt(style.Row())
		if !ok {
			return
		}

		if item.running {
			style.TextColor = colorAccent
			return
		}

		style.TextColor = colorTextMuted
	}
}

// countLabel renders "n selected" style summaries consistently.
func countLabel(n int, singular, plural string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s selected", singular)
	}
	return fmt.Sprintf("%d %s selected", n, plural)
}
