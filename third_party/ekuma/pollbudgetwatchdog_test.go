// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/hajimehoshi/ekuma"
	"github.com/hajimehoshi/ekuma/internal/limits"
	_ "github.com/hajimehoshi/ekuma/intl"
)

func TestPollBudgetWatchdog(t *testing.T) {
	const (
		// 12 MiB allocation-gap budget catches upfront Grow(len(s)) or unpolled multi-megabyte
		// allocations on 4-16 MiB inputs while allowing normal 1.25x slice doubling.
		defaultMaxGap = 12 << 20
		// Tighter budget for operations that should scan or reject without huge output growth.
		tightMaxGap = 8 << 20
	)

	shortMode := testing.Short()
	pickSize := func(full, scaled int) int {
		if shortMode {
			return scaled
		}
		return full
	}
	scalePolls := func(n uint64) uint64 {
		if !shortMode || n == 0 {
			return n
		}
		return max(1, n/8)
	}

	ctx := context.Background()

	t.Run("ParseAndCompile", func(t *testing.T) {
		deepClobberSrc := "let x = 1; function g() { return 1; } " + strings.Repeat("x - (", 400) + "g()" + strings.Repeat(" + 1", pickSize(20000, 8000)) + strings.Repeat(")", 400) + ";"
		binaryChainSrc := "let a = 1" + strings.Repeat(" + 1", pickSize(30000, 12000)) + ";"
		logicalChainSrc := "let o = {a:1}; let v = o" + strings.Repeat(" && o.a", pickSize(25000, 10000)) + ";"
		if runtime.GOARCH == "wasm" {
			// Split chains across statements to stay within the wasm parser's depth and
			// chain length limits while still exercising parser and compiler polling.
			clobberStmt := strings.Repeat("x - (", 200) + "g()" + strings.Repeat(" + 1", 2000) + strings.Repeat(")", 200) + ";"
			deepClobberSrc = "let x = 1; function g() { return 1; } " + strings.Repeat(clobberStmt, 10)
			binaryChainSrc = "let a = 1; " + strings.Repeat("a = 1"+strings.Repeat(" + 1", 2000)+";", 15)
			logicalChainSrc = "let o = {a:1}; let v = o; " + strings.Repeat("v = o"+strings.Repeat(" && o.a", 1000)+";", 25)
		}

		cases := []struct {
			name     string
			src      string
			minPolls uint64
			maxGap   uint64
			wantErr  bool
		}{
			{
				name:     "deep_clobber_check_expr",
				src:      deepClobberSrc,
				minPolls: scalePolls(2),
				maxGap:   defaultMaxGap,
			},
			{
				name:     "long_left_skewed_binary_chain",
				src:      binaryChainSrc,
				minPolls: scalePolls(2),
				maxGap:   defaultMaxGap,
			},
			{
				name:     "long_logical_and_member_chain",
				src:      logicalChainSrc,
				minPolls: scalePolls(2),
				maxGap:   defaultMaxGap,
			},
			{
				name:     "large_string_literal",
				src:      `let s = "` + strings.Repeat("a", pickSize(4<<20, 512<<10)) + `";`,
				minPolls: scalePolls(10),
				maxGap:   defaultMaxGap,
			},
			{
				name:     "large_bigint_literal",
				src:      "let b = 0x" + strings.Repeat("f", pickSize(200000, 64000)) + "n;",
				minPolls: scalePolls(5),
				maxGap:   defaultMaxGap,
			},
			{
				name:     "long_line_syntax_error_position",
				src:      "let a = " + strings.Repeat(" ", pickSize(4<<20, 512<<10)) + "1 + @;",
				minPolls: scalePolls(10),
				maxGap:   tightMaxGap,
				wantErr:  true,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var err error
				polls, maxGap := ekuma.MeasureParsePoll(0, func(pctx context.Context) {
					_, err = ekuma.ParseUnboundScript(pctx, tc.name+".js", tc.src)
				})
				if tc.wantErr && err == nil {
					t.Errorf("expected parse error, got nil")
				}
				if !tc.wantErr && err != nil {
					t.Errorf("unexpected parse error: %v", err)
				}
				if polls < tc.minPolls {
					t.Errorf("polls = %d, want >= %d", polls, tc.minPolls)
				}
				if !raceEnabled && maxGap > tc.maxGap {
					t.Errorf("maxAllocGap = %d MiB (%d), want <= %d MiB", maxGap>>20, maxGap, tc.maxGap>>20)
				}
			})
		}

		t.Run("error_stack_long_line_position", func(t *testing.T) {
			vm := new(ekuma.VM)
			src := "function f() { " + strings.Repeat(" ", pickSize(4<<20, 512<<10)) + "return new Error('boom').stack; } f();"
			script, err := vm.ParseScript(ctx, "longline.js", src)
			if err != nil {
				t.Fatalf("ParseScript: %v", err)
			}
			polls, maxGap := ekuma.MeasureVMPoll(vm, 0, func() {
				_, err = script.Evaluate(ctx)
			})
			if err != nil {
				t.Errorf("Evaluate: %v", err)
			}
			wantPolls := scalePolls(10)
			if polls < wantPolls {
				t.Errorf("polls = %d, want >= %d", polls, wantPolls)
			}
			if !raceEnabled && maxGap > tightMaxGap {
				t.Errorf("maxAllocGap = %d MiB (%d), want <= %d MiB", maxGap>>20, maxGap, tightMaxGap>>20)
			}
		})
	})

	t.Run("GoToJSValueOf", func(t *testing.T) {
		t.Run("wide_slice", func(t *testing.T) {
			vm := new(ekuma.VM)
			wide := make([]any, pickSize(200000, 70000))
			for i := range wide {
				wide[i] = i
			}
			polls, maxGap := ekuma.MeasureVMPoll(vm, 0, func() {
				if err := vm.Global().Set(ctx, "wide", wide); err != nil {
					t.Errorf("Set: %v", err)
				}
			})
			wantPolls := scalePolls(2)
			if polls < wantPolls {
				t.Errorf("polls = %d, want >= %d", polls, wantPolls)
			}
			if !raceEnabled && maxGap > defaultMaxGap {
				t.Errorf("maxAllocGap = %d MiB (%d), want <= %d MiB", maxGap>>20, maxGap, defaultMaxGap>>20)
			}
		})

		t.Run("wide_map", func(t *testing.T) {
			vm := new(ekuma.VM)
			n := pickSize(100000, 70000)
			m := make(map[string]any, n)
			for i := range n {
				m["k"+strconv.Itoa(i)] = i
			}
			polls, maxGap := ekuma.MeasureVMPoll(vm, 0, func() {
				if err := vm.Global().Set(ctx, "wide", m); err != nil {
					t.Errorf("Set: %v", err)
				}
			})
			if polls < 1 {
				t.Errorf("polls = %d, want >= 1", polls)
			}
			if !raceEnabled && maxGap > defaultMaxGap {
				t.Errorf("maxAllocGap = %d MiB (%d), want <= %d MiB", maxGap>>20, maxGap, defaultMaxGap>>20)
			}
		})

		t.Run("shared_reference_binary_dag_budget_stop", func(t *testing.T) {
			vm := new(ekuma.VM)
			var node any = 1
			for range 24 {
				node = []any{node, node}
			}
			fn := vm.ValueOf(ekuma.Func(func(ctx context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
				return node, nil
			}))
			if err := vm.Global().Set(ctx, "makeDAG", fn); err != nil {
				t.Fatalf("Set: %v", err)
			}
			script, err := vm.ParseScript(ctx, "dag.js", "makeDAG()")
			if err != nil {
				t.Fatalf("ParseScript: %v", err)
			}
			var evalErr error
			polls, maxGap := ekuma.MeasureVMPoll(vm, 5, func() {
				_, evalErr = script.Evaluate(ctx)
			})
			if !errors.Is(evalErr, ekuma.ErrPollBudgetExceeded) {
				t.Errorf("Evaluate error = %v, want ErrPollBudgetExceeded", evalErr)
			}
			if polls < 5 {
				t.Errorf("polls = %d, want >= 5", polls)
			}
			if !raceEnabled && maxGap > tightMaxGap {
				t.Errorf("maxAllocGap = %d MiB (%d), want <= %d MiB", maxGap>>20, maxGap, tightMaxGap>>20)
			}
		})
	})

	// Shared VM with pre-built large string fixtures so setup cost is paid once.
	vm := new(ekuma.VM)
	evalSetup := func(name, src string) {
		t.Helper()
		sc, err := vm.ParseScript(ctx, name, src)
		if err != nil {
			t.Fatalf("ParseScript %s: %v", name, err)
		}
		if _, err := sc.Evaluate(ctx); err != nil {
			t.Fatalf("Evaluate %s: %v", name, err)
		}
	}
	setupScript := fmt.Sprintf(`
		const S_ASCII = "a".repeat(%d);
		const S_ASCII_UPPER = "A".repeat(%d);
		const S_HANGUL = "한".repeat(%d);
		const S_SURROGATE = "\uD800".repeat(%d);
		const S_WS = "\u3000".repeat(%d) + "x";
		const S_WS_END = "x" + "\u3000".repeat(%d);
		const S_COMBINING = "a" + "\u0344".repeat(%d);
		const S_NFKC = "\uFDFA".repeat(%d);
		const S_PERCENT = "a".repeat(%d);
		const S_ENCODE = "a".repeat(%d) + " ";
		const S_ESCAPE_BIG = "a".repeat(%d);
		const S_QUOTE = "a".repeat(%d) + '"';
	`,
		pickSize(4<<20, 1536<<10),
		pickSize(4<<20, 512<<10),
		pickSize(2<<20, 512<<10),
		pickSize(2<<20, 256<<10),
		pickSize(2<<20, 256<<10),
		pickSize(2<<20, 256<<10),
		pickSize(512<<10, 64<<10),
		pickSize(200000, 32000),
		pickSize(4<<20, 512<<10),
		pickSize(4<<20, 512<<10),
		pickSize(4<<20, 512<<10),
		pickSize(4<<20, 512<<10),
	)
	evalSetup("setup.js", setupScript)

	runJS := func(t *testing.T, name, code string, minPolls, maxGap uint64, wantErr bool) {
		t.Helper()
		wantPolls := scalePolls(minPolls)
		t.Run(name, func(t *testing.T) {
			script, err := vm.ParseScript(ctx, name+".js", code)
			if err != nil {
				t.Fatalf("ParseScript: %v", err)
			}
			var evalErr error
			polls, gap := ekuma.MeasureVMPoll(vm, 0, func() {
				_, evalErr = script.Evaluate(ctx)
			})
			if tcWantErr := wantErr; tcWantErr && evalErr == nil {
				t.Errorf("expected error, got nil")
			} else if !tcWantErr && evalErr != nil {
				t.Errorf("unexpected error: %v", evalErr)
			}
			if polls < wantPolls {
				t.Errorf("polls = %d, want >= %d", polls, wantPolls)
			}
			if !raceEnabled && gap > maxGap {
				t.Errorf("maxAllocGap = %d MiB (%d), want <= %d MiB", gap>>20, gap, maxGap>>20)
			}
		})
	}

	t.Run("LongScans", func(t *testing.T) {
		evalSetup("scans.js", fmt.Sprintf(`
			const suffix = S_ASCII.slice(1);
			S_ASCII.length + suffix.length;
			const unicode = "😀".repeat(%d);
			const malformed = '"' + "é".repeat(%d) + '"!';
			const captures = new RegExp("()".repeat(400), "g");
			const input = "x".repeat(4096);
			input.length;
		`, pickSize(1<<19, 1<<16), pickSize(1<<19, 1<<16)))
		runJS(t, "length", `("😀" + unicode).length`, 20, tightMaxGap, false)
		runJS(t, "checkpoints", fmt.Sprintf("unicode.charCodeAt(%d)", pickSize(500001, 100001)), 20, tightMaxGap, false)
		runJS(t, "prefix", "S_ASCII.startsWith(suffix)", 40, tightMaxGap, false)
		runJS(t, "suffix", "S_ASCII.endsWith(suffix)", 40, tightMaxGap, false)
		runJS(t, "replace_tail", "S_ASCII.replace('a','b')", 40, defaultMaxGap, false)
		runJS(t, "regexp_tail", "S_ASCII.replace(/a/,'b')", 40, defaultMaxGap, false)
		// The first callback sees all pending captures and stops the replacement.
		runJS(t, "pending_captures", `input.replace(captures, () => { throw 1; })`, 20, tightMaxGap, true)
		runJS(t, "regexp_template", "'x'.replace(/x/, S_ASCII)", 40, defaultMaxGap, false)
		// Both scanning the token and locating the error traverse the 1 MiB prefix.
		runJS(t, "json_position", "JSON.parse(malformed)", 30, tightMaxGap, true)
		runJS(t, "raw_position", "JSON.rawJSON(malformed)", 30, tightMaxGap, true)
	})

	t.Run("KeyComparisons", func(t *testing.T) {
		evalSetup("keys.js", fmt.Sprintf(`
			const prefix = "x".repeat(%d);
			const aKey = prefix + "a", bKey = prefix + "b";
			const words = Array(8).fill(aKey);
			const block = prefix.slice(0, 4096);
			const medium = Array(%d).fill(block + "a");
			const near = block + "b";
			const high = 1n << %dn;
			const middle = Array.from({length: 8}, (_, i) => high + (BigInt(i + 1) << 1024n));
			const keys = new Set(middle), other = new Set(middle.map(k => k + (1n << 512n)));
			const mapping = new Map(middle.map(k => [k, 1]));
			mapping.set(aKey, 2);
		`, pickSize(1<<20, 1<<17), pickSize(256, 64), pickSize(2097152, 524288)))
		evalSetup("comparison.js", `
            const largeA = 1n << 8388608n, largeB = largeA + 1n;
            const twin = S_ASCII.slice(1) + "a";
        `)
		runJS(t, "strict_string", "S_ASCII === twin", 4, tightMaxGap, false)
		runJS(t, "same_bigint", "Object.is(largeA, largeB)", 2, tightMaxGap, false)
		runJS(t, "relational_bigint", "largeA < largeB", 2, tightMaxGap, false)
		runJS(t, "map_key", "mapping.has(bKey)", 12, tightMaxGap, false)
		runJS(t, "map_bigint", "mapping.get(middle[4]+0n)", 3, tightMaxGap, false)
		runJS(t, "set_middle_words", "keys.isDisjointFrom(other)", 24, tightMaxGap, false)
		runJS(t, "accumulated_bytes", "medium.values().includes(near)", 12, tightMaxGap, false)
		runJS(t, "iterator", "words.values().includes(bKey)", 96, tightMaxGap, false)
	})

	t.Run("BytePacing", func(t *testing.T) {
		blocks := pickSize(512, 64)
		var scale uint64 = 1
		if limits.SmallAddressSpace && !testing.Short() {
			blocks = 64
			scale = 8
		}
		evalSetup("pacing.js", fmt.Sprintf(`
			const replacementBlock = "a".repeat(65536);
			const matches = "a".repeat(%d);
			const span = "a".repeat(%d) + " ";
		`, blocks, blocks<<16))
		// Allow one backing array growth, but require polls during the writes themselves.
		growthGap := uint64(blocks) * (96 << 10)
		runJS(t, "replaceAll", "matches.replaceAll('a', replacementBlock).length", 900/scale, growthGap, false)
		runJS(t, "substitution", "replacementBlock.replace(/a+/, '$&'.repeat(matches.length)).length", 900/scale, growthGap, false)
		runJS(t, "encodeURIComponent", "encodeURIComponent(span).length", 900/scale, growthGap, false)
		runJS(t, "RegExp_escape", "RegExp.escape(span).length", 1350/scale, growthGap, false)
		runJS(t, "join", "Array(matches.length).fill(replacementBlock).join('').length", 500/scale, growthGap, false)
	})

	t.Run("ArrayPresize", func(t *testing.T) {
		evalSetup("presize.js", fmt.Sprintf(`
			const boxedItems = Array(%d).fill(null);
			function stopAtSecond(v, i) { if (i === 1) throw 0; return true }
		`, pickSize(1000000, 400000)))
		runJS(t, "map", "boxedItems.map(stopAtSecond)", 0, 2<<20, true)
		runJS(t, "filter", "boxedItems.filter(stopAtSecond)", 0, 2<<20, true)
	})

	t.Run("Strings", func(t *testing.T) {
		runJS(t, "isWellFormed_hangul", "S_HANGUL.isWellFormed()", 10, tightMaxGap, false)
		runJS(t, "toWellFormed_surrogate", "S_SURROGATE.toWellFormed().length", 10, defaultMaxGap, false)
		runJS(t, "normalize_NFC_combining", "S_COMBINING.normalize('NFC').length", 10, defaultMaxGap, false)
		runJS(t, "normalize_NFD_combining", "S_COMBINING.normalize('NFD').length", 10, defaultMaxGap, false)
		runJS(t, "normalize_NFKC_expanding", "S_NFKC.normalize('NFKC').length", 10, defaultMaxGap, false)
		runJS(t, "normalize_NFKD_expanding", "S_NFKC.normalize('NFKD').length", 10, defaultMaxGap, false)
		runJS(t, "toLowerCase_ascii", "S_ASCII_UPPER.toLowerCase().length", 10, defaultMaxGap, false)
		runJS(t, "toUpperCase_ascii", "S_ASCII.toUpperCase().length", 10, defaultMaxGap, false)
		runJS(t, "toLocaleLowerCase_tr", "S_ASCII_UPPER.toLocaleLowerCase('tr').length", 10, defaultMaxGap, false)
		runJS(t, "toLocaleUpperCase_tr", "S_ASCII.toLocaleUpperCase('tr').length", 10, defaultMaxGap, false)
		runJS(t, "trim_non_ascii_ws", "S_WS.trim().length", 10, tightMaxGap, false)
		runJS(t, "trimStart_non_ascii_ws", "S_WS.trimStart().length", 10, tightMaxGap, false)
		runJS(t, "trimEnd_non_ascii_ws", "S_WS_END.trimEnd().length", 10, tightMaxGap, false)
		runJS(t, "split_hangul", "S_HANGUL.split('z').length", 10, tightMaxGap, false)
		runJS(t, "replace_string", "S_HANGUL.replace('z', 'y').length", 2, tightMaxGap, false)
		runJS(t, "replaceAll_string", "S_HANGUL.replaceAll('z', 'y').length", 2, tightMaxGap, false)
		runJS(t, "replace_regexp", "S_ASCII.replace(/z/g, 'y').length", 2, tightMaxGap, false)
		runJS(t, "replaceAll_regexp", "S_ASCII.replaceAll(/z/g, 'y').length", 2, tightMaxGap, false)
		runJS(t, "localeCompare", "S_ASCII.localeCompare(S_ASCII + 'b')", 10, tightMaxGap, false)
		runJS(t, "anchor", "'x'.anchor(S_QUOTE).length", 10, defaultMaxGap, false)
		runJS(t, "link", "'x'.link(S_QUOTE).length", 10, defaultMaxGap, false)
		runJS(t, "RegExp_escape", "RegExp.escape(S_ESCAPE_BIG).length", 10, defaultMaxGap, false)
		runJS(t, "encodeURI", "encodeURI(S_ENCODE).length", 10, defaultMaxGap, false)
		runJS(t, "decodeURI", "decodeURI(S_PERCENT).length", 10, tightMaxGap, false)
		runJS(t, "encodeURIComponent", "encodeURIComponent(S_ENCODE).length", 10, defaultMaxGap, false)
		runJS(t, "decodeURIComponent", "decodeURIComponent(S_PERCENT).length", 10, tightMaxGap, false)
		runJS(t, "escape", "escape(S_ESCAPE_BIG).length", 10, defaultMaxGap, false)
		runJS(t, "unescape", "unescape(S_PERCENT).length", 10, tightMaxGap, false)
		runJS(t, "JSON_stringify", "JSON.stringify(S_ASCII).length", 2, defaultMaxGap, false)
		runJS(t, "JSON_parse", "JSON.parse('\"' + S_ASCII + '\"').length", 10, defaultMaxGap, false)
		runJS(t, "Error_stack_surrogate", "new Error(S_SURROGATE).stack.length", 10, defaultMaxGap, false)
		runJS(t, "RegExp_folded", `new RegExp(S_ASCII, "i").test(S_ASCII_UPPER)`, 10, defaultMaxGap, false)
		runJS(t, "index_long_needle", `S_ASCII.indexOf(S_ASCII.slice(32) + "b")`, 10, defaultMaxGap, false)
		runJS(t, "index_surrogate", `S_SURROGATE.indexOf(S_SURROGATE.slice(1))`, 10, defaultMaxGap, false)
		runJS(t, "JSON_indent", `(() => {
			let v = [0];
			for (let i = 0; i < 440; i++) v = [v];
			return JSON.stringify(v, null, "\uFFFF".repeat(10)).length;
		})()`, 5, defaultMaxGap, false)
	})

	t.Run("ArraysTypedArraysBigInts", func(t *testing.T) {
		asBits := pickSize(4500000, 1200000)
		setupColl := fmt.Sprintf(`
			const ARR = new Array(%d);
			for (let i = 0; i < ARR.length; i++) ARR[i] = i;
			const ARR_NESTED = new Array(%d);
			for (let i = 0; i < ARR_NESTED.length; i++) ARR_NESTED[i] = [i];
			const TA = new Int32Array(%d);
			for (let i = 0; i < TA.length; i++) TA[i] = TA.length - i;
			const TA_APPLY = new Uint8Array(%d);
			TA_APPLY.fill(65);
			const BIG = (1n << %dn) + 12345n;
			const BIG_5M = (1n << %dn) + 12345n;
		`,
			pickSize(200000, 70000),
			pickSize(100000, 40000),
			pickSize(400000, 140000),
			pickSize(300000, 70000),
			pickSize(500000, 150000),
			pickSize(5000000, 1500000),
		)
		evalSetup("setup_coll.js", setupColl)

		runJS(t, "Array_join", "ARR.join(',').length", 2, defaultMaxGap, false)
		runJS(t, "Array_toSorted", "ARR.toSorted((a, b) => a - b).length", 2, defaultMaxGap, false)
		runJS(t, "Array_toReversed", "ARR.toReversed().length", 2, defaultMaxGap, false)
		runJS(t, "Array_toSpliced", "ARR.toSpliced(0, 1, 99).length", 1, defaultMaxGap, false)
		runJS(t, "Array_flat", "ARR_NESTED.flat().length", 2, defaultMaxGap, false)
		runJS(t, "TypedArray_sort", "TA.slice().sort().length", 2, defaultMaxGap, false)
		runJS(t, "TypedArray_toSorted", "TA.toSorted().length", 2, defaultMaxGap, false)
		runJS(t, "TypedArray_reverse", "TA.slice().reverse().length", 2, defaultMaxGap, false)
		runJS(t, "TypedArray_join", "TA.join(',').length", 5, defaultMaxGap, false)
		runJS(t, "apply_Math_hypot", "Math.hypot.apply(null, TA_APPLY)", 2, defaultMaxGap, false)
		runJS(t, "apply_Math_max", "Math.max.apply(null, TA_APPLY)", 2, defaultMaxGap, false)
		runJS(t, "apply_String_fromCharCode", "String.fromCharCode.apply(null, TA_APPLY).length", 2, defaultMaxGap, false)
		runJS(t, "BigInt_asIntN", fmt.Sprintf("BigInt.asIntN(%d, BIG_5M) > 0n", asBits), 1, tightMaxGap, false)
		runJS(t, "BigInt_asUintN", fmt.Sprintf("BigInt.asUintN(%d, BIG_5M) > 0n", asBits), 1, tightMaxGap, false)
		runJS(t, "BigInt_toString", "BIG.toString(10).length", 2, defaultMaxGap, false)
		runJS(t, "BigInt_arith", "(BIG ** 8n) > 0n", 1, defaultMaxGap, false)
		runJS(t, "NumberFormat_format_BigInt", "new Intl.NumberFormat('en').format(BIG).length", 2, defaultMaxGap, false)
		runJS(t, "NumberFormat_formatToParts_BigInt", "new Intl.NumberFormat('en').formatToParts(BIG).length", 2, defaultMaxGap, false)
		runJS(t, "NumberFormat_formatRange_BigInt", "new Intl.NumberFormat('en').formatRange(BIG, BIG + 1n).length", 2, defaultMaxGap, false)
		runJS(t, "BigInt_toLocaleString_mathbold", "BIG.toLocaleString('en-u-nu-mathbold').length", 2, defaultMaxGap, false)
	})

	t.Run("IntlAndTemporal", func(t *testing.T) {
		setupIntl := fmt.Sprintf(`
			let vars = [];
			for (let i = 0; i < 70000; i++) {
				vars.push("v" + String(i).padStart(5, "0"));
			}
			const LOC_STR = "en-" + vars.join("-");
			const LOC = new Intl.Locale(LOC_STR);
			const LOC_LIST = new Array(70000).fill("en-US");
			const LIST_ITEMS = new Array(%d).fill("a");
			const LIST_LARGE_STR = new Array(%d).fill("a".repeat(%d));
			const LONG_ZEROS = "0".repeat(%d) + "1";
			const LONG_RU = "а".repeat(%d);
			const SEG_STR = "a".repeat(%d);
		`,
			pickSize(100000, 70000),
			pickSize(8, 4),
			pickSize(1<<20, 256<<10),
			pickSize(500000, 100000),
			pickSize(500000, 100000),
			pickSize(1<<20, 128<<10),
		)
		evalSetup("setup_intl.js", setupIntl)
		digits := 1000000
		if testing.Short() || limits.SmallAddressSpace {
			digits = 100000
		}
		evalSetup("digits.js", fmt.Sprintf(`const digits = 10n ** %dn; const nf = new Intl.NumberFormat("en")`, digits))
		runJS(t, "NumberFormat_formatToParts", "nf.formatToParts(digits).length", 16, 32<<20, false)

		evalSetup("long-options.js", `
            const calendar = "abc" + "-ABC".repeat(1 << 19);
            const calendarNames = new Intl.DisplayNames("en",{type:"calendar"});
            const greekSpan = S_ASCII + "ά" + S_ASCII;
        `)
		runJS(t, "calendar_fallback", "calendarNames.of(calendar)", 20, tightMaxGap, false)
		runJS(t, "calendar_option", "new Intl.DateTimeFormat('en',{calendar})", 20, tightMaxGap, false)
		runJS(t, "oversize_currency", "new Intl.NumberFormat('en',{currency:S_ASCII})", 0, 1<<20, true)
		runJS(t, "greek_spans", "greekSpan.toLocaleUpperCase('el')", 10, defaultMaxGap, false)
		runJS(t, "Locale_baseName", "LOC.baseName.length", 2, defaultMaxGap, false)
		runJS(t, "Locale_variants", "LOC.variants.length", 1, defaultMaxGap, false)
		runJS(t, "Locale_getCollations", "LOC.getCollations().length", 0, tightMaxGap, false)
		runJS(t, "Locale_getNumberingSystems", "LOC.getNumberingSystems().length", 2, tightMaxGap, false)
		runJS(t, "NumberFormat_supportedLocalesOf", "Intl.NumberFormat.supportedLocalesOf(LOC_LIST).length", 1, defaultMaxGap, false)
		runJS(t, "DisplayNames_of_long_calendar", fmt.Sprintf("new Intl.DisplayNames('en', {type:'calendar'}).of('a'.repeat(%d))", pickSize(1<<20, 256<<10)), 5, tightMaxGap, true)
		runJS(t, "ListFormat_format", "new Intl.ListFormat('en').format(LIST_ITEMS).length", 5, defaultMaxGap, false)
		runJS(t, "ListFormat_format_large_strings", "new Intl.ListFormat('en').format(LIST_LARGE_STR).length", 5, defaultMaxGap, false)
		runJS(t, "ListFormat_formatToParts", "new Intl.ListFormat('en').formatToParts(LIST_ITEMS).length", 5, defaultMaxGap, false)
		runJS(t, "Collator_compare_numeric_zeros", "new Intl.Collator('en', {numeric:true}).compare(LONG_ZEROS, LONG_ZEROS + '0')", 5, defaultMaxGap, false)
		runJS(t, "Collator_compare_ru", "new Intl.Collator('ru').compare(LONG_RU, LONG_RU + 'б')", 5, defaultMaxGap, false)
		runJS(t, "Segmenter_containing", "new Intl.Segmenter('en', {granularity:'word'}).segment(SEG_STR).containing(0).segment.length", 5, defaultMaxGap, false)
		runJS(t, "Segmenter_iterator_next", "new Intl.Segmenter('en', {granularity:'word'}).segment(SEG_STR)[Symbol.iterator]().next().value.segment.length", 5, defaultMaxGap, false)
		evalSetup("temporal.js", `const invalid = "0".repeat((8 << 20) - 3) + "\uD800";`)
		for _, expr := range []string{
			"Temporal.PlainDate.from(invalid)",
			"Temporal.Duration.from(invalid)",
			"Temporal.Instant.from(invalid)",
			"new Temporal.ZonedDateTime(0n, invalid)",
			"new Temporal.Duration(1).total({unit: 'days', relativeTo: invalid})",
		} {
			runJS(t, expr, expr, 10, 1<<20, true)
		}
		for _, expr := range []string{
			"Temporal.PlainDate.from({monthCode: invalid})",
			"Temporal.PlainDate.from({calendar: 'gregory', era: invalid, eraYear: 1, month: 1, day: 1})",
			"Temporal.ZonedDateTime.from({offset: invalid})",
		} {
			runJS(t, expr, expr, 0, 1<<20, true)
		}
	})
}

func TestFirstPollBudget(t *testing.T) {
	ctx := t.Context()
	shortRace := testing.Short() && raceEnabled
	pickSize := func(full, scaled int) int {
		if shortRace {
			return scaled
		}
		return full
	}
	weakRemaining := 240000
	if testing.Short() {
		weakRemaining = 66000
	}
	cacheCount := 50000
	if testing.Short() || limits.SmallAddressSpace {
		cacheCount = 5000
	}
	floats := fmt.Sprintf(`const floats = Array(%d).fill(1.5)`, pickSize(600000, 100000))
	const shape = `
		const obj = {};
		for (let i = 0; i < 20000; i++) obj["k" + i] = i;
		delete obj.k1;
	`
	for _, tc := range []struct {
		setup           string
		code            string
		deferRejections bool
		polls           uint64
	}{
		{
			setup: shape,
			code:  `Object.keys(obj)`,
		},
		{
			setup: shape,
			code:  `Reflect.ownKeys(obj)`,
			// Reserve the output, then collect the names across the deletion hole.
			polls: 2,
		},
		{
			setup: shape,
			code:  `for (const k in obj) break`,
		},
		{
			setup: `
				const registry = new FinalizationRegistry(() => {}), targets = [];
				for (let i = 0; i < 20000; i++) {
					const target = {};
					targets.push(target);
					registry.register(target, i, target);
				}
				for (let i = 5000; i < 20000; i++) registry.unregister(targets[i]);
			`,
			code: `registry.unregister(targets[0])`,
		},
		{
			setup: `
				const view = new Int32Array(new SharedArrayBuffer(4));
				for (let i = 0; i < 68000; i++) Atomics.waitAsync(view, 0, 0);
				Atomics.notify(view, 0, 51000);
			`,
			code: `Atomics.notify(view, 0, 1)`,
		},
		{
			deferRejections: true,
			setup: `
				const rejected = Array.from({length: 40000}, (_, i) => Promise.reject(i));
				for (let i = 0; i < 19999; i++) rejected[i].catch(() => {});
			`,
			code: `rejected[19999].catch(() => {})`,
		},
		{
			setup: fmt.Sprintf(`const ints = Array(%d).fill(1)`, pickSize(1<<20, 1<<17)),
			code:  `JSON.stringify(ints)`,
		},
		{
			setup: `const sym = Symbol("a".repeat(5<<20))`,
			code:  `sym.toString()`,
		},
		{
			setup: `let tail = "a".repeat(5<<20); tail += "x"; tail += "x"; tail += "x"; tail += "x";`,
			code:  `tail + "x"`,
		},
		{
			setup: "function read(o) {" + strings.Repeat("o.x;", cacheCount) + "}",
			code:  `read({})`,
		},
		{
			setup: floats,
			code:  `floats.toReversed()`,
		},
		{
			setup: fmt.Sprintf(`const text = "a".repeat(%d)`, pickSize(9<<20, 2<<20)),
			code:  `JSON.stringify(text)`,
		},
		{
			setup: floats,
			code:  `[...floats]`,
		},
		{
			setup: floats,
			// A mapper forces IteratorToList to box the packed numbers.
			code: `Float64Array.from(floats, x => x)`,
		},
		{
			setup: floats,
			code:  `floats[0] = "x"`,
		},
		{
			setup: fmt.Sprintf(`const boxed = Array(%d).fill(null)`, pickSize(400000, 100000)),
			code:  `boxed.unshift("x")`,
		},
		{
			setup: floats,
			code:  `floats.concat(floats)`,
		},
		{
			setup: `const big="a".repeat(5<<20)`,
			code:  `Error.prototype.toString.call({name:big,message:"x"})`,
		},
		{
			setup: `const big="a".repeat(5<<20)`,
			code:  `RegExp.prototype.toString.call({source:big,flags:"g"})`,
		},
		{
			setup: `const numbers=new Float64Array(600000)`,
			code:  `numbers.sort()`,
		},
		{
			setup: `const items=Array(400000).fill("x")`,
			code:  `items.toSorted()`,
		},
		{
			setup: `const sep = "x".repeat(5<<20)`,
			code:  `["a","b"].join(sep)`,
		},
		{
			setup: `const part = "x".repeat(5<<20)`,
			code:  `["a",part].join("")`,
		},
		{
			setup: `const part = "x".repeat(5<<20)`,
			code:  `["a",part].join(",")`,
		},
		{
			code: `2n ** 40000000n`,
		},
		{
			setup: fmt.Sprintf(`const view = new Uint8Array(%d)`, pickSize(400000, 80000)),
			code:  `Reflect.ownKeys(view)`,
		},
		{
			setup: fmt.Sprintf(`const set = new Set(); for (let i = 0; i < %d; i++) set.add(i)`, pickSize(400000, 80000)),
			code:  `set.difference(set)`,
		},
		{
			// Keep every key alive and use heap values so the last deletion
			// takes the tracked key count just below a quarter of its peak.
			setup: fmt.Sprintf(`
				const map = new WeakMap(), keys = [], n = %d;
				for (let i = 0; i < 4*n; i++) {
					const key = {};
					keys.push(key);
					map.set(key, key);
				}
				for (let i = n; i < 4*n; i++) map.delete(keys[i]);
			`, weakRemaining),
			code: `map.delete(keys[0])`,
		},
		{
			code: `1n << 40000000n`,
		},
		{
			setup: fmt.Sprintf(`const text = "x".repeat(%d); text.length`, pickSize(1<<20, 256<<10)),
			code:  `text.split("")`,
		},
		{
			setup: fmt.Sprintf(`const big = 1n << %dn`, pickSize(16777216, 2097152)),
			code:  `big.toString(2)`,
		},
		{
			setup: fmt.Sprintf(`const data = new Uint8Array(%d)`, pickSize(8<<20, 2<<20)),
			code:  `data.toHex()`,
		},
		{
			setup: fmt.Sprintf(`const data = new Uint8Array(%d)`, pickSize(8<<20, 2<<20)),
			code:  `data.toBase64()`,
		},
		{
			code: fmt.Sprintf(`"x".padStart(%d)`, pickSize(16<<20, 2<<20)),
		},
		{
			code: fmt.Sprintf(`"x".padEnd(%d, "é")`, pickSize(8<<20, 2<<20)),
		},
		{
			code: fmt.Sprintf(`"x".repeat(%d)`, pickSize(16<<20, 2<<20)),
		},
		{
			setup: fmt.Sprintf(`const composed = "é".repeat(%d)`, pickSize(4<<20, 512<<10)),
			code:  `composed.normalize("NFD")`,
		},
		{
			setup: fmt.Sprintf(`const text = "x".repeat(%d), groups = new RegExp("()".repeat(400), "g"); text.length`, pickSize(1<<18, 1<<16)),
			code:  `text.replace(groups, () => "")`,
		},
		{
			setup: fmt.Sprintf(`const text = "x".repeat(%d); text.length`, pickSize(1<<20, 256<<10)),
			code:  `text.replaceAll("", () => "")`,
		},
		{
			setup: fmt.Sprintf(`const buf = new ArrayBuffer(%d)`, pickSize(32<<20, 2<<20)),
			code:  `buf.slice()`,
		},
		{
			setup: fmt.Sprintf(`const big = "x".repeat(%d)`, pickSize(16<<20, 2<<20)),
			code:  `Symbol(big)`,
		},
		{
			setup: fmt.Sprintf(`const big = "x".repeat(%d)`, pickSize(16<<20, 2<<20)),
			code:  `Symbol.for(big)`,
		},
		{
			setup: fmt.Sprintf(`const big = "x".repeat(%d)`, pickSize(16<<20, 2<<20)),
			code:  `new RegExp(big)`,
		},
		{
			setup: fmt.Sprintf(`const big = "x".repeat(%d)`, pickSize(16<<20, 2<<20)),
			code:  `eval(big)`,
		},
		{
			setup: fmt.Sprintf(`const big = "x".repeat(%d)`, pickSize(16<<20, 2<<20)),
			code:  `(0, eval)(big)`,
		},
		{
			setup: fmt.Sprintf(`const big = "x".repeat(%d)`, pickSize(16<<20, 2<<20)),
			code:  `Function(big)`,
		},
		{
			setup: fmt.Sprintf(`const big = "x".repeat(%d)`, pickSize(16<<20, 2<<20)),
			code:  `new ShadowRealm().evaluate(big)`,
		},
		{
			setup: fmt.Sprintf(`const big = "x".repeat(%d)`, pickSize(16<<20, 2<<20)),
			code:  `new Error(big).stack`,
		},
		{
			setup: fmt.Sprintf(`class BigError extends Error {} BigError.prototype.name = "x".repeat(%d)`, pickSize(16<<20, 2<<20)),
			code:  `new BigError("boom").stack`,
		},
		{
			setup: fmt.Sprintf(`const big = "x".repeat(%d)`, pickSize(16<<20, 2<<20)),
			code:  `({})[big] = 1`,
		},
	} {
		t.Run(tc.code, func(t *testing.T) {
			var vm ekuma.VM
			if tc.deferRejections {
				ekuma.DeferUnhandledRejections(&vm)
			}
			if _, err := runScript(ctx, &vm, "setup", tc.setup); err != nil {
				t.Fatal(err)
			}
			script, err := vm.ParseScript(ctx, "budget", tc.code)
			if err != nil {
				t.Fatal(err)
			}
			_, gap := ekuma.MeasureVMPoll(&vm, max(1, tc.polls), func() { _, err = script.Evaluate(ctx) })
			if !errors.Is(err, ekuma.ErrPollBudgetExceeded) {
				t.Errorf("error = %v, want poll budget exceeded", err)
			}
			if gap > 4<<20 {
				t.Errorf("allocated %d bytes between polls, want <= 4 MiB", gap)
			}
		})
	}
	t.Run("ProxyApply", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "setup", `
			const proxy = new Proxy(function(){}, {apply() { throw 1; }});
			const args = Array(200000).fill(null);
		`); err != nil {
			t.Fatal(err)
		}
		script, err := vm.ParseScript(ctx, "budget", `Reflect.apply(proxy, null, args)`)
		if err != nil {
			t.Fatal(err)
		}
		// Three hole scans and one stack growth precede the proxy. Stop
		// at the next poll, before the argument copy and trap call.
		_, gap := ekuma.MeasureVMPoll(&vm, 5, func() { _, err = script.Evaluate(ctx) })
		if !errors.Is(err, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("error = %v, want poll budget exceeded", err)
		}
		if gap > 4<<20 {
			t.Errorf("allocated %d bytes between polls, want <= 4 MiB", gap)
		}
	})
}

func TestBufferCopyPolls(t *testing.T) {
	ctx := t.Context()
	bufSize := 32 << 20
	var minPolls uint64 = 31
	if testing.Short() {
		bufSize = 4 << 20
		minPolls = 3
	}
	setup := fmt.Sprintf(`
		const n = %d;
		const buf = new ArrayBuffer(n), a = new Uint8Array(buf);
		const shared = new SharedArrayBuffer(n);
		a[n - (1 << 20) - 1] = 7;
	`, bufSize)
	for _, code := range []string{
		"buf.slice()", "shared.slice()", "a.slice()", "a.with(0, 42)", `a.copyWithin(1, 0); if (a[n - (1 << 20)] !== 7) throw new Error("overlap")`,
		"buf.transfer(n+1)", "buf.transferToFixedLength(n+1)", "buf.transferToImmutable(n+1)",
		"a.set(new Int8Array(buf))", "a.set(new Int8Array(shared))",
	} {
		t.Run(code, func(t *testing.T) {
			var vm ekuma.VM
			if _, err := runScript(ctx, &vm, "setup", setup); err != nil {
				t.Fatal(err)
			}
			script, err := vm.ParseScript(ctx, "copy", code)
			if err != nil {
				t.Fatal(err)
			}
			polls, _ := ekuma.MeasureVMPoll(&vm, 0, func() { _, err = script.Evaluate(ctx) })
			if err != nil {
				t.Error(err)
			}
			if polls < minPolls {
				t.Errorf("polls = %d, want >= %d", polls, minPolls)
			}
		})
	}
}

func TestPrivateShapeAndSparseArrayPolling(t *testing.T) {
	ctx := t.Context()

	t.Run("ForInLargePrivateShapePolls", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "setup.js", `
			const obj = {};
			for (let i = 0; i < 70000; i++) {
				obj["k" + i] = i;
			}
			globalThis.obj = obj;
		`); err != nil {
			t.Fatal(err)
		}
		script, err := vm.ParseScript(ctx, "forin.js", `for (let k in obj) { break; }`)
		if err != nil {
			t.Fatal(err)
		}
		ekuma.MeasureVMPoll(&vm, 1, func() {
			_, err = script.Evaluate(ctx)
		})
		if !errors.Is(err, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("for-in error = %v, want %v", err, ekuma.ErrPollBudgetExceeded)
		}
		checkUnusable(t, func() {
			_, _ = runScript(ctx, &vm, "after.js", "1")
		})
	})

	t.Run("SetPrototypeOfPrivateShapeHandOver", func(t *testing.T) {
		var vm ekuma.VM
		v, err := runScript(ctx, &vm, "setproto.js", `
			const obj = {};
			for (let i = 0; i < 2000; i++) {
				obj["p" + i] = i;
			}
			const proto = { inherited: 42 };
			Object.setPrototypeOf(obj, proto);
			obj.p0 + ":" + obj.p1999 + ":" + obj.inherited;
		`)
		if err != nil {
			t.Fatalf("setPrototypeOf script: %v", err)
		}
		if got := v.String(); got != "0:1999:42" {
			t.Errorf("got %q, want %q", got, "0:1999:42")
		}
	})

	t.Run("SparseArrayLengthZeroPolls", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "setup.js", `
			const arr = [];
			for (let i = 0; i < 70000; i++) {
				arr[1000000 + i] = i;
			}
			globalThis.arr = arr;
		`); err != nil {
			t.Fatal(err)
		}
		script, err := vm.ParseScript(ctx, "truncate.js", `arr.length = 0;`)
		if err != nil {
			t.Fatal(err)
		}
		ekuma.MeasureVMPoll(&vm, 1, func() {
			_, err = script.Evaluate(ctx)
		})
		if !errors.Is(err, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("arr.length = 0 error = %v, want %v", err, ekuma.ErrPollBudgetExceeded)
		}
		checkUnusable(t, func() {
			_, _ = runScript(ctx, &vm, "after.js", "1")
		})
	})
}
