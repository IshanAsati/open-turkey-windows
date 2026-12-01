//go:build windows

// theme.go — the visual language of the Open Turkey window.
//
// Everything visual lives here: the colour palette, the spacing scale, and the
// helpers that turn plain walk widgets into cards, badges and rules. Keeping it
// in one file means a palette change is a one-file change, and it makes the
// "no purple" rule easy to audit: there is exactly one palette below, and every
// hue in it is either teal, slate grey, green, amber or red.
//
// DESIGN NOTES
//   - Accent is TEAL (#0D9488). Blue is never used as an accent, so the interface
//     cannot drift towards indigo or violet.
//   - Surfaces are white cards on a very light slate background, separated by a
//     hairline border. No gradients and no fake shadows: native Windows controls
//     draw their own chrome, and a painted drop shadow reads as cheap.
//   - Status colour is always paired with a word ("Active", "Locked"), never
//     colour alone, so the state stays readable and does not depend on hue.
//   - Custom-painted widgets centre their own content in the space they are
//     given. walk's box layout sizes a greedy widget's cross axis to all
//     available space regardless of MaxSize, so a pill or a dot that simply
//     filled its bounds would stretch into a slab. Painting a centred
//     fixed-size shape makes the result independent of the space it is given.
package gui

import (
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// --------------------------------------------------------------------------
// Palette
// --------------------------------------------------------------------------

// The palette. Hex values are documented next to each colour so the design can be
// reviewed without decoding walk.RGB.
var (
	colorBackground = walk.RGB(0xF8, 0xFA, 0xFC) // #F8FAFC very light slate
	colorSurface    = walk.RGB(0xFF, 0xFF, 0xFF) // #FFFFFF white card
	colorSurfaceAlt = walk.RGB(0xF1, 0xF5, 0xF9) // #F1F5F9 subtle inset surface
	colorBorder     = walk.RGB(0xE2, 0xE8, 0xF0) // #E2E8F0 hairline border
	colorText       = walk.RGB(0x0F, 0x17, 0x2A) // #0F172A near-black slate
	colorTextMuted  = walk.RGB(0x64, 0x74, 0x8B) // #64748B slate
	colorAccent     = walk.RGB(0x0D, 0x94, 0x88) // #0D9488 teal
	colorAccentSoft = walk.RGB(0xCC, 0xFB, 0xF1) // #CCFBF1 teal 100
	colorSuccess    = walk.RGB(0x16, 0xA3, 0x4A) // #16A34A green
	colorSuccessBg  = walk.RGB(0xDC, 0xFC, 0xE7) // #DCFCE7 green 100
	colorWarning    = walk.RGB(0xD9, 0x77, 0x06) // #D97706 amber
	colorWarningBg  = walk.RGB(0xFE, 0xF3, 0xC7) // #FEF3C7 amber 100
	colorDanger     = walk.RGB(0xDC, 0x26, 0x26) // #DC2626 red
	colorDangerBg   = walk.RGB(0xFE, 0xE2, 0xE2) // #FEE2E2 red 100
)

// Declarative brushes. walk takes ownership of a brush handed to a declarative
// widget and disposes it, so a brush value must never be shared between two
// widgets; every helper below builds a fresh SolidColorBrush.
func bgBackground() Brush { return SolidColorBrush{Color: colorBackground} }
func bgSurface() Brush    { return SolidColorBrush{Color: colorSurface} }
func bgSurfaceAlt() Brush { return SolidColorBrush{Color: colorSurfaceAlt} }

// --------------------------------------------------------------------------
// Spacing and typography
// --------------------------------------------------------------------------

const (
	// Spacing scale, in 1/96" units. Declarative layouts scale these per DPI.
	spaceXS = 4
	spaceS  = 8
	spaceM  = 12
	spaceL  = 16
	spaceXL = 24

	// outerMargin is the window content inset.
	outerMargin = 20

	fontFamily = "Segoe UI"
)

// Fonts. Each helper returns a fresh value because the declarative Font creates
// a real *walk.Font per widget and walk takes ownership of it.
func fontTitle() Font    { return Font{Family: fontFamily, PointSize: 16, Bold: true} }
func fontSection() Font  { return Font{Family: fontFamily, PointSize: 8, Bold: true} }
func fontBody() Font     { return Font{Family: fontFamily, PointSize: 9} }
func fontBodyBold() Font { return Font{Family: fontFamily, PointSize: 9, Bold: true} }
func fontCaption() Font  { return Font{Family: fontFamily, PointSize: 8} }
func fontMono() Font     { return Font{Family: "Consolas", PointSize: 10} }

// hspace inserts horizontal breathing room of the given size.
func hspace(size int) HSpacer { return HSpacer{Size: size} }

// vspace inserts vertical breathing room of the given size.
func vspace(size int) VSpacer { return VSpacer{Size: size} }

// --------------------------------------------------------------------------
// painting helper
// --------------------------------------------------------------------------

// paintSurface clears the widget with its background colour, then runs draw with
// a canvas restricted to a centred, fixed-size box inside bounds.
//
// Two problems are solved here at once:
//
//  1. BACKGROUND. A walk CustomWidget does not inherit its parent's background;
//     it paints the system button face (#F0F0F0) unless told otherwise, which
//     would show as a grey slab behind every pill and mark. Painting the parent
//     colour first makes the widget blend in.
//
//  2. SIZE. walk's box layout sizes a greedy widget's cross axis to all
//     available space regardless of MaxSize, so a pill or a dot that simply
//     filled its bounds would stretch into a slab. The drawn shape therefore
//     keeps a fixed designed size, centred in whatever space it was handed.
//
// A zero width or height means "use the whole axis".
func paintSurface(
	canvas *walk.Canvas,
	bounds walk.Rectangle,
	background walk.Color,
	width int,
	height int,
	draw func(inner walk.Rectangle) error,
) error {
	if background != 0 {
		bgBrush, err := walk.NewSolidColorBrush(background)
		if err != nil {
			return err
		}
		// Clear the FULL bounds: leaving the last row/column unpainted shows up
		// as a one-pixel grey seam against the parent's own background.
		if err := canvas.FillRectanglePixels(bgBrush, bounds); err != nil {
			bgBrush.Dispose()
			return err
		}
		bgBrush.Dispose()
	}

	dpi := canvas.DPI()

	wantW := bounds.Width
	if width > 0 {
		wantW = walk.IntFrom96DPI(width, dpi)
		if wantW > bounds.Width {
			wantW = bounds.Width
		}
	}

	wantH := bounds.Height
	if height > 0 {
		wantH = walk.IntFrom96DPI(height, dpi)
		if wantH > bounds.Height {
			wantH = bounds.Height
		}
	}

	return draw(walk.Rectangle{
		X:      bounds.X + (bounds.Width-wantW)/2,
		Y:      bounds.Y + (bounds.Height-wantH)/2,
		Width:  wantW,
		Height: wantH,
	})
}

// --------------------------------------------------------------------------
// Status pill
// --------------------------------------------------------------------------

// statusPill is a custom-drawn rounded badge ("2 active", "1 locked").
//
// A native Label cannot have a coloured rounded background and a Composite
// cannot paint rounded corners, so the pill paints itself: one rounded rectangle
// plus one line of text.
type statusPill struct {
	cw     *walk.CustomWidget
	text   string
	fg, bg walk.Color
	font   *walk.Font

	// width and height are the designed size in 1/96" units.
	width, height int
}

// newStatusPill creates a pill with the given text, colours and designed size.
func newStatusPill(text string, fg, bg walk.Color, width, height int) *statusPill {
	return &statusPill{text: text, fg: fg, bg: bg, width: width, height: height}
}

// paint draws the pill: a filled rounded rectangle plus centred text.
func (p *statusPill) paint(canvas *walk.Canvas, bounds walk.Rectangle) error {
	return paintSurface(canvas, bounds, colorSurface, p.width, p.height, func(inner walk.Rectangle) error {
		dpi := canvas.DPI()

		brush, err := walk.NewSolidColorBrush(p.bg)
		if err != nil {
			return err
		}
		defer brush.Dispose()

		// Shrink by one pixel so the rounded fill is not clipped at the edge.
		fill := inner
		if fill.Width > 2 {
			fill.Width--
		}
		if fill.Height > 2 {
			fill.Height--
		}

		if err := canvas.FillRoundedRectanglePixels(
			brush,
			fill,
			walk.SizeFrom96DPI(walk.Size{Width: 10, Height: 10}, dpi),
		); err != nil {
			return err
		}

		font := p.font
		if font == nil {
			font = fallbackFont()
		}
		if font == nil {
			return nil
		}

		return canvas.DrawTextPixels(
			p.text,
			font,
			p.fg,
			fill,
			walk.TextCenter|walk.TextVCenter|walk.TextSingleLine|walk.TextNoPrefix,
		)
	})
}

// SetText updates the label and repaints.
func (p *statusPill) SetText(text string) {
	if p.text == text {
		return
	}
	p.text = text
	if p.cw != nil {
		_ = p.cw.Invalidate()
	}
}

// SetColors updates the colours and repaints.
func (p *statusPill) SetColors(fg, bg walk.Color) {
	if p.fg == fg && p.bg == bg {
		return
	}
	p.fg = fg
	p.bg = bg
	if p.cw != nil {
		_ = p.cw.Invalidate()
	}
}

// SetFont sets the font used for the text.
func (p *statusPill) SetFont(font *walk.Font) {
	p.font = font
	if p.cw != nil {
		_ = p.cw.Invalidate()
	}
}

// widget wraps the pill in a declarative CustomWidget.
func (p *statusPill) widget() CustomWidget {
	return CustomWidget{
		AssignTo:    &p.cw,
		Background:  bgSurface(),
		MinSize:     Size{Width: p.width, Height: p.height},
		MaxSize:     Size{Width: p.width, Height: p.height},
		Alignment:   AlignHNearVCenter,
		PaintPixels: p.paint,
	}
}

// --------------------------------------------------------------------------
// Status dot
// --------------------------------------------------------------------------

// statusDot is the small coloured circle at the left of the status strip. It
// draws itself so its colour can follow the severity of the last message.
type statusDot struct {
	cw    *walk.CustomWidget
	color walk.Color
	size  int
}

// newStatusDot creates a dot of the given diameter in 1/96" units.
func newStatusDot(color walk.Color, size int) *statusDot {
	return &statusDot{color: color, size: size}
}

// paint fills a circle inside the centred box.
func (d *statusDot) paint(canvas *walk.Canvas, bounds walk.Rectangle) error {
	return paintSurface(canvas, bounds, colorSurfaceAlt, d.size, d.size, func(inner walk.Rectangle) error {
		brush, err := walk.NewSolidColorBrush(d.color)
		if err != nil {
			return err
		}
		defer brush.Dispose()

		fill := inner
		if fill.Width > 2 {
			fill.Width--
		}
		if fill.Height > 2 {
			fill.Height--
		}

		return canvas.FillEllipsePixels(brush, fill)
	})
}

// SetColor recolours the dot and repaints.
func (d *statusDot) SetColor(color walk.Color) {
	if d.color == color {
		return
	}
	d.color = color
	if d.cw != nil {
		_ = d.cw.Invalidate()
	}
}

// widget wraps the dot in a declarative CustomWidget.
func (d *statusDot) widget() CustomWidget {
	return CustomWidget{
		AssignTo:    &d.cw,
		Background:  bgSurfaceAlt(),
		MinSize:     Size{Width: d.size, Height: d.size},
		MaxSize:     Size{Width: d.size, Height: d.size},
		Alignment:   AlignHNearVCenter,
		PaintPixels: d.paint,
	}
}

// --------------------------------------------------------------------------
// Brand mark
// --------------------------------------------------------------------------

// brandMark draws the app mark: a teal rounded square with a white check.
//
// Drawn rather than shipped as a bitmap so it stays sharp at every DPI and the
// repository stays free of binary resources.
type brandMark struct {
	cw   *walk.CustomWidget
	size int
}

// newBrandMark creates a mark of the given size in 1/96" units.
func newBrandMark(size int) *brandMark {
	return &brandMark{size: size}
}

// paint renders the mark.
func (m *brandMark) paint(canvas *walk.Canvas, bounds walk.Rectangle) error {
	return paintSurface(canvas, bounds, colorSurface, m.size, m.size, func(box walk.Rectangle) error {
		dpi := canvas.DPI()

		background, err := walk.NewSolidColorBrush(colorAccent)
		if err != nil {
			return err
		}
		defer background.Dispose()

		fill := box
		if fill.Width > 2 {
			fill.Width--
		}
		if fill.Height > 2 {
			fill.Height--
		}

		if err := canvas.FillRoundedRectanglePixels(
			background,
			fill,
			walk.SizeFrom96DPI(walk.Size{Width: 9, Height: 9}, dpi),
		); err != nil {
			return err
		}

		white, err := walk.NewSolidColorBrush(colorSurface)
		if err != nil {
			return err
		}
		defer white.Dispose()

		pen, err := walk.NewGeometricPen(
			walk.PenSolid|walk.PenCapRound|walk.PenJoinRound,
			walk.IntFrom96DPI(2, dpi),
			white,
		)
		if err != nil {
			return err
		}
		defer pen.Dispose()

		// A two-segment check, expressed as fractions of the box so it scales.
		w, h := fill.Width, fill.Height
		pt := func(fx, fy float64) walk.Point {
			return walk.Point{
				X: fill.X + int(fx*float64(w)),
				Y: fill.Y + int(fy*float64(h)),
			}
		}

		if err := canvas.DrawLinePixels(pen, pt(0.26, 0.52), pt(0.43, 0.68)); err != nil {
			return err
		}

		return canvas.DrawLinePixels(pen, pt(0.43, 0.68), pt(0.74, 0.33))
	})
}

// widget wraps the mark in a declarative CustomWidget.
func (m *brandMark) widget() CustomWidget {
	return CustomWidget{
		AssignTo:    &m.cw,
		Background:  bgSurface(),
		MinSize:     Size{Width: m.size, Height: m.size},
		MaxSize:     Size{Width: m.size, Height: m.size},
		Alignment:   AlignHNearVCenter,
		PaintPixels: m.paint,
	}
}

// --------------------------------------------------------------------------
// Hairline rule
// --------------------------------------------------------------------------

// rule is a one-pixel horizontal divider.
//
// walk's HSeparator is a themed etched frame that is greedy on the vertical axis,
// so it takes a share of any extra height and, inside a stretched column, draws a
// tall stray line. Painting a thin strip gives exactly one hairline at exactly
// one height.
type rule struct {
	cw        *walk.CustomWidget
	color     walk.Color
	onSurface bool
}

// newRule creates a divider of the given colour on a white surface.
func newRule(color walk.Color) *rule {
	return &rule{color: color, onSurface: true}
}

// newRuleOnAlt creates a divider that sits on the alternate (status strip)
// surface instead of a white card.
func newRuleOnAlt(color walk.Color) *rule {
	return &rule{color: color}
}

// paint fills the centred one-pixel-tall box.
func (r *rule) paint(canvas *walk.Canvas, bounds walk.Rectangle) error {
	background := colorSurfaceAlt
	if r.onSurface {
		background = colorSurface
	}

	return paintSurface(canvas, bounds, background, 0, 2, func(inner walk.Rectangle) error {
		brush, err := walk.NewSolidColorBrush(r.color)
		if err != nil {
			return err
		}
		defer brush.Dispose()

		line := inner
		line.Height = 1

		return canvas.FillRectanglePixels(brush, line)
	})
}

// widget wraps the rule in a declarative CustomWidget.
//
// The width is deliberately unconstrained so the rule spans its container; the
// height is pinned by paintSurface.
func (r *rule) widget() CustomWidget {
	background := bgSurfaceAlt()
	if r.onSurface {
		background = bgSurface()
	}

	return CustomWidget{
		AssignTo:    &r.cw,
		Background:  background,
		MinSize:     Size{Height: 2},
		MaxSize:     Size{Height: 2},
		Alignment:   AlignHNearVCenter,
		PaintPixels: r.paint,
	}
}

// --------------------------------------------------------------------------
// Fonts owned by the GUI
// --------------------------------------------------------------------------

// fallbackFontCache holds the font used by custom-painted widgets when the
// caller did not supply one. walk keeps its own default font private, so the GUI
// creates and reuses one of its own instead of reaching into walk's internals.
var fallbackFontCache *walk.Font

// fallbackFont returns a shared UI font for custom painting. The returned font is
// shared, so callers must not dispose it.
func fallbackFont() *walk.Font {
	if fallbackFontCache != nil {
		return fallbackFontCache
	}

	font, err := walk.NewFont(fontFamily, 8, 0)
	if err != nil {
		return nil
	}

	fallbackFontCache = font

	return fallbackFontCache
}

// --------------------------------------------------------------------------
// Table cell styling
// --------------------------------------------------------------------------

// tableTheme applies the shared look to a TableView: no grid lines, no
// alternating row colour (it fights the card look).
//
// Called after the widget exists because these are setters, not declarative
// properties.
func tableTheme(tv *walk.TableView) error {
	if tv == nil {
		return nil
	}

	tv.SetAlternatingRowBG(false)
	tv.SetGridlines(false)
	tv.SetColumnsOrderable(false)

	return nil
}

// statusCellStyler colours the Status and Protection columns of the block table.
//
// Green marks "active" and amber marks "locked"; the inactive and unlocked cases
// use muted slate so they recede. The colour supplements the word, never
// replaces it.
func statusCellStyler(model *blockModel) func(style *walk.CellStyle) {
	return func(style *walk.CellStyle) {
		// Only the two state columns are coloured; the rest keep the theme text
		// colour so the table does not turn into a rainbow.
		if style.Col() != 1 && style.Col() != 2 {
			return
		}

		row, ok := model.row(style.Row())
		if !ok {
			return
		}

		switch style.Col() {
		case 1: // Status
			if row.Active {
				style.TextColor = colorSuccess
			} else {
				style.TextColor = colorTextMuted
			}

		case 2: // Protection
			switch {
			case !row.Active:
				style.TextColor = colorTextMuted
			case row.Locked:
				style.TextColor = colorWarning
			default:
				style.TextColor = colorTextMuted
			}
		}
	}
}
