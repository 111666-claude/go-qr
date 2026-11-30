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
		{"FNC1 second position one digit", []EncodeOption{WithFNC1SecondPosition("1")}, ErrInvalidArgument},
		{"FNC1 second position three digits", []EncodeOption{WithFNC1SecondPosition("123")}, ErrInvalidArgument},
		{"FNC1 second position two letters", []EncodeOption{WithFNC1SecondPosition("AB")}, ErrInvalidArgument},
		{"FNC1 second position letter and digit", []EncodeOption{WithFNC1SecondPosition("1A")}, ErrInvalidArgument},
		{"FNC1 second position not ASCII", []EncodeOption{WithFNC1SecondPosition("é")}, ErrInvalidArgument},
		{"FNC1 both positions", []EncodeOption{WithGS1(), WithFNC1SecondPosition("05")}, ErrInvalidArgument},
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

func TestEncodeFNC1SecondPosition(t *testing.T) {
	// The indicator is the 8-bit codeword after the mode indicator: the
	// value of a two-digit number plus 100, or the ASCII value of a letter
	// (ISO/IEC 18004 §7.4.8).
	seg05 := fnc1SecondSegment("05")
	assertEqual(t, ModeFNC1Second, seg05.Mode())
	assertEqual(t, []byte{105}, seg05.data.Bytes())
	segA := fnc1SecondSegment("A")
	assertEqual(t, []byte{byte('A')}, segA.data.Bytes())

	// Encode writes the indicator segment before the data, exactly like the
	// explicit segments.
	for _, indicator := range []string{"05", "A"} {
		const text = "01095011015300031725010110ABC123"
		code, err := Encode(text, WithFNC1SecondPosition(indicator), WithECC(ECCLow), WithoutECCBoost(), WithMask(0))
		assertNoError(t, err)
		segs, _ := optSegs(text, ECCLow, MinVersion, MaxVersion)
		want, err := EncodeSegments(append([]Segment{fnc1SecondSegment(indicator)}, segs...), WithECC(ECCLow), WithoutECCBoost(), WithMask(0))
		assertNoError(t, err)
		assertEqual(t, want, code)
	}
}

func TestEncodeFNC1SecondPositionCountsTowardCapacity(t *testing.T) {
	// Version 1-L holds 152 data bits: a 17-byte segment (12 + 136 bits)
	// fits, but not with the 12-bit FNC1 indicator in front of it.
	text := strings.Repeat("é", 8) + "a"
	code, err := Encode(text, WithECC(ECCLow), WithVersionRange(1, 1))
	assertNoError(t, err)
	assertEqual(t, 1, code.Version())
	if _, err := Encode(text, WithECC(ECCLow), WithVersionRange(1, 1), WithFNC1SecondPosition("05")); !errors.Is(err, ErrDataTooLong) {
		t.Errorf("error = %v, want ErrDataTooLong", err)
	}
}

func TestEncodeFNC1SecondPositionWithECI(t *testing.T) {
	// The FNC1 indicator precedes the ECI designator.
	const text = "héllo wörld"
	code, err := Encode(text, WithFNC1SecondPosition("A"), WithUTF8ECI(), WithECC(ECCLow), WithoutECCBoost(), WithMask(0))
	assertNoError(t, err)
	eci, _ := ECISegment(eciUTF8)
	segs, _ := optSegs(text, ECCLow, MinVersion, MaxVersion)
	want, err := EncodeSegments(append([]Segment{fnc1SecondSegment("A"), eci}, segs...), WithECC(ECCLow), WithoutECCBoost(), WithMask(0))
	assertNoError(t, err)
	assertEqual(t, want, code)
}

func TestEncodeStructuredFNC1SecondPosition(t *testing.T) {
	// Every symbol of the sequence carries the structured append header and
	// then the FNC1 indicator.
	text := strings.Repeat("FNC1 second position with structured append. ", 4)
	codes, err := EncodeStructured(text, WithFNC1SecondPosition("05"), WithVersionRange(1, 2))
	assertNoError(t, err)
	if len(codes) < 2 {
		t.Fatalf("got %d symbol, want a sequence", len(codes))
	}
	for i, code := range codes {
		res := mustDecode(t, mustImage(t, code, WithScale(4)), WithFastPathOnly())
		if res.StructuredAppend == nil || res.StructuredAppend.Index != i || res.StructuredAppend.Total != len(codes) {
			t.Errorf("symbol %d: StructuredAppend = %+v", i, res.StructuredAppend)
		}
		assertEqual(t, "05", res.FNC1SecondPosition)
	}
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
