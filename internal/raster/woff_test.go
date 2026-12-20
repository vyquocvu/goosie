package raster

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"image"
	"os"
	"testing"

	"github.com/andybalholm/brotli"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/vyquocvu/goosie/internal/frame"
)

func testSFNTTables(tb testing.TB, data []byte) (uint32, []sfntTable) {
	tb.Helper()
	if len(data) < 12 {
		tb.Fatalf("sfnt data too short: %d", len(data))
	}
	flavor := binary.BigEndian.Uint32(data)
	numTables := int(binary.BigEndian.Uint16(data[4:]))
	if len(data) < 12+16*numTables {
		tb.Fatalf("sfnt directory truncated: %d tables in %d bytes", numTables, len(data))
	}
	tables := make([]sfntTable, 0, numTables)
	for i := 0; i < numTables; i++ {
		rec := data[12+i*16:]
		tag := binary.BigEndian.Uint32(rec)
		offset := int(binary.BigEndian.Uint32(rec[8:]))
		length := int(binary.BigEndian.Uint32(rec[12:]))
		if offset < 0 || length < 0 || offset > len(data)-length {
			tb.Fatalf("sfnt table %08x out of bounds: offset %d length %d size %d", tag, offset, length, len(data))
		}
		tables = append(tables, sfntTable{tag: tag, data: data[offset : offset+length]})
	}
	return flavor, tables
}

func encodeTestWOFF1(tb testing.TB, flavor uint32, tables []sfntTable) []byte {
	tb.Helper()
	type record struct {
		tag        uint32
		offset     uint32
		compLength uint32
		origLength uint32
	}
	dirLen := 44 + 20*len(tables)
	records := make([]record, len(tables))
	body := make([]byte, 0)
	for i, tbl := range tables {
		var compressed bytes.Buffer
		zw := zlib.NewWriter(&compressed)
		if _, err := zw.Write(tbl.data); err != nil {
			tb.Fatalf("zlib write: %v", err)
		}
		if err := zw.Close(); err != nil {
			tb.Fatalf("zlib close: %v", err)
		}
		stored := tbl.data
		if compressed.Len() < len(tbl.data) {
			stored = compressed.Bytes()
		}
		records[i] = record{
			tag:        tbl.tag,
			offset:     uint32(dirLen + len(body)),
			compLength: uint32(len(stored)),
			origLength: uint32(len(tbl.data)),
		}
		body = append(body, stored...)
		for len(body)&3 != 0 {
			body = append(body, 0)
		}
	}
	out := make([]byte, dirLen, dirLen+len(body))
	binary.BigEndian.PutUint32(out[0:], woff1Signature)
	binary.BigEndian.PutUint32(out[4:], flavor)
	binary.BigEndian.PutUint32(out[8:], uint32(dirLen+len(body)))
	binary.BigEndian.PutUint16(out[12:], uint16(len(tables)))
	binary.BigEndian.PutUint32(out[16:], uint32(12+16*len(tables)+len(body)))
	off := 44
	for _, rec := range records {
		binary.BigEndian.PutUint32(out[off:], rec.tag)
		binary.BigEndian.PutUint32(out[off+4:], rec.offset)
		binary.BigEndian.PutUint32(out[off+8:], rec.compLength)
		binary.BigEndian.PutUint32(out[off+12:], rec.origLength)
		binary.BigEndian.PutUint32(out[off+16:], 0)
		off += 20
	}
	return append(out, body...)
}

func appendBase128(dst []byte, v uint32) []byte {
	var tmp [5]byte
	n := 0
	for {
		tmp[n] = byte(v & 0x7f)
		v >>= 7
		n++
		if v == 0 {
			break
		}
	}
	for i := n - 1; i >= 0; i-- {
		b := tmp[i]
		if i != 0 {
			b |= 0x80
		}
		dst = append(dst, b)
	}
	return dst
}

func encodeTestWOFF2(tb testing.TB, flavor uint32, tables []sfntTable) []byte {
	tb.Helper()
	dir := make([]byte, 0)
	raw := make([]byte, 0)
	for _, tbl := range tables {
		flags := byte(63)
		if tbl.tag == sfntGlyfTag || tbl.tag == sfntLocaTag {
			flags |= 3 << 6
		}
		dir = append(dir, flags)
		dir = appendU32(dir, tbl.tag)
		dir = appendBase128(dir, uint32(len(tbl.data)))
		raw = append(raw, tbl.data...)
	}
	var compressed bytes.Buffer
	bw := brotli.NewWriter(&compressed)
	if _, err := bw.Write(raw); err != nil {
		tb.Fatalf("brotli write: %v", err)
	}
	if err := bw.Close(); err != nil {
		tb.Fatalf("brotli close: %v", err)
	}
	total := 48 + len(dir) + compressed.Len()
	out := make([]byte, 48, total)
	binary.BigEndian.PutUint32(out[0:], woff2Signature)
	binary.BigEndian.PutUint32(out[4:], flavor)
	binary.BigEndian.PutUint32(out[8:], uint32(total))
	binary.BigEndian.PutUint16(out[12:], uint16(len(tables)))
	binary.BigEndian.PutUint32(out[16:], uint32(12+16*len(tables)+len(raw)))
	binary.BigEndian.PutUint32(out[20:], uint32(compressed.Len()))
	out = append(out, dir...)
	return append(out, compressed.Bytes()...)
}

func assertTablesEqual(t *testing.T, want, got []sfntTable) {
	t.Helper()
	byTag := make(map[uint32][]byte, len(got))
	for _, tbl := range got {
		byTag[tbl.tag] = tbl.data
	}
	if len(want) != len(got) {
		t.Fatalf("table count = %d, want %d", len(got), len(want))
	}
	for _, tbl := range want {
		gotData, ok := byTag[tbl.tag]
		if !ok {
			t.Fatalf("missing table %08x", tbl.tag)
		}
		wantData := tbl.data
		if tbl.tag == sfntHeadTag && len(wantData) >= 12 && len(gotData) >= 12 {
			wantData = append([]byte(nil), wantData...)
			gotData = append([]byte(nil), gotData...)
			for i := 8; i < 12; i++ {
				wantData[i] = 0
				gotData[i] = 0
			}
		}
		if !bytes.Equal(wantData, gotData) {
			t.Fatalf("table %08x differs: got %d bytes, want %d", tbl.tag, len(gotData), len(wantData))
		}
	}
}

func TestWOFF1RoundTrip(t *testing.T) {
	flavor, tables := testSFNTTables(t, goregular.TTF)
	encoded := encodeTestWOFF1(t, flavor, tables)
	decoded, err := decodeFontData(encoded)
	if err != nil {
		t.Fatalf("decodeFontData: %v", err)
	}
	if sum := tableChecksum(decoded); sum != 0xb1b0afba {
		t.Fatalf("font checksum = %08x, want b1b0afba", sum)
	}
	if _, err := opentype.Parse(decoded); err != nil {
		t.Fatalf("opentype.Parse: %v", err)
	}
	gotFlavor, gotTables := testSFNTTables(t, decoded)
	if gotFlavor != flavor {
		t.Fatalf("flavor = %08x, want %08x", gotFlavor, flavor)
	}
	assertTablesEqual(t, tables, gotTables)
}

func TestWOFF2UntransformedRoundTrip(t *testing.T) {
	flavor, tables := testSFNTTables(t, goregular.TTF)
	encoded := encodeTestWOFF2(t, flavor, tables)
	decoded, err := decodeFontData(encoded)
	if err != nil {
		t.Fatalf("decodeFontData: %v", err)
	}
	if sum := tableChecksum(decoded); sum != 0xb1b0afba {
		t.Fatalf("font checksum = %08x, want b1b0afba", sum)
	}
	if _, err := opentype.Parse(decoded); err != nil {
		t.Fatalf("opentype.Parse: %v", err)
	}
	gotFlavor, gotTables := testSFNTTables(t, decoded)
	if gotFlavor != flavor {
		t.Fatalf("flavor = %08x, want %08x", gotFlavor, flavor)
	}
	assertTablesEqual(t, tables, gotTables)
}

func glyphAlpha(mask image.Image, p image.Point, dr image.Rectangle) []byte {
	out := make([]byte, 0, dr.Dx()*dr.Dy())
	for y := dr.Min.Y; y < dr.Max.Y; y++ {
		for x := dr.Min.X; x < dr.Max.X; x++ {
			_, _, _, a := mask.At(p.X+x, p.Y+y).RGBA()
			out = append(out, byte(a>>8))
		}
	}
	return out
}

func TestWOFF2TransformedFixtures(t *testing.T) {
	cases := []struct {
		name string
		path string
	}{
		{"shortLoca", "testdata/transformed.woff2"},
		{"longLoca", "testdata/transformed-longloca.woff2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testWOFF2TransformedFixture(t, tc.path)
		})
	}
}

func testWOFF2TransformedFixture(t *testing.T, path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	decoded, err := decodeFontData(data)
	if err != nil {
		t.Fatalf("decodeFontData: %v", err)
	}
	if sum := tableChecksum(decoded); sum != 0xb1b0afba {
		t.Fatalf("font checksum = %08x, want b1b0afba", sum)
	}
	got, err := opentype.Parse(decoded)
	if err != nil {
		t.Fatalf("opentype.Parse: %v", err)
	}
	want, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatalf("opentype.Parse source: %v", err)
	}
	opts := &opentype.FaceOptions{Size: 18, DPI: 72, Hinting: font.HintingNone}
	gotFace, err := opentype.NewFace(got, opts)
	if err != nil {
		t.Fatalf("NewFace decoded: %v", err)
	}
	wantFace, err := opentype.NewFace(want, opts)
	if err != nil {
		t.Fatalf("NewFace source: %v", err)
	}
	runes := []rune{'A', 'Z', 'a', 'z', 'À', 'É', 'ß', 'ÿ', 'é'}
	compared := 0
	for _, r := range runes {
		wantDR, wantMask, wantP, wantAdv, wantOK := wantFace.Glyph(fixed.Point26_6{}, r)
		if !wantOK {
			continue
		}
		gotDR, gotMask, gotP, gotAdv, gotOK := gotFace.Glyph(fixed.Point26_6{}, r)
		if !gotOK {
			t.Fatalf("decoded font has no glyph for %q", r)
		}
		if gotDR != wantDR || gotAdv != wantAdv {
			t.Fatalf("glyph %q bounds/advance = %v/%d, want %v/%d", r, gotDR, gotAdv, wantDR, wantAdv)
		}
		if !bytes.Equal(glyphAlpha(gotMask, gotP, gotDR), glyphAlpha(wantMask, wantP, wantDR)) {
			t.Fatalf("glyph %q mask differs", r)
		}
		compared++
	}
	if compared == 0 {
		t.Fatal("no glyphs compared")
	}
}

func TestTripletDecoding(t *testing.T) {
	cases := []struct {
		flag   int
		src    []byte
		dx, dy int
	}{
		{0, []byte{5}, 0, -5},
		{1, []byte{5}, 0, 5},
		{2, []byte{5}, 0, -261},
		{3, []byte{5}, 0, 261},
		{9, []byte{7}, 0, 1031},
		{10, []byte{7}, -7, 0},
		{11, []byte{7}, 7, 0},
		{19, []byte{7}, 1031, 0},
		{20, []byte{0x12}, -2, -3},
		{23, []byte{0x12}, 2, 3},
		{83, []byte{0xff}, 64, 64},
		{84, []byte{5, 7}, -6, -8},
		{87, []byte{5, 7}, 6, 8},
		{96, []byte{5, 7}, -262, -8},
		{119, []byte{5, 7}, 518, 520},
		{120, []byte{0x12, 0x34, 0x56}, -291, -1110},
		{123, []byte{0x12, 0x34, 0x56}, 291, 1110},
		{124, []byte{0x12, 0x34, 0x56, 0x78}, -0x1234, -0x5678},
		{127, []byte{0x12, 0x34, 0x56, 0x78}, 0x1234, 0x5678},
	}
	for _, tc := range cases {
		dx, dy := decodeTripletValues(tc.flag, tc.src)
		if dx != tc.dx || dy != tc.dy {
			t.Errorf("flag %d src %x = (%d,%d), want (%d,%d)", tc.flag, tc.src, dx, dy, tc.dx, tc.dy)
		}
	}
	counts := map[int]int{0: 1, 83: 1, 84: 2, 119: 2, 120: 3, 123: 3, 124: 4, 127: 4}
	for flag, want := range counts {
		if got := tripletByteCount(flag); got != want {
			t.Errorf("tripletByteCount(%d) = %d, want %d", flag, got, want)
		}
	}
}

func TestMalformedFontData(t *testing.T) {
	_, tables := testSFNTTables(t, goregular.TTF)
	validWOFF1 := encodeTestWOFF1(t, 0x00010000, tables)
	validWOFF2 := encodeTestWOFF2(t, 0x00010000, tables)

	oversizedWOFF1 := make([]byte, 64)
	binary.BigEndian.PutUint32(oversizedWOFF1[0:], woff1Signature)
	binary.BigEndian.PutUint32(oversizedWOFF1[4:], 0x00010000)
	binary.BigEndian.PutUint32(oversizedWOFF1[8:], uint32(len(oversizedWOFF1)))
	binary.BigEndian.PutUint16(oversizedWOFF1[12:], 1)
	binary.BigEndian.PutUint32(oversizedWOFF1[44:], sfntGlyfTag)
	binary.BigEndian.PutUint32(oversizedWOFF1[48:], 64)
	binary.BigEndian.PutUint32(oversizedWOFF1[52:], 0)
	binary.BigEndian.PutUint32(oversizedWOFF1[56:], maxDecodedFontBytes+1)

	oversizedWOFF2 := make([]byte, 48)
	binary.BigEndian.PutUint32(oversizedWOFF2[0:], woff2Signature)
	binary.BigEndian.PutUint32(oversizedWOFF2[4:], 0x00010000)
	binary.BigEndian.PutUint32(oversizedWOFF2[8:], 57)
	binary.BigEndian.PutUint16(oversizedWOFF2[12:], 1)
	oversizedWOFF2 = append(oversizedWOFF2, 63)
	oversizedWOFF2 = appendU32(oversizedWOFF2, sfntGlyfTag)
	oversizedWOFF2 = appendBase128(oversizedWOFF2, maxDecodedFontBytes+1)

	badBase128 := make([]byte, 48)
	binary.BigEndian.PutUint32(badBase128[0:], woff2Signature)
	binary.BigEndian.PutUint32(badBase128[4:], 0x00010000)
	binary.BigEndian.PutUint32(badBase128[8:], 58)
	binary.BigEndian.PutUint16(badBase128[12:], 1)
	badBase128 = append(badBase128, 63)
	badBase128 = appendU32(badBase128, sfntGlyfTag)
	badBase128 = append(badBase128, 0x80)

	garbageBrotli := make([]byte, 48)
	binary.BigEndian.PutUint32(garbageBrotli[0:], woff2Signature)
	binary.BigEndian.PutUint32(garbageBrotli[4:], 0x00010000)
	binary.BigEndian.PutUint32(garbageBrotli[8:], 61)
	binary.BigEndian.PutUint16(garbageBrotli[12:], 1)
	binary.BigEndian.PutUint32(garbageBrotli[20:], 5)
	garbageBrotli = append(garbageBrotli, 63)
	garbageBrotli = appendU32(garbageBrotli, sfntGlyfTag)
	garbageBrotli = appendBase128(garbageBrotli, 4)
	garbageBrotli = append(garbageBrotli, 1, 2, 3, 4, 5)

	cases := []struct {
		name string
		data []byte
	}{
		{"truncatedWOFF1Header", validWOFF1[:40]},
		{"truncatedWOFF1Table", validWOFF1[:len(validWOFF1)-64]},
		{"oversizedWOFF1Table", oversizedWOFF1},
		{"truncatedWOFF2Header", validWOFF2[:30]},
		{"oversizedWOFF2Table", oversizedWOFF2},
		{"badBase128WOFF2", badBase128},
		{"garbageBrotliWOFF2", garbageBrotli},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := decodeFontData(tc.data); err == nil {
				t.Fatalf("decodeFontData(%s) = nil error", tc.name)
			}
		})
	}
}

func TestTruncatedTransformedGlyf(t *testing.T) {
	data := make([]byte, 0, 64)
	data = appendU16(data, 0)
	data = appendU16(data, 0)
	data = appendU16(data, 1)
	data = appendU16(data, 0)
	for _, size := range []uint32{2, 1, 1, 1, 0, 4, 0} {
		data = appendU32(data, size)
	}
	data = appendU16(data, 1)
	data = append(data, 1)
	data = append(data, 0)
	data = append(data, 0)
	data = append(data, 0x80, 0, 0, 0)
	if _, _, _, err := decodeWOFF2Glyf(data, 4); err == nil {
		t.Fatal("decodeWOFF2Glyf(truncated) = nil error")
	}
}

func TestWOFFRoundTripSystemFont(t *testing.T) {
	data, err := os.ReadFile(systemFontDir + "/Times New Roman.ttf")
	if err != nil {
		t.Skip("system font not available")
	}
	if len(data) < 4 || string(data[:4]) == "ttcf" {
		t.Skip("system font is not a single sfnt")
	}
	flavor, tables := testSFNTTables(t, data)
	cases := []struct {
		name string
		data []byte
	}{
		{"woff1", encodeTestWOFF1(t, flavor, tables)},
		{"woff2", encodeTestWOFF2(t, flavor, tables)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			decoded, err := decodeFontData(tc.data)
			if err != nil {
				t.Fatalf("decodeFontData: %v", err)
			}
			if _, err := opentype.Parse(decoded); err != nil {
				t.Fatalf("opentype.Parse: %v", err)
			}
			_, gotTables := testSFNTTables(t, decoded)
			assertTablesEqual(t, tables, gotTables)
		})
	}
}

func TestFontsRegisterWOFF(t *testing.T) {
	fonts, err := NewEmbeddedFonts()
	if err != nil {
		t.Fatalf("NewEmbeddedFonts: %v", err)
	}
	flavor, tables := testSFNTTables(t, goregular.TTF)
	cases := []struct {
		name string
		data []byte
	}{
		{"woff1", encodeTestWOFF1(t, flavor, tables)},
		{"woff2", encodeTestWOFF2(t, flavor, tables)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			idx, err := fonts.Register(tc.data)
			if err != nil {
				t.Fatalf("Register: %v", err)
			}
			face := fonts.Face(16, frame.FontSlot{CustomIdx: idx})
			if face == nil {
				t.Fatal("Face after Register = nil")
			}
			if _, ok := face.GlyphAdvance('A'); !ok {
				t.Fatal("registered face has no advance for 'A'")
			}
		})
	}
}

func buildTransformedGlyf(streams [7][]byte, overlap []byte) []byte {
	data := make([]byte, 0)
	data = appendU16(data, 0)
	optionFlags := uint16(0)
	if overlap != nil {
		optionFlags = 1
	}
	data = appendU16(data, optionFlags)
	data = appendU16(data, 1)
	data = appendU16(data, 0)
	for _, s := range streams {
		data = appendU32(data, uint32(len(s)))
	}
	for _, s := range streams {
		data = append(data, s...)
	}
	return append(data, overlap...)
}

func TestWOFF2GlyfCompositeReconstruction(t *testing.T) {
	composite := []byte{0x01, 0x01, 0x00, 0x05, 0x12, 0x34, 0x56, 0x78}
	bbox := []byte{0x80, 0, 0, 0, 0, 1, 0, 2, 0, 3, 0, 4}
	streams := [7][]byte{
		{0xff, 0xff},
		nil,
		nil,
		{2},
		composite,
		bbox,
		{0xaa, 0xbb},
	}
	glyf, loca, xMins, err := decodeWOFF2Glyf(buildTransformedGlyf(streams, nil), 4)
	if err != nil {
		t.Fatalf("decodeWOFF2Glyf: %v", err)
	}
	want := appendU16(nil, 0xffff)
	want = append(want, 0, 1, 0, 2, 0, 3, 0, 4)
	want = append(want, composite...)
	want = appendU16(want, 2)
	want = append(want, 0xaa, 0xbb)
	for len(want)&3 != 0 {
		want = append(want, 0)
	}
	if !bytes.Equal(glyf, want) {
		t.Fatalf("glyf = %x, want %x", glyf, want)
	}
	if len(loca) != 4 || binary.BigEndian.Uint16(loca) != 0 || binary.BigEndian.Uint16(loca[2:]) != uint16(len(glyf)/2) {
		t.Fatalf("loca = %x, want [0 %d]", loca, len(glyf)/2)
	}
	if len(xMins) != 1 || xMins[0] != 1 {
		t.Fatalf("xMins = %v, want [1]", xMins)
	}
}

func TestWOFF2GlyfOverlapFlag(t *testing.T) {
	streams := [7][]byte{
		{0, 1},
		{1},
		{0},
		{5, 0},
		nil,
		{0x80, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		nil,
	}
	overlap := []byte{0x80}
	glyf, _, _, err := decodeWOFF2Glyf(buildTransformedGlyf(streams, overlap), 4)
	if err != nil {
		t.Fatalf("decodeWOFF2Glyf: %v", err)
	}
	if len(glyf) < 16 {
		t.Fatalf("glyf too short: %x", glyf)
	}
	flagByte := glyf[14]
	if flagByte&0x40 == 0 {
		t.Fatalf("first point flag %02x missing OVERLAP_SIMPLE", flagByte)
	}
}

func FuzzDecodeFontData(f *testing.F) {
	_, tables := testSFNTTables(f, goregular.TTF)
	f.Add(goregular.TTF)
	f.Add(encodeTestWOFF1(f, 0x00010000, tables))
	f.Add(encodeTestWOFF2(f, 0x00010000, tables))
	if fixture, err := os.ReadFile("testdata/transformed.woff2"); err == nil {
		f.Add(fixture)
	}
	if fixture, err := os.ReadFile("testdata/transformed-longloca.woff2"); err == nil {
		f.Add(fixture)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if _, err := decodeFontData(data); err != nil {
			return
		}
	})
}
