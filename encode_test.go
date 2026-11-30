package qr

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/piglig/go-qr/v2/payload"
)

func TestEncodeOptionValidation(t *testing.T) {
	tests := []struct {
		name string
		opts []EncodeOption
		want error
	}{
		{"unknown ECC", []EncodeOption{WithECC(ECC(4))}, ErrInvalidArgument},
		{"negative ECC", []EncodeOption{WithECC(ECC(-1))}, ErrInvalidArgument},
		{"min above max", []EncodeOption{WithVersionRange(5, 4)}, ErrInvalidVersion},
		{"min below 1", []EncodeOption{WithVersionRange(0, 4)}, ErrInvalidVersion},
		{"max above 40", []EncodeOption{WithVersionRange(1, 41)}, ErrInvalidVersion},
		{"mask too large", []EncodeOption{WithMask(8)}, ErrInvalidArgument},
		{"mask negative", []EncodeOption{WithMask(-1)}, ErrInvalidArgument},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Encode("x", tt.opts...); !errors.Is(err, tt.want) {
				t.Errorf("Encode error = %v, want %v", err, tt.want)
			}
			if _, err := EncodeBytes([]byte("x"), tt.opts...); !errors.Is(err, tt.want) {
				t.Errorf("EncodeBytes error = %v, want %v", err, tt.want)
			}
			if _, err := EncodeSegments(nil, tt.opts...); !errors.Is(err, tt.want) {
				t.Errorf("EncodeSegments error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestEncodeDefaults(t *testing.T) {
	code, err := Encode("HELLO WORLD 1234567890 HELLO WORLD")
	assertNoError(t, err)
	assertEqual(t, 2, code.Version())
	if code.ECC() < ECCMedium {
		t.Errorf("default ECC = %v, want at least M", code.ECC())
	}
	if code.Mask() < 0 || code.Mask() > 7 {
		t.Errorf("Mask() = %d, want 0..7", code.Mask())
	}
	assertEqual(t, 4*code.Version()+17, code.Size())
}

func TestEncodeECCBoost(t *testing.T) {
	boosted, err := Encode("1", WithECC(ECCLow))
	assertNoError(t, err)
	assertEqual(t, ECCHigh, boosted.ECC())

	exact, err := Encode("1", WithECC(ECCLow), WithoutECCBoost())
	assertNoError(t, err)
	assertEqual(t, ECCLow, exact.ECC())
}

func TestEncodeFixedVersionAndMask(t *testing.T) {
	code, err := Encode("hi", WithVersionRange(7, 7), WithMask(5))
	assertNoError(t, err)
	assertEqual(t, 7, code.Version())
	assertEqual(t, 5, code.Mask())
}

func TestEncodeMatchesExplicitSegments(t *testing.T) {
	text := "ABC123漢字abc"
	got, err := Encode(text, WithECC(ECCLow))
	assertNoError(t, err)
	segs, err := optSegs(text, ECCLow, MinVersion, MaxVersion)
	assertNoError(t, err)
	want, err := EncodeSegments(segs, WithECC(ECCLow))
	assertNoError(t, err)
	assertEqual(t, want, got)
}

func TestEncodeUTF8ECI(t *testing.T) {
	// ASCII text gets no ECI segment, so the option changes nothing.
	plain, _ := Encode("hello", WithMask(0))
	withECI, _ := Encode("hello", WithMask(0), WithUTF8ECI())
	assertEqual(t, plain, withECI)

	// Non-ASCII text gets an ECI 26 prefix: 12 more bits than without it.
	eci, _ := ECISegment(eciUTF8)
	text := "héllo wörld"
	code, err := Encode(text, WithUTF8ECI(), WithECC(ECCLow), WithoutECCBoost(), WithMask(0))
	assertNoError(t, err)
	segs, _ := optSegs(text, ECCLow, MinVersion, MaxVersion)
	want, err := EncodeSegments(append([]Segment{eci}, segs...), WithECC(ECCLow), WithoutECCBoost(), WithMask(0))
	assertNoError(t, err)
	assertEqual(t, want, code)
}

func TestEncodeUTF8ECICountsTowardCapacity(t *testing.T) {
	// Version 1-L holds 152 data bits: a 17-byte segment (12 + 136 bits)
	// fits, but not with the 12-bit ECI designator in front of it.
	text := strings.Repeat("é", 8) + "a"
	code, err := Encode(text, WithECC(ECCLow), WithVersionRange(1, 1))
	assertNoError(t, err)
	assertEqual(t, 1, code.Version())
	if _, err := Encode(text, WithECC(ECCLow), WithVersionRange(1, 1), WithUTF8ECI()); !errors.Is(err, ErrDataTooLong) {
		t.Errorf("error = %v, want ErrDataTooLong", err)
	}
}

func TestEncodeBytesUTF8ECI(t *testing.T) {
	code, err := EncodeBytes([]byte{0xC3, 0xA9}, WithUTF8ECI(), WithECC(ECCLow), WithMask(2))
	assertNoError(t, err)
	eci, _ := ECISegment(eciUTF8)
	want, _ := EncodeSegments([]Segment{eci, BytesSegment([]byte{0xC3, 0xA9})}, WithECC(ECCLow), WithMask(2))
	assertEqual(t, want, code)

	// ASCII needs no ECI, as with Encode.
	code, err = EncodeBytes([]byte("abc"), WithUTF8ECI(), WithECC(ECCLow), WithMask(2))
	assertNoError(t, err)
	want, _ = EncodeSegments([]Segment{BytesSegment([]byte("abc"))}, WithECC(ECCLow), WithMask(2))
	assertEqual(t, want, code)
}

func TestEncodeLatin1ECI(t *testing.T) {
	// "Café" in ISO-8859-1 ends in E9, not the C3 A9 of UTF-8.
	text := "Café"
	code := mustEncode(t, text, WithLatin1ECI(), WithECC(ECCLow), WithoutECCBoost(), WithMask(0))

	eci, _ := ECISegment(eciLatin1)
	want, err := EncodeSegments([]Segment{eci, BytesSegment([]byte{'C', 'a', 'f', 0xE9})},
		WithECC(ECCLow), WithoutECCBoost(), WithMask(0))
	assertNoError(t, err)
	assertEqual(t, want, code)

	// The decoded text is the original, from an ECI 3 byte segment whose
	// payload ends in E9.
	res, err := Decode(mustImage(t, code, WithScale(4)))
	assertNoError(t, err)
	assertEqual(t, text, res.Text)
	assertEqual(t, ModeECI, res.Segments[0].Mode)
	assertEqual(t, eciLatin1, res.Segments[0].ECI)
	assertEqual(t, ModeByte, res.Segments[1].Mode)
	assertEqual(t, eciLatin1, res.Segments[1].ECI)
	assertEqual(t, []byte{'C', 'a', 'f', 0xE9}, res.Segments[1].Data)
}

func TestEncodeLatin1ECIKeepsCheaperModes(t *testing.T) {
	// Digits and uppercase Latin-1 letters stay in numeric and alphanumeric
	// segments; only the lowercase "Café" needs a byte segment, which the
	// ECI governs.
	code := mustEncode(t, "ORDER 42 Café", WithLatin1ECI(), WithECC(ECCLow), WithoutECCBoost())

	res, err := Decode(mustImage(t, code, WithScale(4)))
	assertNoError(t, err)
	assertEqual(t, "ORDER 42 Café", res.Text)

	var modes []Mode
	var byteData []byte
	for _, s := range res.Segments {
		modes = append(modes, s.Mode)
		if s.Mode == ModeByte {
			byteData = append(byteData, s.Data...)
			assertEqual(t, eciLatin1, s.ECI)
		}
	}
	assertEqual(t, []Mode{ModeECI, ModeAlphanumeric, ModeByte}, modes)
	assertEqual(t, []byte{'a', 'f', 0xE9}, byteData)
	assertEqual(t, []byte("ORDER 42 C"), res.Segments[1].Data)
}

func TestEncodeLatin1ECIASCII(t *testing.T) {
	// Plain ASCII needs no ECI designator, and the option changes nothing.
	plain, err := Encode("hello", WithMask(0))
	assertNoError(t, err)
	withECI, err := Encode("hello", WithLatin1ECI(), WithMask(0))
	assertNoError(t, err)
	assertEqual(t, plain, withECI)
}

func TestEncodeLatin1ECISimpleSegmentation(t *testing.T) {
	code := mustEncode(t, "Café", WithLatin1ECI(), WithSimpleSegmentation(), WithECC(ECCLow), WithoutECCBoost())
	eci, _ := ECISegment(eciLatin1)
	want, err := EncodeSegments([]Segment{eci, BytesSegment([]byte{'C', 'a', 'f', 0xE9})},
		WithECC(ECCLow), WithoutECCBoost())
	assertNoError(t, err)
	assertEqual(t, want, code)
}

func TestEncodeLatin1ECIUnencodable(t *testing.T) {
	// '€' (U+20AC) is outside ISO-8859-1: an error, not a silent replacement.
	for _, text := range []string{"10 €", "€", "Café €", "日本"} {
		if _, err := Encode(text, WithLatin1ECI()); !errors.Is(err, ErrUnencodableChar) {
			t.Errorf("Encode(%q) error = %v, want ErrUnencodableChar", text, err)
		}
		if _, err := Encode(text, WithLatin1ECI(), WithSimpleSegmentation()); !errors.Is(err, ErrUnencodableChar) {
			t.Errorf("simple Encode(%q) error = %v, want ErrUnencodableChar", text, err)
		}
	}
	// Invalid UTF-8 is not a set of Latin-1 characters either.
	if _, err := Encode("bad\xff\xfe", WithLatin1ECI()); !errors.Is(err, ErrUnencodableChar) {
		t.Errorf("invalid UTF-8 error = %v, want ErrUnencodableChar", err)
	}
	// Text that fits still encodes, so the error is about the character.
	if _, err := Encode("Crème brûlée", WithLatin1ECI()); err != nil {
		t.Errorf("Encode(Crème brûlée) error = %v", err)
	}
}

func TestEncodeLatin1ECIConflictsWithUTF8(t *testing.T) {
	_, err := Encode("Café", WithLatin1ECI(), WithUTF8ECI())
	if !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("error = %v, want ErrInvalidArgument", err)
	}
}

func TestEncodeLatin1ECISize(t *testing.T) {
	// ISO-8859-1 uses one byte per character where UTF-8 uses two, so a
	// run of accented letters needs fewer bytes and can fit a smaller version.
	text := strings.Repeat("é", 20)
	utf8Code := mustEncode(t, text, WithECC(ECCLow), WithoutECCBoost())
	latin1Code := mustEncode(t, text, WithLatin1ECI(), WithECC(ECCLow), WithoutECCBoost())
	if latin1Code.Version() >= utf8Code.Version() {
		t.Errorf("Latin-1 version %d is not smaller than UTF-8 version %d", latin1Code.Version(), utf8Code.Version())
	}
}

func TestEncodeStructuredLatin1(t *testing.T) {
	text := strings.Repeat("Café crème 0123456789 ", 6)
	codes, err := EncodeStructured(text, WithLatin1ECI(), WithECC(ECCLow), WithVersionRange(1, 2))
	assertNoError(t, err)
	if len(codes) < 2 {
		t.Fatalf("got %d symbols, want a sequence", len(codes))
	}
	results := decodeAll(t, codes)
	// Every symbol declares ISO-8859-1, and the parity is over the Latin-1
	// bytes, not the UTF-8 ones.
	var parity byte
	for _, b := range latin1Bytes(text) {
		parity ^= b
	}
	for i, r := range results {
		if r.StructuredAppend == nil || r.StructuredAppend.Parity != parity {
			t.Fatalf("symbol %d parity = %+v, want %#x", i, r.StructuredAppend, parity)
		}
		for _, s := range r.Segments {
			if s.Mode == ModeByte && s.ECI != eciLatin1 {
				t.Fatalf("symbol %d byte segment ECI = %d, want %d", i, s.ECI, eciLatin1)
			}
		}
	}
	got, err := JoinStructuredAppend(results...)
	assertNoError(t, err)
	assertEqual(t, text, got)
}

func TestEncodeSegmentsTooLongCount(t *testing.T) {
	// A byte segment longer than any 16-bit count indicator can describe.
	_, err := EncodeSegments([]Segment{BytesSegment(make([]byte, 1<<16))})
	if !errors.Is(err, ErrDataTooLong) {
		t.Fatalf("error = %v, want ErrDataTooLong", err)
	}
}

func TestECCString(t *testing.T) {
	for e, want := range map[ECC]string{ECCLow: "L", ECCMedium: "M", ECCQuartile: "Q", ECCHigh: "H", ECC(9): "ECC(9)"} {
		assertEqual(t, want, e.String())
	}
}

func TestCodeModuleOutOfRange(t *testing.T) {
	code, err := Encode("x")
	assertNoError(t, err)
	for _, p := range [][2]int{{-1, 0}, {0, -1}, {code.Size(), 0}, {0, code.Size()}} {
		if code.Module(p[0], p[1]) {
			t.Errorf("Module(%d, %d) = true outside the symbol", p[0], p[1])
		}
	}
	if !code.Module(0, 0) {
		t.Error("Module(0, 0) should be the dark finder corner")
	}
}

func BenchmarkEncode(b *testing.B) {
	for _, c := range []struct{ name, text string }{
		{"v1", "HELLO WORLD"},
		{"v4", "https://github.com/piglig/go-qr?ref=bench&v=1"},
		{"v20", strings.Repeat("The quick brown fox jumps over the lazy dog. ", 15)},
		{"v40", strings.Repeat("The quick brown fox jumps over the lazy dog. ", 50)},
	} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := Encode(c.text); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestEncodeText_DataTooLongWrapsSentinel(t *testing.T) {
	// 5000 alphanumeric chars exceed the capacity of every version/ECC level.
	long := strings.Repeat("A", 5000)
	_, err := encodeText(long, ECCHigh)
	if err == nil {
		t.Fatal("expected an error for over-long data")
	}
	if !errors.Is(err, ErrDataTooLong) {
		t.Errorf("expected errors.Is(err, ErrDataTooLong), got %v", err)
	}
}

// TestPayloadRoundTrip renders each payload type, decodes the image and
// parses the text back.
func TestPayloadRoundTrip(t *testing.T) {
	for _, p := range []payload.Payload{
		payload.WiFi{SSID: "café;net", Password: "p:w", Auth: payload.WPA},
		payload.Contact{Name: "山田 太郎", GivenName: "太郎", FamilyName: "山田", Phones: []string{"+81 3 1234 5678"}, Emails: []string{"taro@example.jp"}},
		payload.OTP{Type: payload.TOTP, Issuer: "Example", Account: "alice@example.com", Secret: "JBSWY3DPEHPK3PXP", Digits: 8},
		payload.Event{Summary: "Launch", Start: time.Date(2026, 10, 7, 10, 0, 0, 0, time.UTC), End: time.Date(2026, 10, 7, 11, 0, 0, 0, time.UTC)},
		payload.EPC{Name: "Red Cross", IBAN: "BE72000000001616", Amount: 2500, Text: "Donation"},
	} {
		code := mustEncode(t, p.String(), WithECC(ECCMedium))
		res, err := Decode(mustImage(t, code, WithScale(4)))
		if err != nil {
			t.Fatalf("%T: %v", p, err)
		}
		got, err := payload.Parse(res.Text)
		if err != nil {
			t.Fatalf("%T: Parse: %v", p, err)
		}
		if !reflect.DeepEqual(got, p) {
			t.Errorf("%T round trip:\n got %#v\nwant %#v", p, got, p)
		}
	}
}
