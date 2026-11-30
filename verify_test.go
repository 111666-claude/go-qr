package qr

import (
	"bytes"
	"errors"
	"image/color"
	"testing"

	"github.com/piglig/go-qr/v2/internal/symbol"
)

func TestVerify(t *testing.T) {
	code := mustEncode(t, "https://example.com/verify", WithECC(ECCHigh))
	logo := makeTestLogo(16, 16, red)
	navy := color.RGBA{R: 0x10, G: 0x20, B: 0x50, A: 0xff}
	beige := color.RGBA{R: 0xf5, G: 0xf0, B: 0xe1, A: 0xff}

	tests := []struct {
		name string
		opts []RenderOption
		want error
	}{
		{"defaults", nil, nil},
		{"small scale, no quiet zone", []RenderOption{WithScale(1), WithQuietZone(0)}, nil},
		{"brand colors", []RenderOption{WithForeground(navy), WithBackground(beige)}, nil},
		{"transparent background", []RenderOption{WithBackground(color.Transparent)}, nil},
		{"logo", []RenderOption{WithLogo(logo, 0.2)}, nil},
		{"low contrast", []RenderOption{WithForeground(color.Gray{Y: 150}), WithBackground(color.Gray{Y: 200})}, ErrUnreadable},
		{"inverted", []RenderOption{WithForeground(color.White), WithBackground(color.Black)}, ErrUnreadable},
		{"translucent foreground", []RenderOption{WithForeground(color.NRGBA{A: 60})}, ErrUnreadable},
		{"logo too large", []RenderOption{WithLogo(logo, 0.6)}, ErrLogoTooLarge},
		{"invalid option", []RenderOption{WithScale(0)}, ErrInvalidArgument},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := code.Verify(tt.opts...)
			if tt.want == nil && err != nil {
				t.Fatalf("Verify: %v", err)
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("Verify error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestVerifyDetectsDamage(t *testing.T) {
	code := mustEncode(t, "damaged beyond repair", WithECC(ECCLow), WithoutECCBoost())
	// Flip a band of data modules, far more than ECC L can correct.
	damaged := *code
	damaged.modules = make([][]bool, code.size)
	for y := range damaged.modules {
		damaged.modules[y] = append([]bool(nil), code.modules[y]...)
	}
	for y := 9; y < code.size; y++ {
		for x := 9; x < code.size; x += 2 {
			damaged.modules[y][x] = !damaged.modules[y][x]
		}
	}
	if err := damaged.Verify(); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("Verify error = %v, want ErrUnreadable", err)
	}
	if err := code.Verify(); err != nil {
		t.Fatalf("undamaged code: %v", err)
	}
}

func TestVerifyInverted(t *testing.T) {
	code := mustEncode(t, "https://example.com/verify", WithECC(ECCHigh))
	logo := makeTestLogo(16, 16, red)
	navy := color.RGBA{R: 0x10, G: 0x20, B: 0x50, A: 0xff}
	beige := color.RGBA{R: 0xf5, G: 0xf0, B: 0xe1, A: 0xff}
	white, black := color.White, color.Black

	tests := []struct {
		name string
		opts []RenderOption
		want error
	}{
		// Fixed samples: light modules on a dark background read, dark on
		// light does not.
		{"white on black", []RenderOption{WithForeground(white), WithBackground(black)}, nil},
		{"brand colors", []RenderOption{WithForeground(beige), WithBackground(navy)}, nil},
		{"default colors", nil, ErrUnreadable},
		{"dark on light colors", []RenderOption{WithForeground(navy), WithBackground(beige)}, ErrUnreadable},
		{"small scale, no quiet zone", []RenderOption{WithForeground(white), WithBackground(black), WithScale(1), WithQuietZone(0)}, nil},
		{"shapes", []RenderOption{WithForeground(white), WithBackground(black), WithModuleShape(ModuleRounded), WithFinderShape(FinderCircle)}, nil},

		// Near-gray colors with too little contrast.
		{"near gray", []RenderOption{WithForeground(color.Gray{Y: 120}), WithBackground(color.Gray{Y: 40})}, ErrUnreadable},
		{"gray enough", []RenderOption{WithForeground(color.Gray{Y: 150}), WithBackground(color.Gray{Y: 40})}, nil},

		// Gradients and finder colors are checked at their lightest and
		// darkest ends, like Verify's.
		{"light gradient", []RenderOption{WithGradient(beige, white, 45), WithBackground(black)}, nil},
		{"gradient with a dark end", []RenderOption{WithGradient(white, navy, 45), WithBackground(black)}, ErrUnreadable},
		{"finder colors", []RenderOption{WithForeground(white), WithBackground(black), WithFinderColor(beige, white)}, nil},
		{"dark finder center", []RenderOption{WithForeground(white), WithBackground(black), WithFinderColor(white, navy)}, ErrUnreadable},

		// Transparent and translucent colors composite over the background,
		// as the renderer paints them.
		{"transparent background", []RenderOption{WithForeground(white), WithBackground(color.Transparent)}, ErrUnreadable},
		{"translucent foreground", []RenderOption{WithForeground(color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 60}), WithBackground(black)}, ErrUnreadable},

		// A logo is read back with the rest, if it fits.
		{"logo", []RenderOption{WithForeground(white), WithBackground(black), WithLogo(logo, 0.2)}, nil},
		{"logo with dark finders", []RenderOption{WithForeground(white), WithBackground(black), WithFinderColor(color.Black, color.Black), WithLogo(logo, 0.2)}, ErrUnreadable},
		{"logo too large", []RenderOption{WithForeground(white), WithBackground(black), WithLogo(logo, 0.6)}, ErrLogoTooLarge},
		{"invalid option", []RenderOption{WithForeground(white), WithBackground(black), WithScale(0)}, ErrInvalidArgument},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := code.VerifyInverted(tt.opts...)
			if tt.want == nil && err != nil {
				t.Fatalf("VerifyInverted: %v", err)
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("VerifyInverted error = %v, want %v", err, tt.want)
			}
		})
	}
}

// TestVerifyInvertedReadsRendering checks, for fixed samples, that
// VerifyInverted passes only renderings that this package's decoder reads as
// light modules on dark, with the code's data: white on black, near gray and
// a brand pair.
func TestVerifyInvertedReadsRendering(t *testing.T) {
	code := mustEncode(t, "light on dark", WithECC(ECCHigh))
	samples := map[string][]RenderOption{
		"white on black": {WithForeground(color.White), WithBackground(color.Black), WithScale(3)},
		"near gray":      {WithForeground(color.Gray{Y: 200}), WithBackground(color.Gray{Y: 40}), WithScale(3)},
		"brand colors":   {WithForeground(color.RGBA{R: 0xf5, G: 0xf0, B: 0xe1, A: 0xff}), WithBackground(color.RGBA{R: 0x10, G: 0x20, B: 0x50, A: 0xff}), WithScale(3)},
	}
	for name, opts := range samples {
		t.Run(name, func(t *testing.T) {
			assertNoError(t, code.VerifyInverted(opts...))
			res, err := Decode(mustImage(t, code, opts...))
			assertNoError(t, err)
			assertTrue(t, res.Inverted)
			assertEqual(t, "light on dark", res.Text)
		})
	}

	// The plain black and white code still reads dark on light, and
	// VerifyInverted rejects it.
	res, err := Decode(mustImage(t, code))
	assertNoError(t, err)
	assertFalse(t, res.Inverted)
	assertEqual(t, "light on dark", res.Text)
	assertTrue(t, errors.Is(code.VerifyInverted(), ErrUnreadable))
}

// TestVerifyInvertedColors checks the contrast in the inverted direction for
// colors that render as light modules on dark: every dark color is measured
// as the renderer composites it over the background, and a gradient and the
// finder colors count at both ends, as Verify's dark colors do.
func TestVerifyInvertedColors(t *testing.T) {
	code := mustEncode(t, "https://example.com", WithECC(ECCHigh))
	white, black := color.White, color.Black
	// Gray 200 of 255 is 78% of white's luminance, and passes; gray 100 is
	// 39%, below the 40% that Verify and VerifyInverted ask. White at 25%
	// alpha over black leaves 25%.
	light, dim := color.Gray{Y: 200}, color.Gray{Y: 100}
	tests := map[string]struct {
		opts []RenderOption
		want error
	}{
		"white on black":             {[]RenderOption{WithForeground(white), WithBackground(black)}, nil},
		"light gray on black":        {[]RenderOption{WithForeground(light), WithBackground(black)}, nil},
		"dim on black":               {[]RenderOption{WithForeground(dim), WithBackground(black)}, ErrUnreadable},
		"dim on dark gray":           {[]RenderOption{WithForeground(dim), WithBackground(color.Gray{Y: 20})}, ErrUnreadable},
		"translucent white on black": {[]RenderOption{WithForeground(color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x40}), WithBackground(black)}, ErrUnreadable},
		"transparent background":     {[]RenderOption{WithForeground(white), WithBackground(color.Transparent)}, ErrUnreadable},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			err := code.VerifyInverted(tt.opts...)
			if tt.want == nil && err != nil || tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("VerifyInverted error = %v, want %v", err, tt.want)
			}
		})
	}
}

// TestVerifyInvertedDetectsDamage flips a band of data modules, far more
// than ECC L can correct: the rendering no longer holds the code's data.
func TestVerifyInvertedDetectsDamage(t *testing.T) {
	code := mustEncode(t, "damaged beyond repair", WithECC(ECCLow), WithoutECCBoost())
	opts := []RenderOption{WithForeground(color.White), WithBackground(color.Black)}
	damaged := *code
	damaged.modules = make([][]bool, code.size)
	for y := range damaged.modules {
		damaged.modules[y] = append([]bool(nil), code.modules[y]...)
	}
	for y := 9; y < code.size; y++ {
		for x := 9; x < code.size; x += 2 {
			damaged.modules[y][x] = !damaged.modules[y][x]
		}
	}
	if err := damaged.VerifyInverted(opts...); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("VerifyInverted error = %v, want ErrUnreadable", err)
	}
	if err := code.VerifyInverted(opts...); err != nil {
		t.Fatalf("undamaged code: %v", err)
	}
}

// TestSearchImageFixedPolarity checks that a fixed polarity reads only that
// one, so Verify and VerifyInverted cannot pass on the decoder's search of
// the other, and that the default search still reads both.
func TestSearchImageFixedPolarity(t *testing.T) {
	code := mustEncode(t, "light on dark", WithECC(ECCHigh))
	light := mustImage(t, code, WithForeground(color.White), WithBackground(color.Black))
	dark := mustImage(t, code)
	read := func(grid [][]bool, rel []float32) (*DecodeResult, error) {
		sd, err := symbol.ReadMatrix(grid, nil)
		if err != nil {
			return nil, err
		}
		return &DecodeResult{Version: sd.Version, ECC: ECC(sd.ECC), Mask: sd.Mask, codewords: sd.Codewords}, nil
	}

	res, err := searchImage(light, decodeConfig{fixedPolarity: true, inverted: true}, read)
	assertNoError(t, err)
	assertTrue(t, res.Inverted)

	if _, err := searchImage(light, decodeConfig{fixedPolarity: true}, read); err == nil {
		t.Fatal("dark polarity read a light-on-dark rendering")
	}
	if _, err := searchImage(dark, decodeConfig{fixedPolarity: true, inverted: true}, read); err == nil {
		t.Fatal("light polarity read a dark-on-light rendering")
	}

	res, err = searchImage(light, decodeConfig{}, read)
	assertNoError(t, err)
	assertTrue(t, res.Inverted)
	res, err = searchImage(dark, decodeConfig{}, read)
	assertNoError(t, err)
	assertFalse(t, res.Inverted)
}

// TestVerifyInvertedLeavesRenderingAlone checks that VerifyInverted, like
// Verify, only reads the rendering: PNG and SVG output with the same options
// do not change.
func TestVerifyInvertedLeavesRenderingAlone(t *testing.T) {
	code := mustEncode(t, "https://example.com/verify", WithECC(ECCHigh))
	opts := []RenderOption{WithForeground(color.White), WithBackground(color.Black), WithModuleShape(ModuleDot)}
	png, err := code.PNG(opts...)
	assertNoError(t, err)
	svg, err := code.SVG(opts...)
	assertNoError(t, err)

	assertNoError(t, code.VerifyInverted(opts...))
	gotPNG, err := code.PNG(opts...)
	assertNoError(t, err)
	gotSVG, err := code.SVG(opts...)
	assertNoError(t, err)
	if !bytes.Equal(gotPNG, png) || !bytes.Equal(gotSVG, svg) {
		t.Fatal("VerifyInverted changed the rendering")
	}

	// The default Verify still rejects the light-on-dark rendering, and the
	// inverted one its mirror.
	if err := code.Verify(opts...); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("Verify error = %v, want ErrUnreadable", err)
	}
	if err := code.VerifyInverted(); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("VerifyInverted of the default colors = %v, want ErrUnreadable", err)
	}
}

func TestLuminanceOverWhite(t *testing.T) {
	assertInDelta(t, 0, luminanceOverWhite(color.Black), 1e-9)
	assertInDelta(t, 1, luminanceOverWhite(color.White), 1e-9)
	assertInDelta(t, 1, luminanceOverWhite(color.Transparent), 1e-9)
}
