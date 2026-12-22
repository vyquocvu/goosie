// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin_test

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/element"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestLockedRunsMaxInt(t *testing.T) {
	type bounds struct {
		i int
		j int
	}

	const tail = 5
	cases := []struct {
		name     string
		start    int
		end      int
		backward bool
		want     []bounds
	}{
		{
			name:     "short_forward_at_maxint",
			start:    math.MaxInt - tail,
			end:      math.MaxInt,
			backward: false,
			want: []bounds{
				{
					i: math.MaxInt - tail,
					j: math.MaxInt,
				},
			},
		},
		{
			name:     "partial_last_run_forward_at_maxint",
			start:    math.MaxInt - poll.Interval - tail,
			end:      math.MaxInt,
			backward: false,
			want: []bounds{
				{
					i: math.MaxInt - poll.Interval - tail,
					j: math.MaxInt - tail,
				},
				{
					i: math.MaxInt - tail,
					j: math.MaxInt,
				},
			},
		},
		{
			name:     "partial_last_run_backward_at_maxint",
			start:    math.MaxInt - poll.Interval - tail,
			end:      math.MaxInt,
			backward: true,
			want: []bounds{
				{
					i: math.MaxInt - poll.Interval,
					j: math.MaxInt,
				},
				{
					i: math.MaxInt - poll.Interval - tail,
					j: math.MaxInt - poll.Interval,
				},
			},
		},
	}

	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	buf := cx.NewArrayBufferObject(cx.Intrinsic(value.IntrinsicArrayBufferPrototype), 1, -1, false)
	taObj := cx.NewTypedArrayObject(cx.Intrinsic(engine.TypedArrayPrototypeIntrinsic(element.Uint8)), element.Uint8, buf, 0, 1)
	ta := value.TypedArrayData(value.ObjectValue(taObj))
	if ta == nil {
		t.Fatal("failed to construct TypedArray")
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []bounds
			const maxCalls = 8
			builtin.LockedRuns(cx, ta, tc.start, tc.end, tc.backward, func(_ []byte, i, j int) bool {
				got = append(got, bounds{
					i: i,
					j: j,
				})
				return len(got) < maxCalls
			})
			if !slices.Equal(got, tc.want) {
				t.Errorf("LockedRuns(%d, %d, backward=%v) = %v, want %v", tc.start, tc.end, tc.backward, got, tc.want)
			}
		})
	}
}

func TestLockedRunsEarlyExitAndPoll(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	buf := cx.NewArrayBufferObject(cx.Intrinsic(value.IntrinsicArrayBufferPrototype), 1, -1, false)
	taObj := cx.NewTypedArrayObject(cx.Intrinsic(engine.TypedArrayPrototypeIntrinsic(element.Uint8)), element.Uint8, buf, 0, 1)
	ta := value.TypedArrayData(value.ObjectValue(taObj))
	if ta == nil {
		t.Fatal("failed to construct TypedArray")
	}

	start := math.MaxInt - poll.Interval - 5
	end := math.MaxInt

	// Early exit stops after the first run without entering the second.
	var calls int
	builtin.LockedRuns(cx, ta, start, end, false, func(_ []byte, i, j int) bool {
		calls++
		return false
	})
	if calls != 1 {
		t.Errorf("early exit calls = %d, want 1", calls)
	}

	// Interrupting during the first run stops at the poll before the second run.
	cause := errors.New("lockedruns-stop")
	var pollCalls int
	err := func() (err error) {
		defer func() {
			if r := recover(); r != nil {
				if sig, ok := r.(*value.InterruptSignal); ok {
					err = sig.Cause
					return
				}
				panic(r)
			}
		}()
		builtin.LockedRuns(cx, ta, start, end, false, func(_ []byte, i, j int) bool {
			pollCalls++
			if pollCalls == 1 {
				cx.Interrupt(cause)
			}
			return pollCalls < 8
		})
		return nil
	}()
	if pollCalls != 1 {
		t.Errorf("interrupted calls = %d, want 1", pollCalls)
	}
	if !errors.Is(err, cause) {
		t.Errorf("interrupt error = %v, want %v", err, cause)
	}
}

func TestTypedArraySliceOverlappingSpeciesAcrossRunBoundary(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)

	// Slice into a species view at byte offset 3 of the same ArrayBuffer across a poll.Interval
	// boundary so forward byte-by-byte aliasing must propagate [1, 2, 3] across the boundary.
	count := poll.Interval + 17
	src := fmt.Sprintf(`
		const count = %d;
		const shift = 3;
		const buf = new ArrayBuffer(count + shift);
		const view = new Uint8Array(buf, 0, count);
		view[0] = 1;
		view[1] = 2;
		view[2] = 3;
		view.constructor = {
			[Symbol.species]: function(len) {
				return new Uint8Array(buf, shift, len);
			}
		};
		const out = view.slice(0, count);
		let bad = -1;
		for (let i = 0; i < count; i++) {
			const want = (i %% shift) + 1;
			if (out[i] !== want) {
				bad = i;
				break;
			}
		}
		bad;
	`, count)
	script, err := cx.ParseScript(nil, "typedarray_slice_overlap.js", wtf8.String(src))
	if err != nil {
		t.Fatalf("ParseScript: %v", err)
	}
	v, _, err := script.ScriptEvaluation()
	if err != nil {
		t.Fatalf("ScriptEvaluation: %v", err)
	}
	if got := v.Number(); got != -1 {
		t.Errorf("first mismatched index = %v, want -1", got)
	}
}
