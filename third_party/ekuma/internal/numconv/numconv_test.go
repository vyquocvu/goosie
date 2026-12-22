// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package numconv_test

import (
	"errors"
	"math"
	"math/big"
	"math/bits"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestNumberToString(t *testing.T) {
	tests := []struct {
		in   float64
		want wtf8.String
	}{
		{in: 0, want: "0"},
		{in: math.Copysign(0, -1), want: "0"},
		{in: -1.5, want: "-1.5"},
		{in: 0.30000000000000004, want: "0.30000000000000004"},
		{in: 1e21, want: "1e+21"},
		{in: 123456789012345680000, want: "123456789012345680000"},
		{in: 1e-6, want: "0.000001"},
		{in: 1e-7, want: "1e-7"},
		{in: 1.5e-10, want: "1.5e-10"},
		{in: 5e-324, want: "5e-324"},
		{in: math.NaN(), want: "NaN"},
		{in: math.Inf(-1), want: "-Infinity"},
	}
	for _, tt := range tests {
		if got := numconv.NumberToString(tt.in); got != tt.want {
			t.Errorf("NumberToString(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestAppendPrecision(t *testing.T) {
	const prefix = "value="
	// The initial capacity fits exponential notation, while fixed notation needs more space.
	b := make([]byte, len(prefix), len(prefix)+26)
	copy(b, prefix)
	const want = prefix + "-0.0000011000000000000000561"
	if got := string(numconv.AppendPrecision(b, -0.0000011, 20)); got != want {
		t.Errorf("AppendPrecision = %q, want %q", got, want)
	}
}

func TestStringToNumber(t *testing.T) {
	nan := math.NaN()
	tests := []struct {
		in   string
		want float64
	}{
		{in: "", want: 0},
		{in: " \t\n12 ", want: 12},
		{in: "007", want: 7},
		{in: "-1.5e3", want: -1500},
		{in: ".5", want: 0.5},
		{in: "5.", want: 5},
		{in: "0x1F", want: 31},
		{in: "0b101", want: 5},
		{in: "0o17", want: 15},
		{in: "-0x1F", want: nan},
		{in: "Infinity", want: math.Inf(1)},
		{in: "-Infinity", want: math.Inf(-1)},
		{in: "infinity", want: nan},
		{in: "1_000", want: nan},
		{in: "1e", want: nan},
		{in: "0x", want: nan},
		{in: "12px", want: nan},
		{in: "1e400", want: math.Inf(1)},
		{in: "0x20000000000001", want: 9007199254740992},
	}
	for _, tt := range tests {
		got := numconv.StringToNumber(nil, wtf8.String(tt.in))
		if got != tt.want && !(got != got && tt.want != tt.want) {
			t.Errorf("StringToNumber(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestToInt32(t *testing.T) {
	tests := []struct {
		in   float64
		want int32
	}{
		{in: 1.9, want: 1},
		{in: -1.9, want: -1},
		{in: 2147483648, want: -2147483648},
		{in: 4294967296 + 5, want: 5},
		{in: -4294967296 - 5, want: -5},
		{in: math.NaN(), want: 0},
		{in: math.Inf(1), want: 0},
		{in: 1e30, want: 0},
		{in: 1<<63 - 1024, want: -1024},
		{in: 1<<63 + 2048, want: 2048},
		{in: 1 << 63, want: 0},
		{in: -(1<<63 + 4096), want: -4096},
	}
	for _, tt := range tests {
		if got := numconv.ToInt32(tt.in); got != tt.want {
			t.Errorf("ToInt32(%v) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestToUint32(t *testing.T) {
	tests := []struct {
		in   float64
		want uint32
	}{
		{in: -1.9, want: 4294967295},
		{in: 4294967295, want: 4294967295},
		{in: 1<<63 - 1024, want: 4294966272},
		{in: 1<<63 + 2048, want: 2048},
		{in: math.Inf(-1), want: 0},
	}
	for _, tt := range tests {
		if got := numconv.ToUint32(tt.in); got != tt.want {
			t.Errorf("ToUint32(%v) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestParseInt(t *testing.T) {
	tests := []struct {
		in    string
		radix int
		want  float64
	}{
		{in: "  42px", radix: 0, want: 42},
		{in: "-0x1f", radix: 0, want: -31},
		{in: "0x1f", radix: 10, want: 0},
		{in: "zz", radix: 36, want: 1295},
		{in: "12", radix: 2, want: 1},
	}
	for _, tt := range tests {
		if got := numconv.ParseInt(nil, wtf8.String(tt.in), tt.radix); got != tt.want {
			t.Errorf("ParseInt(%q, %d) = %v, want %v", tt.in, tt.radix, got, tt.want)
		}
	}
}

// TestBigIntConversions checks the conversions of integers that take several steps against
// math/big.
func TestBigIntConversions(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	const symbols = "0123456789abcdefghijklmnopqrstuvwxyz"
	for _, radix := range []int{2, 3, 8, 10, 16, 32, 36} {
		for _, n := range []int{1, 8192, 8193, 40000, 100000} {
			var sb strings.Builder
			sb.WriteByte(symbols[1+r.IntN(radix-1)])
			for range n - 1 {
				sb.WriteByte(symbols[r.IntN(radix)])
			}
			// Runs of zeros fall on the boundaries of the steps.
			s := sb.String()[:(n+1)/2] + strings.Repeat("0", n/2)
			want, _ := new(big.Int).SetString(s, radix)
			got, ok := numconv.ParseBigInt(nil, s, radix)
			if !ok || got.Cmp(want) != 0 {
				t.Errorf("ParseBigInt of %d symbols in radix %d: got %v, %t", n, radix, got, ok)
				continue
			}
			x := new(big.Int).Neg(want)
			x.Add(x, big.NewInt(1))
			if got, want := numconv.FormatBigInt(nil, x, radix), wtf8.String(x.Text(radix)); got != want {
				t.Errorf("FormatBigInt of %d symbols in radix %d differs from Text", n, radix)
			}
		}
	}
}

func TestParseBigIntPoll(t *testing.T) {
	// A long string of digits in a power-of-two radix is converted in polled steps.
	for _, radix := range []int{2, 8, 16} {
		var polls int
		s := strings.Repeat("1", 1<<20)
		if _, ok := numconv.ParseBigInt(poll.Func(func() { polls++ }), s, radix); !ok {
			t.Errorf("ParseBigInt in radix %d: not an integer", radix)
		}
		if polls < 16 {
			t.Errorf("ParseBigInt in radix %d: got %d polls, want at least 16", radix, polls)
		}
	}
}

func TestFormatBigIntPowerOfTwoPoll(t *testing.T) {
	var polled bool
	x := new(big.Int).Lsh(big.NewInt(-3), 100000)
	got := numconv.FormatBigInt(poll.Func(func() { polled = true }), x, 8)
	if string(got) != x.Text(8) || !polled {
		t.Errorf("large octal BigInt: correct digits %t, polled %t", string(got) == x.Text(8), polled)
	}
}

func TestApproxReciprocalError(t *testing.T) {
	defer numconv.SetArithLeafWords(2)()
	// Discard an almost full low half at the first step, then only zero bits.
	one := big.NewInt(1)
	y := new(big.Int).Lsh(one, bits.UintSize)
	y.Add(y, big.NewInt(2))
	y.Lsh(y, bits.UintSize)
	y.Sub(y, one)
	for range 6 {
		for _, divisor := range []*big.Int{y, new(big.Int).Lsh(y, 1)} {
			m := divisor.BitLen()
			scale := new(big.Int).Lsh(one, uint(2*m))
			err := new(big.Int).Mul(numconv.ApproxReciprocal(divisor), divisor)
			err.Sub(err, scale)
			if err.CmpAbs(new(big.Int).Lsh(divisor, 1)) >= 0 {
				t.Errorf("%d-bit reciprocal error is at least 2 units", m)
			}
		}
		y.Lsh(y, uint(y.BitLen()-1))
	}
}

// TestBigIntArithmetic checks MulBigInt and QuoRemBigInt with steps of a few words, so that
// small integers take many steps.
func TestBigIntArithmetic(t *testing.T) {
	defer numconv.SetArithLeafWords(3)()
	r := rand.New(rand.NewPCG(3, 4))
	random := func() *big.Int {
		x := new(big.Int)
		for range r.IntN(40) {
			x.Lsh(x, 64)
			// Words of all ones or zeros make carries and borrows.
			switch r.IntN(4) {
			case 0:
			case 1:
				x.Or(x, new(big.Int).SetUint64(math.MaxUint64))
			default:
				x.Or(x, new(big.Int).SetUint64(r.Uint64()))
			}
		}
		x.Rsh(x, uint(r.IntN(64)))
		if r.IntN(2) == 0 {
			x.Neg(x)
		}
		return x
	}
	for range 20000 {
		x, y := random(), random()
		if got, want := numconv.MulBigInt(nil, x, y), new(big.Int).Mul(x, y); got.Cmp(want) != 0 {
			t.Errorf("MulBigInt(%v, %v): got %v, want %v", x, y, got, want)
		}
		if y.Sign() == 0 {
			continue
		}
		q, rem := numconv.QuoRemBigInt(nil, x, y)
		wq, wr := new(big.Int).QuoRem(x, y, new(big.Int))
		if q.Cmp(wq) != 0 || rem.Cmp(wr) != 0 {
			t.Errorf("QuoRemBigInt(%v, %v): got %v, %v, want %v, %v", x, y, q, rem, wq, wr)
		}
	}
	// The conversions divide and multiply by powers in many steps.
	for _, n := range []int{1 << 16, 1<<17 + 12345} {
		x := new(big.Int)
		for range n / 64 {
			x.Lsh(x, 64)
			x.Or(x, new(big.Int).SetUint64(r.Uint64()))
		}
		s := numconv.FormatBigInt(nil, x, 10)
		if s != wtf8.String(x.Text(10)) {
			t.Errorf("FormatBigInt of %d bits differs from Text", n)
		}
		if y, ok := numconv.ParseBigInt(nil, string(s), 10); !ok || y.Cmp(x) != 0 {
			t.Errorf("ParseBigInt of %d bits: got %t, want the integer", n, ok)
		}
	}
}

func TestLargeNegativeRightShift(t *testing.T) {
	// Rounding down carries across every retained word, including a new high word.
	const n = poll.Interval * bits.UintSize
	x := new(big.Int).Lsh(big.NewInt(-1), n+bits.UintSize)
	x.Add(x, big.NewInt(1))
	want := new(big.Int).Rsh(x, bits.UintSize)
	if got := numconv.RshBigInt(nil, x, x, bits.UintSize); got.Cmp(want) != 0 {
		t.Error("in-place arithmetic right shift differs from math/big")
	}
}

func TestExpBigInt(t *testing.T) {
	for _, a := range []int64{3, -7, -8} {
		for _, n := range []int64{0, 1000, 1001} {
			var polls int
			var got big.Int
			numconv.ExpBigInt(poll.Func(func() { polls++ }), &got, big.NewInt(a), n)
			if want := new(big.Int).Exp(big.NewInt(a), big.NewInt(n), nil); got.Cmp(want) != 0 {
				t.Errorf("ExpBigInt(%d, %d) = %v, want %v", a, n, &got, want)
			}
			// Small powers of two need no intermediate polls.
			if steps := bits.Len64(uint64(n)); a != -8 && polls < steps {
				t.Errorf("ExpBigInt(%d, %d): got %d polls, want at least %d", a, n, polls, steps)
			}
		}
	}
}

func TestStringToBigIntLimit(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want error
	}{
		{
			in:   "0xff",
			want: nil,
		},
		{
			in:   "-256",
			want: numconv.ErrBigIntTooLarge,
		},
		{
			// The digits are checked before the size.
			in:   "1" + strings.Repeat("0", 100) + "x",
			want: numconv.ErrNotBigInt,
		},
	} {
		if _, err := numconv.StringToBigInt(nil, wtf8.String(tc.in), 8); !errors.Is(err, tc.want) {
			t.Errorf("StringToBigInt(%q, 8): got %v, want %v", tc.in, err, tc.want)
		}
	}
}

func TestStringToBigIntWhitespacePoll(t *testing.T) {
	var polled bool
	s := wtf8.String(strings.Repeat("　", 1<<15))
	got, err := numconv.StringToBigInt(poll.Func(func() { polled = true }), s, 8)
	if err != nil || got.Sign() != 0 || !polled {
		t.Errorf("StringToBigInt of whitespace = %v, %v, polled %t", got, err, polled)
	}
}

func TestBigIntDigitsTooLargeLeadingZerosPoll(t *testing.T) {
	var polled bool
	s := strings.Repeat("0", 1<<17) + "1"
	if numconv.BigIntDigitsTooLarge(poll.Func(func() { polled = true }), s, 16) || !polled {
		t.Error("small hexadecimal BigInt with leading zeros should pass the size check and poll")
	}
}

func TestBigIntDigitsTooLarge(t *testing.T) {
	if testing.Short() {
		t.Skip("allocates 256 MiB strings")
	}
	// 2^28 hexadecimal digits have 2^30 bits when the first is at least 8.
	s := "1" + strings.Repeat("0", 1<<28)
	for _, tc := range []struct {
		digits string
		want   bool
	}{
		{
			digits: "8" + s[1:len(s)-1],
			want:   false,
		},
		{
			digits: s,
			want:   true,
		},
	} {
		if got := numconv.BigIntDigitsTooLarge(nil, tc.digits, 16); got != tc.want {
			t.Errorf("BigIntDigitsTooLarge of %d digits: got %t, want %t", len(tc.digits), got, tc.want)
		}
	}
}

func TestStringToNumberLong(t *testing.T) {
	zeros := strings.Repeat("0", 70000)
	for _, s := range []string{
		// Halfway between two numbers up to a digit far away.
		"9007199254740993" + zeros,
		"9007199254740993" + zeros + "1",
		"9007199254740993" + zeros + "e-70000",
		"9007199254740993" + zeros + "1e-70001",
		"-9007199254740993." + zeros + "1",
		"9007199254740992.5" + zeros + "1",
		"0." + zeros + "12345678901234567890123",
		"-0." + zeros,
		zeros + "." + zeros + "e999999",
		zeros + "1.5",
		"1" + zeros + "e-70000",
		"1" + zeros,
		strings.Repeat("123456789", 9000) + "e-80000",
		"2.4703282292062327" + zeros + "1e-324",
		"9007199254740993" + strings.Repeat("0", 790) + "1e-791",
	} {
		// A rational number holds the exact value, which strconv.ParseFloat misplaces for
		// more than 800 digits.
		r, ok := new(big.Rat).SetString(s)
		if !ok {
			t.Fatalf("big.Rat.SetString(%.24q...) failed", s)
		}
		want, _ := r.Float64()
		if strings.HasPrefix(s, "-") {
			want = math.Copysign(want, -1)
		}
		if got := numconv.StringToNumber(nil, wtf8.String(s)); got != want || math.Signbit(got) != math.Signbit(want) {
			t.Errorf("StringToNumber(%.24q...) = %v, want %v", s, got, want)
		}
	}
}

func TestStringToNumberLongExponent(t *testing.T) {
	exponent := strings.Repeat("0", 780) + "4294967296"
	if got := numconv.StringToNumber(nil, wtf8.String("1e"+exponent)); got != math.Inf(1) {
		t.Errorf("positive exponent: got %v, want +Inf", got)
	}
	if got := numconv.StringToNumber(nil, wtf8.String("1e-"+exponent)); got != 0 || math.Signbit(got) {
		t.Errorf("negative exponent: got %v, want +0", got)
	}

	// The exponent cancels the leading zeros, leaving the halfway integer 2^53+1.
	s := "0." + strings.Repeat("0", 4000) + "9007199254740993e4016"
	if got := numconv.StringToNumber(nil, wtf8.String(s)); got != 1<<53 {
		t.Errorf("halfway integer: got %v, want %v", got, float64(1<<53))
	}
}

func TestStringToNumberManyDigits(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 300 {
		// The halfway point between two numbers, with a digit perturbing it far away.
		f := math.Float64frombits(r.Uint64() &^ (1 << 63))
		if math.IsInf(f, 0) || math.IsNaN(f) {
			continue
		}
		next := math.Nextafter(f, math.Inf(1))
		if math.IsInf(next, 0) {
			continue
		}
		mid := new(big.Rat).Add(new(big.Rat).SetFloat64(f), new(big.Rat).SetFloat64(next))
		mid.Quo(mid, big.NewRat(2, 1))
		digits := mid.FloatString(700 + r.IntN(1800))
		switch r.IntN(3) {
		case 0:
			digits += "1"
		case 1:
			digits = digits[:len(digits)-r.IntN(40)]
		}
		want, _ := new(big.Rat).SetString(digits)
		w, _ := want.Float64()
		if got := numconv.StringToNumber(nil, wtf8.String(digits)); got != w {
			t.Errorf("StringToNumber(%.40q...) = %v, want %v", digits, got, w)
		}
	}
}

func TestStringToNumberPolls(t *testing.T) {
	long := wtf8.String(strings.Repeat("1", 1<<20))
	for _, tc := range []struct {
		name string
		conv func(p poll.Poller) float64
	}{
		{
			name: "digits",
			conv: func(p poll.Poller) float64 { return numconv.StringToNumber(p, long) },
		},
		{
			name: "leading white space",
			conv: func(p poll.Poller) float64 {
				return numconv.StringToNumber(p, wtf8.String(strings.Repeat(" ", 1<<20)+"1"))
			},
		},
		{
			name: "trailing white space",
			conv: func(p poll.Poller) float64 {
				return numconv.StringToNumber(p, wtf8.String("1"+strings.Repeat("　", 1<<18)))
			},
		},
		{
			name: "leading zeros",
			conv: func(p poll.Poller) float64 {
				return numconv.StringToNumber(p, wtf8.String(strings.Repeat("0", 1<<20)+"1"))
			},
		},
		{
			name: "hexadecimal",
			conv: func(p poll.Poller) float64 {
				return numconv.StringToNumber(p, wtf8.String("0x"+strings.Repeat("0", 1<<20)+"1"))
			},
		},
		{
			name: "parseFloat",
			conv: func(p poll.Poller) float64 { return numconv.ParseFloat(p, long+"x") },
		},
		{
			name: "parseInt",
			conv: func(p poll.Poller) float64 { return numconv.ParseInt(p, long+"x", 10) },
		},
	} {
		polls := 0
		got := tc.conv(poll.Func(func() { polls++ }))
		if got != got || got == 0 {
			t.Errorf("%s: got %v", tc.name, got)
		}
		if polls == 0 {
			t.Errorf("%s: no polls", tc.name)
		}
	}
}

func TestStringToNumberClingerExact(t *testing.T) {
	cases := []string{
		"0", "-0", "+0", "0.0", "-0.0", "-0e5", "+0e-5",
		".5", "-.5", "5.", "-5.", "12345.6789", "-1.5e-3", "1e22", "1e23",
		"9007199254740991", "9007199254740992", "9007199254740993",
		"123456789012345e10", "123456789012345e-10", "1e-22", "1e-23",
		"1e308", "1e309", "5e-324", "2.2250738585072014e-308",
		"0000000000000000000000000000001", "1.7976931348623157e+308",
	}
	for _, s := range cases {
		got := numconv.StringToNumber(nil, wtf8.String(s))
		want, _ := strconv.ParseFloat(s, 64)
		if math.Float64bits(got) != math.Float64bits(want) {
			t.Errorf("StringToNumber(%q) = %v (%#x), want %v (%#x)", s, got, math.Float64bits(got), want, math.Float64bits(want))
		}
	}
	r := rand.New(rand.NewPCG(14, 14))
	for range 10000 {
		var sb strings.Builder
		switch r.IntN(3) {
		case 0:
			sb.WriteByte('-')
		case 1:
			sb.WriteByte('+')
		}
		intDigits := r.IntN(16)
		fracDigits := r.IntN(16)
		if intDigits == 0 && fracDigits == 0 {
			intDigits = 1
		}
		for range intDigits {
			sb.WriteByte(byte('0' + r.IntN(10)))
		}
		if fracDigits > 0 || r.IntN(4) == 0 {
			sb.WriteByte('.')
			for range fracDigits {
				sb.WriteByte(byte('0' + r.IntN(10)))
			}
		}
		if r.IntN(2) == 0 {
			sb.WriteByte('e')
			exp := r.IntN(80) - 40
			sb.WriteString(strconv.Itoa(exp))
		}
		s := sb.String()
		got := numconv.StringToNumber(nil, wtf8.String(s))
		want, err := strconv.ParseFloat(s, 64)
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			continue
		}
		if math.Float64bits(got) != math.Float64bits(want) {
			t.Fatalf("StringToNumber(%q) = %v (%#x), want %v (%#x)", s, got, math.Float64bits(got), want, math.Float64bits(want))
		}
	}
}

func refNumberToString(n float64) string {
	switch {
	case n != n:
		return "NaN"
	case math.IsInf(n, 1):
		return "Infinity"
	case math.IsInf(n, -1):
		return "-Infinity"
	case n == 0:
		return "0"
	}
	b := strconv.AppendFloat(nil, n, 'e', -1, 64)
	neg := b[0] == '-'
	if neg {
		b = b[1:]
	}
	e := len(b) - 1
	for b[e] != 'e' {
		e--
	}
	exp, _ := strconv.Atoi(string(b[e+1:]))
	var digits []byte
	for _, c := range b[:e] {
		if c != '.' {
			digits = append(digits, c)
		}
	}
	k := len(digits)
	pos := exp + 1
	var out []byte
	if neg {
		out = append(out, '-')
	}
	switch {
	case k <= pos && pos <= 21:
		out = append(out, digits...)
		for i := k; i < pos; i++ {
			out = append(out, '0')
		}
	case 0 < pos && pos <= 21:
		out = append(out, digits[:pos]...)
		out = append(out, '.')
		out = append(out, digits[pos:]...)
	case -6 < pos && pos <= 0:
		out = append(out, '0', '.')
		for i := pos; i < 0; i++ {
			out = append(out, '0')
		}
		out = append(out, digits...)
	default:
		out = append(out, digits[0])
		if k > 1 {
			out = append(out, '.')
			out = append(out, digits[1:]...)
		}
		out = append(out, 'e')
		if pos-1 >= 0 {
			out = append(out, '+')
		}
		out = strconv.AppendInt(out, int64(pos-1), 10)
	}
	return string(out)
}

func TestAppendNumberSchubfachExhaustive(t *testing.T) {
	check := func(f float64) {
		t.Helper()
		got := string(numconv.AppendNumber(nil, f))
		want := refNumberToString(f)
		if got != want {
			t.Fatalf("AppendNumber(%g / %#x) = %q, want %q", f, math.Float64bits(f), got, want)
		}
	}
	for _, f := range []float64{
		0, math.Copysign(0, -1), math.NaN(), math.Inf(1), math.Inf(-1),
		math.SmallestNonzeroFloat64, -math.SmallestNonzeroFloat64,
		math.MaxFloat64, -math.MaxFloat64,
		2.225073858507201e-308, 2.2250738585072014e-308,
		8e-323, 1e-322, 1e16, 1e20, 1e21, 1e-6, 1e-7,
		float64(numconv.MaxSafeInteger), -float64(numconv.MaxSafeInteger),
	} {
		check(f)
	}
	for i := uint64(1); i <= 2000; i++ {
		check(math.Float64frombits(i))
		check(math.Float64frombits(i | (1 << 63)))
	}
	for exp := -1074; exp <= 1023; exp++ {
		f := math.Ldexp(1, exp)
		check(f)
		if u := math.Float64bits(f); u > 1 {
			check(math.Float64frombits(u - 1))
		}
		if u := math.Float64bits(f); u < math.Float64bits(math.MaxFloat64) {
			check(math.Float64frombits(u + 1))
		}
	}
	for exp := -324; exp <= 308; exp++ {
		f, err := strconv.ParseFloat("1e"+strconv.Itoa(exp), 64)
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			continue
		}
		check(f)
		if u := math.Float64bits(f); u > 1 {
			check(math.Float64frombits(u - 1))
		}
		if u := math.Float64bits(f); u < math.Float64bits(math.MaxFloat64) {
			check(math.Float64frombits(u + 1))
		}
	}
	r := rand.New(rand.NewPCG(18, 18))
	for range 100000 {
		check(math.Float64frombits(r.Uint64()))
	}
}

func TestSafeInt64Conversions(t *testing.T) {
	truncCases := []struct {
		in   float64
		want int64
		ok   bool
	}{
		{0, 0, true},
		{-0.0, 0, true},
		{42.9, 42, true},
		{-42.9, -42, true},
		{math.Ldexp(1, 63), 0, false},
		{-math.Ldexp(1, 63), 0, false},
		{math.Nextafter(math.Ldexp(1, 63), 0), int64(math.Nextafter(math.Ldexp(1, 63), 0)), true},
		{math.NaN(), 0, false},
		{math.Inf(1), 0, false},
		{math.Inf(-1), 0, false},
	}
	for _, tc := range truncCases {
		got, ok := numconv.TruncInt64(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("TruncInt64(%g) = (%d, %t), want (%d, %t)", tc.in, got, ok, tc.want, tc.ok)
		}
	}

	exactCases := []struct {
		in   float64
		want int64
		ok   bool
	}{
		{0, 0, true},
		{42, 42, true},
		{42.5, 42, false},
		{-math.Ldexp(1, 63), math.MinInt64, true},
		{math.Ldexp(1, 63), 0, false},
		{math.Nextafter(math.Ldexp(1, 63), 0), int64(math.Nextafter(math.Ldexp(1, 63), 0)), true},
		{math.NaN(), 0, false},
		{math.Inf(1), 0, false},
		{math.Inf(-1), 0, false},
	}
	for _, tc := range exactCases {
		got, ok := numconv.ExactInt64(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("ExactInt64(%g) = (%d, %t), want (%d, %t)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestPowBitLenSaturation(t *testing.T) {
	for _, tc := range []struct {
		name string
		a    *big.Int
		n    int64
	}{
		{name: "power of two overflow", a: big.NewInt(4), n: 1 << 62},
		{name: "power of two max", a: big.NewInt(1 << 30), n: math.MaxInt64},
		{name: "general overflow", a: big.NewInt(3), n: math.MaxInt64},
		{name: "negative general overflow", a: big.NewInt(-1000), n: 1 << 60},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := numconv.PowBitLen(tc.a, tc.n); got != math.MaxInt64 {
				t.Errorf("PowBitLen(%v, %d) = %d, want math.MaxInt64", tc.a, tc.n, got)
			}
		})
	}
}

func TestMulBigIntZeroAndFormatBigInt(t *testing.T) {
	huge := new(big.Int).Lsh(big.NewInt(1), 1<<21)
	zero := new(big.Int)
	if z := numconv.MulBigInt(nil, huge, zero); z.Sign() != 0 {
		t.Errorf("MulBigInt(huge, 0) = sign %d, want 0", z.Sign())
	}
	if z := numconv.MulBigInt(nil, zero, huge); z.Sign() != 0 {
		t.Errorf("MulBigInt(0, huge) = sign %d, want 0", z.Sign())
	}
	x := new(big.Int).Lsh(big.NewInt(1), 40000)
	x.Sub(x, big.NewInt(1))
	for _, radix := range []int{3, 10, 36} {
		if got, want := string(numconv.FormatBigInt(nil, x, radix)), x.Text(radix); got != want {
			t.Errorf("FormatBigInt(radix=%d): len %d != %d", radix, len(got), len(want))
		}
		neg := new(big.Int).Neg(x)
		if got, want := string(numconv.FormatBigInt(nil, neg, radix)), neg.Text(radix); got != want {
			t.Errorf("FormatBigInt(-x, radix=%d): len %d != %d", radix, len(got), len(want))
		}
	}
}

func BenchmarkMulBigIntByZero(b *testing.B) {
	huge := new(big.Int).Lsh(big.NewInt(1), 1<<22)
	zero := new(big.Int)
	b.ReportAllocs()
	for b.Loop() {
		if z := numconv.MulBigInt(nil, huge, zero); z.Sign() != 0 {
			b.Fatal("expected zero")
		}
	}
}

func BenchmarkFormatBigIntDecimal(b *testing.B) {
	x := new(big.Int).Lsh(big.NewInt(1), 100000)
	x.Sub(x, big.NewInt(1))
	b.ReportAllocs()
	for b.Loop() {
		if s := numconv.FormatBigInt(nil, x, 10); len(s) == 0 {
			b.Fatal("empty")
		}
	}
}

func TestNumberToRadixStringMatchesRef(t *testing.T) {
	check := func(f float64, radix int) {
		t.Helper()
		got := numconv.NumberToRadixString(f, radix)
		want := numconv.NumberToRadixStringRef(f, radix)
		if got != want {
			t.Errorf("NumberToRadixString(%g / %#x, %d) = %q, want %q", f, math.Float64bits(f), radix, got, want)
		}
	}
	special := []float64{
		0.1, 0.2, 0.3, 0.5, 0.25, 0.125, 1.5, 2.5, 3.141592653589793,
		1.0 / 3.0, 1.0 / 7.0, 1.0 / 36.0, 1.0 / 35.0,
		0.00390625, 0.0039062499999999996, 0.0039062500000000004,
		math.Nextafter(1, 0), math.Nextafter(1, 2),
		math.Nextafter(2, 0), math.Nextafter(2, 4),
		math.Nextafter(0.5, 0), math.Nextafter(0.5, 1),
		math.SmallestNonzeroFloat64, math.SmallestNonzeroFloat64 * 15,
		math.MaxFloat64, -0.1, -1.5,
	}
	for radix := 2; radix <= 36; radix++ {
		if radix == 10 {
			continue
		}
		for _, f := range special {
			check(f, radix)
		}
	}
	rng := rand.New(rand.NewPCG(42, 99))
	// Power-of-two radices: random raw bit patterns including subnormals and extremes.
	for _, radix := range []int{2, 4, 8, 16, 32} {
		for range 500 {
			f := math.Float64frombits(rng.Uint64())
			if math.IsNaN(f) || math.IsInf(f, 0) {
				continue
			}
			check(f, radix)
		}
		for i := uint64(1); i <= 64; i++ {
			check(math.Float64frombits(i), radix)
		}
		for exp := -60; exp <= 60; exp++ {
			f := math.Ldexp(1, exp)
			check(f, radix)
			check(math.Nextafter(f, 0), radix)
			check(math.Nextafter(f, math.Inf(1)), radix)
		}
	}
	// Non-power-of-two radices: random doubles in [0, 1) and [0, 1e6).
	for radix := 3; radix <= 36; radix++ {
		if radix == 10 || radix&(radix-1) == 0 {
			continue
		}
		for range 200 {
			check(rng.Float64(), radix)
			check(float64(rng.IntN(100000))+rng.Float64(), radix)
		}
		// Powers of radix and neighbors.
		p := 1.0
		for range 6 {
			p /= float64(radix)
			check(p, radix)
			check(math.Nextafter(p, 0), radix)
			check(math.Nextafter(p, 1), radix)
		}
	}
}

func TestPow2OverflowGuards(t *testing.T) {
	// On 32-bit, (1<<29)*4 overflows signed 32-bit int to -2^31.
	if !numconv.Pow2BitLenExceeds((1<<29)+1, 4, 1, numconv.MaxBigIntBits) {
		t.Error("Pow2BitLenExceeds((1<<29)+1, 4, 1) = false, want true")
	}
	if numconv.Pow2BitLenExceeds(1<<28, 4, 15, numconv.MaxBigIntBits) {
		t.Error("Pow2BitLenExceeds(1<<28, 4, 15) = true, want false")
	}
	if !numconv.Pow2BitLenExceeds((1<<28)+1, 4, 1, numconv.MaxBigIntBits) {
		t.Error("Pow2BitLenExceeds((1<<28)+1, 4, 1) = false, want true")
	}

	// On 32-bit (wordBits=32), (1<<29)+1 hex digits overflows signed 32-bit int in len(s)*shift,
	// while the true word count is (1<<26)+1. When that exceeds maxInt/wordBytes, it returns false.
	if words, ok := numconv.Pow2WordCount((1<<29)+1, 4, 32, math.MaxInt32); !ok || words != (1<<26)+1 {
		t.Errorf("Pow2WordCount((1<<29)+1, 4, 32, MaxInt32) = (%d, %v), want (%d, true)", words, ok, (1<<26)+1)
	}
	if _, ok := numconv.Pow2WordCount((1<<29)+1, 4, 32, 1<<28); ok {
		t.Error("Pow2WordCount((1<<29)+1, 4, 32, 1<<28) succeeded, want false")
	}
}
