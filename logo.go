package qr

import (
	"fmt"
	"image"

	"github.com/piglig/go-qr/v2/internal/render"
	"github.com/piglig/go-qr/v2/internal/symbol"
)

// WithLogo draws img over the center of the symbol, on a background-colored
// pad one module wide.
//
// ratio is the logo side as a fraction of the symbol side (quiet zone
// excluded); 0.15-0.22 is typical. The covered modules are lost, so the
// symbol depends on error correction to stay readable: rendering fails with
// ErrLogoTooLarge when the codewords under the logo would use more than 75%
// of the correction capacity of any error correction block, leaving the rest
// for real-world damage. The same box may not cover a finder, timing or
// version pattern, nor both copies of the format information. Encode with
// WithECC(ECCHigh) to allow the largest logos.
//
// WithLogoPosition moves the logo off center, as a poster layout may need.
func WithLogo(img image.Image, ratio float64) RenderOption {
	return func(c *renderConfig) { c.Logo = &render.Logo{Img: img, Ratio: ratio} }
}

// WithLogoPosition moves the logo given by WithLogo off the center of the
// symbol by dx modules to the right and dy modules down; negative values
// move it left or up. The default, (0, 0), keeps the logo centered, and the
// option means nothing without WithLogo. The logo and its pad stay inside
// the symbol and move in whole modules, so PNG, SVG and Image output draw
// the same box whatever the scale and quiet zone.
//
// The move changes what rendering allows: the function patterns and the
// error correction budget are checked under the box as moved. A position
// that leaves the symbol fails with ErrInvalidArgument. A position that
// covers a finder, timing or version pattern, that leaves both copies of
// the format information unreadable, or that uses more than 75% of the
// correction capacity of an error correction block fails with
// ErrLogoTooLarge. Nothing is written in either case. Since v2.8.
func WithLogoPosition(dx, dy int) RenderOption {
	return func(c *renderConfig) { c.LogoX, c.LogoY = dx, dy }
}

// validateLogoOptions checks the logo options.
func validateLogoOptions(l *render.Logo) error {
	switch {
	case l.Img == nil:
		return fmt.Errorf("%w: nil logo image", ErrInvalidArgument)
	case l.Img.Bounds().Empty():
		return fmt.Errorf("%w: empty logo image", ErrInvalidArgument)
	case !(l.Ratio > 0 && l.Ratio < 1):
		return fmt.Errorf("%w: logo ratio %v must be in (0, 1)", ErrInvalidArgument, l.Ratio)
	}
	return nil
}

// maxLogoDamage is the share of each error correction block's capacity that
// a logo may consume. The rest is left for print defects, glare and blur.
const maxLogoDamage = 0.75

// maxFormatErrors is how many bits of one copy of the format information,
// 15 bits protected by a BCH(15,5) code, the decoder can repair.
const maxFormatErrors = 3

// validateLogo checks that the logo, where its box lies, leaves the function
// patterns and enough error correction capacity.
func validateLogo(l *render.Logo, code *Code) error {
	box := l.BoxModules(code.Size())
	if box >= code.Size() {
		return fmt.Errorf("%w: logo box of %d modules covers the whole %d-module symbol", ErrLogoTooLarge, box, code.Size())
	}
	x, y := l.OriginModules(code.Size())
	if !boxInside(x, y, box, code.Size()) {
		return fmt.Errorf("%w: logo box at (%d, %d) of %d modules is not inside the %d-module symbol (move it back)",
			ErrInvalidArgument, x, y, box, code.Size())
	}
	if what := functionUnder(code, x, y, box); what != "" {
		return fmt.Errorf("%w: logo box at (%d, %d) of %d modules covers %s (move it or use a smaller ratio)",
			ErrLogoTooLarge, x, y, box, what)
	}
	if damage := logoDamage(code, x, y, box); damage > maxLogoDamage {
		return fmt.Errorf("%w: logo uses %.0f%% of the error correction capacity of ECC %v, over the %.0f%% limit (use a smaller ratio or a higher ECC level)",
			ErrLogoTooLarge, damage*100, code.ECC(), maxLogoDamage*100)
	}
	return nil
}

// boxInside reports whether the box of side modules at (x, y) lies inside a
// symbol of the given size.
func boxInside(x, y, side, size int) bool {
	return x >= 0 && y >= 0 && x+side <= size && y+side <= size
}

// functionUnder returns the function pattern the box at (x, y) makes
// unreadable, or "" when it covers none. Losing data, error correction and
// alignment modules is expected, and their loss is counted in the budget.
// A finder, timing or version pattern cannot be repaired at all. Covering
// the format information is tolerated while one of its two copies, each
// protected by a BCH(15,5) code that repairs three bits, stays clear: a
// centered logo of version 1 covers the light module between the format
// bits, which the standard and this library leave to the symbol's own
// redundancy.
func functionUnder(code *Code, x, y, side int) string {
	size, ver := code.Size(), code.Version()
	align := symbol.AlignmentPositions(ver)
	primaryLost, secondaryLost := 0, 0
	for my := y; my < y+side; my++ {
		for mx := x; mx < x+side; mx++ {
			switch {
			case inFinder(mx, my, size):
				return "a finder pattern"
			case mx == 6 || my == 6:
				return "a timing pattern"
			case ver >= 7 && ((mx < 6 && my >= size-11 && my <= size-9) ||
				(my < 6 && mx >= size-11 && mx <= size-9)):
				return "the version information"
			case formatCopy(mx, my, size) == 1:
				primaryLost++
			case formatCopy(mx, my, size) == 2:
				secondaryLost++
			case symbol.FunctionAt(ver, mx, my) && !isAlignment(mx, my, align):
				return "a function pattern"
			}
		}
	}
	if primaryLost > maxFormatErrors && secondaryLost > maxFormatErrors {
		return "the format information"
	}
	return ""
}

// inFinder reports whether (x, y) lies in one of the three 8×8 finder
// regions: the 7×7 pattern and the separator that separates it from the
// data.
func inFinder(x, y, size int) bool {
	for _, o := range [3][2]int{{0, 0}, {size - 8, 0}, {0, size - 8}} {
		if x >= o[0] && x < o[0]+8 && y >= o[1] && y < o[1]+8 {
			return true
		}
	}
	return false
}

// formatCopy reports which copy of the format information module (x, y)
// carries: 1 for the copy around the top-left finder, 2 for the copy along
// the top-right and bottom-left ones, and 0 for any other module, including
// the dark module. The positions are those of drawFormatBits, readFormat's
// inverse.
func formatCopy(x, y, size int) int {
	primary := y == 8 && (x <= 5 || x == 7 || x == 8) ||
		x == 8 && (y <= 5 || y == 7 || y == 8)
	if primary {
		return 1
	}
	secondary := y == 8 && x >= size-8 ||
		x == 8 && y >= size-7
	if secondary {
		return 2
	}
	return 0
}

// isAlignment reports whether (x, y) lies in an alignment pattern, other
// than the three on the finder corners, which inFinder already covers.
func isAlignment(x, y int, positions []int) bool {
	n := len(positions)
	for i, cx := range positions {
		for j, cy := range positions {
			if i == 0 && j == 0 || i == 0 && j == n-1 || i == n-1 && j == 0 {
				continue
			}
			if absInt(x-cx) <= 2 && absInt(y-cy) <= 2 {
				return true
			}
		}
	}
	return false
}

// absInt returns the absolute value of v.
func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// logoDamage returns the largest fraction of any error correction block's
// capacity used up by the logo box of the given side at (x, y), in modules.
// Every codeword with a module under the box counts as lost, whatever the
// logo looks like.
func logoDamage(code *Code, x, y, box int) float64 {
	ver, ecc := code.Version(), code.ECC()
	l := symbol.Level(ecc)
	blockOf := symbol.CodewordBlocks(ver, l)
	bitAt := symbol.BitAt(ver)
	lost := make([]bool, len(blockOf))
	perBlock := make([]int, symbol.NumErrorCorrectionBlocks[l][ver])
	for my := y; my < y+box; my++ {
		for mx := x; mx < x+box; mx++ {
			if bit := bitAt[my][mx]; bit >= 0 && !lost[bit/8] {
				cw := bit / 8
				lost[cw] = true
				perBlock[blockOf[cw]]++
			}
		}
	}
	capacity := float64(symbol.CorrectableErrors(ver, l))
	worst := 0.0
	for _, n := range perBlock {
		worst = max(worst, float64(n)/capacity)
	}
	return worst
}
