package qr

import (
	"bytes"
	"fmt"
	"image/color"

	"github.com/piglig/go-qr/v2/internal/detect"
	"github.com/piglig/go-qr/v2/internal/render"
	"github.com/piglig/go-qr/v2/internal/symbol"
)

// minSymbolContrast is the smallest luminance difference between the light
// and dark modules, as a fraction of full scale, that Verify accepts. It is
// the ISO/IEC 15415 symbol contrast threshold for grade C; phone cameras
// struggle below it even though this package's decoder may not.
const minSymbolContrast = 0.40

// Verify renders the code with opts, as Image would, decodes the result and
// checks that it carries exactly the code's data. It also rejects color
// choices that phone scanners commonly fail on even when this package's
// decoder succeeds: any dark color (the foreground, both ends of a
// gradient, finder colors) that is lighter than the background or has less
// than 40% luminance contrast with it. Use it to check custom
// colors or a logo before publishing a code.
//
// Verify checks the raster rendering; SVG output with the same options draws
// the same modules. The error wraps ErrUnreadable when the rendering is not
// readable, or ErrInvalidArgument or ErrLogoTooLarge for invalid options.
// For a code drawn light on dark, use VerifyInverted.
func (c *Code) Verify(opts ...RenderOption) error {
	return c.verify(false, opts)
}

// VerifyInverted is Verify for codes drawn light on dark, as a dark page or
// terminal shows them: WithForeground light and WithBackground dark. It
// checks the colors in that direction, every color that dark modules are
// painted with being at least 40% lighter than the background, and decodes
// the raster rendering as light modules on a dark background, only that way
// and by hard decisions only, as the readers that accept inverted symbols
// do.
//
// A rendering in the default colors fails, since it reads dark on light, as
// do low contrast and rendering that decodes to other data. Translucent
// colors are measured as they render, the foreground over the background and
// the background over white, so a transparent background fails: it shows as
// white. Many scanners read only dark codes on light: give a code shown in a
// dark interface a dark version too, and use Verify for the one meant for
// phone cameras. Since v2.8.
func (c *Code) VerifyInverted(opts ...RenderOption) error {
	return c.verify(true, opts)
}

// verify checks the colors of the rendering and decodes it against the
// data, as light modules on dark if inverted.
func (c *Code) verify(inverted bool, opts []RenderOption) error {
	cfg, err := newRenderConfig(opts)
	if err != nil {
		return err
	}
	if err := checkContrast(&cfg, inverted); err != nil {
		return err
	}
	img, err := c.renderRGBA(&cfg)
	if err != nil {
		return err
	}
	// Only hard decisions count: a design must scan with readers that do
	// not decode softly, as most do not. An inverted code is searched for
	// as light modules on dark only: a code in the default colors must not
	// pass VerifyInverted, nor an inverted one Verify.
	cfgDecode := decodeConfig{}
	if inverted {
		cfgDecode = decodeConfig{fixedPolarity: true, inverted: true}
	}
	got, err := searchImage(img, cfgDecode, func(grid [][]bool, rel []float32) (*DecodeResult, error) {
		if rel != nil {
			return nil, fmt.Errorf("%w: only soft decoding reads it", ErrDecodeFailed)
		}
		sd, err := symbol.ReadMatrix(grid, nil)
		if err != nil {
			return nil, err
		}
		return &DecodeResult{Version: sd.Version, ECC: ECC(sd.ECC), Mask: sd.Mask, codewords: sd.Codewords}, nil
	})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	want, err := symbol.ReadMatrix(c.modules, nil)
	if err != nil {
		return fmt.Errorf("%w: the symbol's own modules do not decode: %v", ErrUnreadable, err)
	}
	if !bytes.Equal(got.codewords, want.Codewords) {
		return fmt.Errorf("%w: rendering decodes to different data", ErrUnreadable)
	}
	return nil
}

// checkContrast rejects colors that scanners commonly fail on. A rendering
// dark on light needs every color dark modules are painted with to be at
// least minSymbolContrast darker than the background; one light on dark
// needs them at least minSymbolContrast lighter. Translucent colors count as
// composited over the background when inverted, as they show there; dark on
// light they count over white, as before.
func checkContrast(cfg *renderConfig, inverted bool) error {
	bg := luminanceOverWhite(cfg.BG)
	for _, dark := range cfg.DarkColors() {
		contrast := bg - luminanceOverWhite(dark)
		if inverted {
			contrast = luminanceOver(dark, cfg.BG) - bg
		}
		switch {
		case contrast < 0 && inverted:
			return fmt.Errorf("%w: color %s is darker than the background; light modules must be lighter than it", ErrUnreadable, render.ColorToSVG(dark))
		case contrast < 0:
			return fmt.Errorf("%w: dark color %s is lighter than the background; many scanners cannot read inverted codes", ErrUnreadable, render.ColorToSVG(dark))
		case contrast < minSymbolContrast && inverted:
			return fmt.Errorf("%w: contrast of %s is %.0f%%, below the %.0f%% scanners need for light modules on a dark background", ErrUnreadable, render.ColorToSVG(dark), contrast*100, minSymbolContrast*100)
		case contrast < minSymbolContrast:
			return fmt.Errorf("%w: contrast of %s is %.0f%%, below the %.0f%% scanners need", ErrUnreadable, render.ColorToSVG(dark), contrast*100, minSymbolContrast*100)
		}
	}
	return nil
}

// luminanceOver returns the relative luminance, from 0 to 1, of translucent
// c composited over bg, as a renderer paints c over it and as detect.ToLuma
// reads the result, which takes translucent pixels over white.
func luminanceOver(c, bg color.Color) float64 {
	b := color.RGBAModel.Convert(bg).(color.RGBA)
	d := color.RGBAModel.Convert(c).(color.RGBA)
	back := uint32(255 - d.A)
	r := min(255, uint32(d.R)+uint32(b.R)*back/255)
	g := min(255, uint32(d.G)+uint32(b.G)*back/255)
	bl := min(255, uint32(d.B)+uint32(b.B)*back/255)
	return float64(detect.LumaPremul(r, g, bl, 255)) / 255
}

// luminanceOverWhite returns the relative luminance, from 0 to 1, of c
// composited over white.
func luminanceOverWhite(c color.Color) float64 {
	r, g, b, a := c.RGBA()
	return float64(detect.LumaPremul(r>>8, g>>8, b>>8, a>>8)) / 255
}
