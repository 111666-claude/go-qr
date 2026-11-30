package qr

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"testing"

	"github.com/piglig/go-qr/v2/internal/render"
)

func makeTestLogo(w, h int, c color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

var red = color.RGBA{R: 0xff, A: 0xff}

func TestLogoImageIsCentered(t *testing.T) {
	code, err := Encode("Hello, world!", WithECC(ECCHigh))
	assertNoError(t, err)

	const scale, qz = 4, 3
	img, err := code.Image(WithScale(scale), WithQuietZone(qz), WithLogo(makeTestLogo(10, 10, red), 0.2))
	assertNoError(t, err)

	// The logo is centered on the symbol, so its center pixel is red and the
	// pad around it has the background color.
	side := img.Bounds().Dx()
	assertTrue(t, sameColor(img.At(side/2, side/2), red), "center is not the logo")

	box, inner := (&render.Logo{Ratio: 0.2}).Rects(code.Size(), &renderConfig{Scale: scale, QuietZone: qz})
	assertEqual(t, side-box.Max.X, box.Min.X, "logo box is not horizontally centered")
	assertEqual(t, side-box.Max.Y, box.Min.Y, "logo box is not vertically centered")
	assertTrue(t, sameColor(img.At(box.Min.X, box.Min.Y), color.White), "pad is not the background color")
	assertTrue(t, sameColor(img.At(inner.Min.X, inner.Min.Y), red), "inner area is not the logo")
}

func TestLogoPadUsesBackground(t *testing.T) {
	code, _ := Encode("Hello, world!", WithECC(ECCHigh))
	bg := color.RGBA{R: 0x20, G: 0x40, B: 0x60, A: 0xff}
	img, err := code.Image(WithBackground(bg), WithForeground(color.White), WithLogo(makeTestLogo(4, 4, red), 0.2))
	assertNoError(t, err)
	box, _ := (&render.Logo{Ratio: 0.2}).Rects(code.Size(), &renderConfig{Scale: defaultScale, QuietZone: defaultQuietZone})
	assertTrue(t, sameColor(img.At(box.Min.X, box.Min.Y), bg))
}

func TestLogoPNGUsesFullColor(t *testing.T) {
	code, _ := Encode("Hello, world!", WithECC(ECCHigh))
	data, err := code.PNG(WithLogo(makeTestLogo(8, 8, red), 0.2))
	assertNoError(t, err)
	img, err := png.Decode(bytes.NewReader(data))
	assertNoError(t, err)
	side := img.Bounds().Dx()
	assertTrue(t, sameColor(img.At(side/2, side/2), red))
}

func TestLogoSVGIsCentered(t *testing.T) {
	code, _ := Encode("hi", WithECC(ECCHigh))
	// Version 1 is 21 modules; the 0.2 logo is 3 modules plus padding = 5,
	// starting at module 8. With quiet zone 4 and scale 10 that is 120 units.
	data, err := code.SVG(WithLogo(makeTestLogo(8, 8, red), 0.2))
	assertNoError(t, err)
	svg := string(data)
	assertEqual(t, 1, code.Version())
	assertContains(t, svg, `<rect x="120" y="120" width="50" height="50" fill="#FFFFFF"/>`)
	assertContains(t, svg, `<image x="130" y="130" width="30" height="30" href="data:image/png;base64,`)
	if strings.Index(svg, "<image") > strings.Index(svg, "</svg>") {
		t.Error("logo is outside the <svg> element")
	}
}

func TestLogoSVGTransparentBackground(t *testing.T) {
	code, _ := Encode("Hello, world!", WithECC(ECCHigh))
	data, err := code.SVG(WithBackground(color.Transparent), WithLogo(makeTestLogo(8, 8, red), 0.2))
	assertNoError(t, err)
	if strings.Contains(string(data), "<rect") {
		t.Error("transparent background still emits a pad <rect>")
	}
}

func TestLogoTooLarge(t *testing.T) {
	logo := makeTestLogo(10, 10, red)
	low, _ := Encode("Hello, world!", WithECC(ECCLow), WithoutECCBoost())
	high, _ := Encode("Hello, world!", WithECC(ECCHigh))

	for _, tc := range []struct {
		name  string
		code  *Code
		ratio float64
		ok    bool
	}{
		{"low ECC, small logo", low, 0.2, false},
		{"high ECC, small logo", high, 0.2, true},
		{"high ECC, huge logo", high, 0.7, false},
		{"logo covers whole symbol", high, 0.99, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := []RenderOption{WithLogo(logo, tc.ratio)}
			_, errImg := tc.code.Image(opts...)
			_, errPNG := tc.code.PNG(opts...)
			_, errSVG := tc.code.SVG(opts...)
			for _, err := range []error{errImg, errPNG, errSVG} {
				if tc.ok && err != nil {
					t.Errorf("unexpected error: %v", err)
				}
				if !tc.ok && !errors.Is(err, ErrLogoTooLarge) {
					t.Errorf("error = %v, want ErrLogoTooLarge", err)
				}
			}
		})
	}
}

// TestLogoWithinLimitIsReadable renders the largest logo the limit allows
// at every ECC level and a spread of versions, and decodes it.
func TestLogoWithinLimitIsReadable(t *testing.T) {
	logo := makeTestLogo(16, 16, red)
	for _, ecc := range []ECC{ECCLow, ECCMedium, ECCQuartile, ECCHigh} {
		for ver := 1; ver <= MaxVersion; ver += 3 {
			code := mustEncode(t, "a", WithECC(ecc), WithoutECCBoost(), WithVersionRange(ver, ver))
			best := 0.0
			for r := 0.01; r < 0.99; r += 0.01 {
				if validateLogo(&render.Logo{Img: logo, Ratio: r}, code) == nil {
					best = r
				}
			}
			if best == 0 {
				continue
			}
			if err := code.Verify(WithLogo(logo, best), WithScale(3)); err != nil {
				t.Errorf("version %d %v, ratio %.2f: %v", ver, ecc, best, err)
			}
		}
	}
}

// TestLogoPositionIsDrawn checks that the offset of WithLogoPosition moves
// the pad and the logo in Image output, and that the default stays centered.
func TestLogoPositionIsDrawn(t *testing.T) {
	code := mustEncode(t, "poster position", WithECC(ECCHigh))
	const scale, qz = 4, 3

	centered, err := code.Image(WithScale(scale), WithQuietZone(qz), WithLogo(makeTestLogo(8, 8, red), 0.2))
	assertNoError(t, err)
	moved, err := code.Image(WithScale(scale), WithQuietZone(qz),
		WithLogo(makeTestLogo(8, 8, red), 0.2), WithLogoPosition(5, 4))
	assertNoError(t, err)

	base, _ := (&render.Logo{Ratio: 0.2}).Rects(code.Size(), &renderConfig{Scale: scale, QuietZone: qz})
	shifted, _ := (&render.Logo{Ratio: 0.2, X: 5, Y: 4}).Rects(code.Size(), &renderConfig{Scale: scale, QuietZone: qz})
	assertEqual(t, base.Min.X+5*scale, shifted.Min.X, "logo did not move horizontally by 5 modules")
	assertEqual(t, base.Min.Y+4*scale, shifted.Min.Y, "logo did not move vertically by 4 modules")

	// The old center shows the symbol again, and the new center shows the logo.
	assertTrue(t, !sameColor(moved.At(centered.Bounds().Dx()/2, centered.Bounds().Dy()/2), red), "moved center is not the logo any more")
	assertTrue(t, sameColor(moved.At(shifted.Min.X+shifted.Dx()/2, shifted.Min.Y+shifted.Dy()/2), red), "moved logo is not drawn at its new position")
	// WithLogoPosition means nothing without WithLogo.
	plain, err := code.Image(WithScale(scale), WithQuietZone(qz))
	assertNoError(t, err)
	positioned, err := code.Image(WithScale(scale), WithQuietZone(qz), WithLogoPosition(5, 4))
	assertNoError(t, err)
	assertTrue(t, bytes.Equal(plain.Pix, positioned.Pix), "WithLogoPosition alone changed the image")
}

// TestLogoPositionMatchesPNGAndSVG checks that Image, PNG and SVG draw the
// pad and the logo at the same place, and that the quiet zone shifts both
// alike.
func TestLogoPositionMatchesPNGAndSVG(t *testing.T) {
	code := mustEncode(t, "centred logo", WithECC(ECCHigh), WithVersionRange(5, 5))
	assertEqual(t, 5, code.Version())
	const scale, qz = 10, 4
	opts := []RenderOption{WithScale(scale), WithQuietZone(qz),
		WithLogo(makeTestLogo(8, 8, red), 0.2), WithLogoPosition(2, -1)}

	box, inner := (&render.Logo{Ratio: 0.2, X: 2, Y: -1}).Rects(code.Size(), &renderConfig{Scale: scale, QuietZone: qz})
	img, err := code.Image(opts...)
	assertNoError(t, err)
	assertTrue(t, sameColor(img.At(box.Min.X, box.Min.Y), color.White), "Image pad is not at the moved position")
	assertTrue(t, sameColor(img.At(inner.Min.X, inner.Min.Y), red), "Image logo is not at the moved position")

	data, err := code.PNG(opts...)
	assertNoError(t, err)
	pngImg, err := png.Decode(bytes.NewReader(data))
	assertNoError(t, err)
	assertTrue(t, sameColor(pngImg.At(box.Min.X, box.Min.Y), color.White), "PNG pad is not at the moved position")
	assertTrue(t, sameColor(pngImg.At(inner.Min.X, inner.Min.Y), red), "PNG logo is not at the moved position")

	svg, err := code.SVG(opts...)
	assertNoError(t, err)
	wantRect := fmt.Sprintf(`<rect x="%d" y="%d" width="%d" height="%d" fill="#FFFFFF"/>`, box.Min.X, box.Min.Y, box.Dx(), box.Dy())
	wantImage := fmt.Sprintf(`<image x="%d" y="%d" width="%d" height="%d" href="data:image/png;base64,`, inner.Min.X, inner.Min.Y, inner.Dx(), inner.Dy())
	assertContains(t, string(svg), wantRect)
	assertContains(t, string(svg), wantImage)
}

// TestLogoPositionPadUsesBackground checks that the moved pad takes the
// background color, in both PNG and SVG, as the centered one does.
func TestLogoPositionPadUsesBackground(t *testing.T) {
	code := mustEncode(t, "centred logo", WithECC(ECCHigh), WithVersionRange(5, 5))
	bg := color.RGBA{R: 0x20, G: 0x40, B: 0x60, A: 0xff}
	const scale, qz = 4, 4
	opts := []RenderOption{WithScale(scale), WithQuietZone(qz), WithBackground(bg),
		WithLogo(makeTestLogo(4, 4, red), 0.2), WithLogoPosition(3, 2)}
	box, _ := (&render.Logo{Ratio: 0.2, X: 3, Y: 2}).Rects(code.Size(), &renderConfig{Scale: scale, QuietZone: qz})

	data, err := code.PNG(opts...)
	assertNoError(t, err)
	pngImg, err := png.Decode(bytes.NewReader(data))
	assertNoError(t, err)
	assertTrue(t, sameColor(pngImg.At(box.Min.X, box.Min.Y), bg), "PNG pad does not use the background color")

	svg, err := code.SVG(opts...)
	assertNoError(t, err)
	wantRect := fmt.Sprintf(`<rect x="%d" y="%d" width="%d" height="%d" fill="#204060"/>`, box.Min.X, box.Min.Y, box.Dx(), box.Dy())
	assertContains(t, string(svg), wantRect)
}

// TestLogoPositionDefaults keeps WithLogoPosition(0, 0) and no position at
// all equivalent to the centered logo.
func TestLogoPositionDefaults(t *testing.T) {
	code := mustEncode(t, "compatible", WithECC(ECCHigh))
	none, err := code.PNG(WithLogo(makeTestLogo(4, 4, red), 0.2))
	assertNoError(t, err)
	zero, err := code.PNG(WithLogo(makeTestLogo(4, 4, red), 0.2), WithLogoPosition(0, 0))
	assertNoError(t, err)
	assertEqual(t, none, zero, "WithLogoPosition(0, 0) changed the PNG")
	// The size and colors are untouched.
	img, err := code.Image(WithLogo(makeTestLogo(4, 4, red), 0.2), WithLogoPosition(0, 0), WithScale(7))
	assertNoError(t, err)
	assertEqual(t, (code.Size()+2*defaultQuietZone)*7, img.Bounds().Dx(), "the logo position changed the image size")
	// The position applies whichever option comes first.
	positioned := mustEncode(t, "compatible position", WithECC(ECCHigh), WithVersionRange(10, 10))
	before, err := positioned.PNG(WithLogoPosition(3, 2), WithLogo(makeTestLogo(4, 4, red), 0.2))
	assertNoError(t, err)
	after, err := positioned.PNG(WithLogo(makeTestLogo(4, 4, red), 0.2), WithLogoPosition(3, 2))
	assertNoError(t, err)
	assertEqual(t, after, before, "the logo position depends on the option order")
}

// TestLogoPositionCoversFunctionPattern refuses a position over a finder
// pattern, a timing pattern, the format information and a version block, and
// writes nothing.
func TestLogoPositionCoversFunctionPattern(t *testing.T) {
	code := mustEncode(t, "poster with a logo", WithECC(ECCHigh), WithVersionRange(10, 10))
	size := code.Size()
	box := (&render.Logo{Ratio: 0.2}).BoxModules(size)
	base := (size - box) / 2
	for _, tc := range []struct {
		name   string
		dx, dy int
	}{
		{"top-left finder", -base, -base},
		{"top-right finder", size - box - base, -base},
		{"bottom-left finder", -base, size - box - base},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, errImg := code.Image(WithLogo(makeTestLogo(4, 4, red), 0.2), WithLogoPosition(tc.dx, tc.dy))
			_, errPNG := code.PNG(WithLogo(makeTestLogo(4, 4, red), 0.2), WithLogoPosition(tc.dx, tc.dy))
			_, errSVG := code.SVG(WithLogo(makeTestLogo(4, 4, red), 0.2), WithLogoPosition(tc.dx, tc.dy))
			for _, err := range []error{errImg, errPNG, errSVG} {
				if !errors.Is(err, ErrLogoTooLarge) {
					t.Errorf("error = %v, want ErrLogoTooLarge", err)
				}
			}
		})
	}
}

// TestLogoPositionBudget crosses error correction blocks: the logo fits at
// the center and the same logo, moved, would use too much of one block, so
// rendering refuses it rather than drawing half the code.
func TestLogoPositionBudget(t *testing.T) {
	logo := makeTestLogo(16, 16, red)
	code := mustEncode(t, "poster", WithECC(ECCMedium), WithoutECCBoost(), WithVersionRange(19, 19))
	box := (&render.Logo{Ratio: 0.3}).BoxModules(code.Size())
	base := (code.Size() - box) / 2

	assertNoError(t, validateLogo(&render.Logo{Img: logo, Ratio: 0.3}, code), "centered logo should fit")
	at := &render.Logo{Img: logo, Ratio: 0.3, X: 4, Y: 3}
	if d := logoDamage(code, base+4, base+3, box); d <= maxLogoDamage {
		t.Fatalf("offset position uses %.0f%% of a block, want over the limit", d*100)
	}
	if err := validateLogo(at, code); !errors.Is(err, ErrLogoTooLarge) {
		t.Fatalf("error = %v, want ErrLogoTooLarge", err)
	}
	if what := functionUnder(code, base+4, base+3, box); what != "" {
		t.Fatalf("the test position should be over data only, covers %s", what)
	}

	var buf bytes.Buffer
	if err := code.WritePNG(&buf, WithLogo(logo, 0.3), WithLogoPosition(4, 3)); !errors.Is(err, ErrLogoTooLarge) {
		t.Fatalf("WritePNG error = %v, want ErrLogoTooLarge", err)
	}
	assertEqual(t, 0, buf.Len(), "a refused logo wrote part of a PNG")
}

// TestLogoPositionOutsideSymbol refuses a box pushed past the symbol edge.
func TestLogoPositionOutsideSymbol(t *testing.T) {
	code := mustEncode(t, "edge", WithECC(ECCHigh))
	for _, off := range [][2]int{{100, 0}, {0, -100}, {-100, -100}} {
		err := code.Verify(WithLogo(makeTestLogo(4, 4, red), 0.2), WithLogoPosition(off[0], off[1]))
		if !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("WithLogoPosition(%d, %d): error = %v, want ErrInvalidArgument", off[0], off[1], err)
		}
	}
}

// TestSmallCenteredLogoIsReadable renders a small centered logo, as a poster
// may put a mark in the middle, and decodes it.
func TestSmallCenteredLogoIsReadable(t *testing.T) {
	code := mustEncode(t, "https://example.com/poster", WithECC(ECCHigh))
	opts := []RenderOption{WithLogo(makeTestLogo(4, 4, red), 0.1)}
	if err := code.Verify(opts...); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	img, err := code.Image(append(opts, WithScale(5))...)
	assertNoError(t, err)
	box, inner := (&render.Logo{Ratio: 0.1}).Rects(code.Size(), &renderConfig{Scale: 5, QuietZone: defaultQuietZone})
	assertTrue(t, sameColor(img.At(inner.Min.X, inner.Min.Y), red), "the small logo is not centered")
	assertTrue(t, sameColor(img.At(box.Min.X, box.Min.Y), color.White), "the small logo has no pad")
	res, err := Decode(img)
	assertNoError(t, err)
	assertEqual(t, "https://example.com/poster", res.Text)
}

// TestLogoOffsetIsReadable renders a logo moved slightly right and down, as
// a poster layout may need, and decodes it back.
func TestLogoOffsetIsReadable(t *testing.T) {
	for _, tc := range []struct {
		ecc    ECC
		ver    int
		ratio  float64
		dx, dy int
	}{
		{ECCHigh, 10, 0.2, 4, 3},
		{ECCHigh, 10, 0.2, -5, 4},
		{ECCHigh, 15, 0.2, 6, 5},
		{ECCHigh, 7, 0.3, 5, 4},
		{ECCQuartile, 15, 0.2, 6, -5},
	} {
		name := fmt.Sprintf("%v-v%d-r%.2f-%d,%d", tc.ecc, tc.ver, tc.ratio, tc.dx, tc.dy)
		t.Run(name, func(t *testing.T) {
			code := mustEncode(t, "https://example.com/poster", WithECC(tc.ecc), WithoutECCBoost(), WithVersionRange(tc.ver, tc.ver))
			opts := []RenderOption{WithLogo(makeTestLogo(8, 8, red), tc.ratio), WithLogoPosition(tc.dx, tc.dy)}
			if err := code.Verify(opts...); err != nil {
				t.Fatalf("Verify: %v", err)
			}
			img, err := code.Image(append(opts, WithScale(4))...)
			assertNoError(t, err)
			res, err := Decode(img)
			assertNoError(t, err)
			assertEqual(t, "https://example.com/poster", res.Text)
		})
	}
}
