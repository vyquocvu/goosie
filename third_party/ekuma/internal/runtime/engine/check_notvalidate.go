// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !ekumavalidate

package engine

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

type execChecks struct{}

func (ag *agent) enterChecks() {}

func (ag *agent) leaveChecks() {}

func (ag *agent) checkStep(fp *heap.FuncProto, pc int, regs []heap.Value) {}

func (ag *agent) checkActive(fp *heap.FuncProto) {}

func (ag *agent) moveStack() {}

func (ag *agent) abandonStack() {}

func (ag *agent) checkIdleStack() {}

func checkClearedStack([]heap.Value) {}

func poisonFrameRegs([]heap.Value, *heap.FuncProto) {}

func (ag *agent) holdStack() {}

func (ag *agent) holdArgs(args []heap.Value) int {
	return 0
}

func (ag *agent) releaseArgs(n int) {}

func (c *execChecks) forget(int) {}

func (c *execChecks) observeSteps(func(*heap.FuncProto, int)) {}

func (cx *ExecutionContext) checkEntryRead(*heap.FuncProto, int, heap.Value, *heap.Object, *heap.Object, *heap.CacheEntry) {
}

func (cx *ExecutionContext) checkRememberedRead(heap.Value, *heap.Object, *heap.Object, heap.Prop) {
}

func (cx *ExecutionContext) checkGetterHit(*heap.FuncProto, int, heap.Value, *heap.Object, *heap.Object) {
}

func (cx *ExecutionContext) checkOwnGetterHit(*heap.FuncProto, int, heap.Value, *heap.Object, *heap.Object, int32) {
}

func (cx *ExecutionContext) checkLengthHit(*heap.FuncProto, int, heap.Value, float64) {}

func (cx *ExecutionContext) checkTypedArrayLengthHit(*heap.FuncProto, int, heap.Value, float64) {
}

func (cx *ExecutionContext) checkStoreHit(*heap.FuncProto, int, heap.Value, *heap.Object, *heap.Object, int32) {
}

func (cx *ExecutionContext) checkAddHit(*heap.FuncProto, int, *heap.Object, *heap.Object, *heap.Shape) {
}

func (cx *ExecutionContext) checkDefineHit(*heap.FuncProto, int, *heap.Object, *heap.Object, *heap.Shape) {
}

func (cx *ExecutionContext) checkSetterHit(*heap.FuncProto, int, heap.Value, *heap.Object, *heap.Object) {
}

func (cx *ExecutionContext) checkGlobalExists(*heap.FuncProto, int, *heap.Object, *heap.GlobalCache) {
}

func (cx *ExecutionContext) checkGlobalHit(*heap.FuncProto, int, *heap.Object, *heap.GlobalCache, bool) {
}

func (cx *ExecutionContext) checkInstanceofHit(*heap.FuncProto, int, heap.Value, *heap.Object, int32, bool) {
}

func (cx *ExecutionContext) checkInstanceShape(*heap.FuncProto, int, *heap.Object, *heap.RealmPart, *heap.Shape) {
}

func (cx *ExecutionContext) checkReturnedProperty(*heap.FuncProto, heap.Value, *heap.CacheEntry) {
}

func (cx *ExecutionContext) checkLeafBasic(*heap.FuncProto, *heap.Object) {}

func (cx *ExecutionContext) checkLeafParamProp(*heap.FuncProto, *heap.Object, heap.Value, *heap.Object, *heap.CacheEntry) {
}

func (cx *ExecutionContext) checkLeafParamInstanceof(*heap.FuncProto, *heap.Object, heap.Value, *heap.Object, bool) {
}

func (cx *ExecutionContext) checkLeafThisPropLength(*heap.FuncProto, *heap.Object, heap.Value, *heap.Object, *heap.CacheEntry, *heap.Object) {
}

func (cx *ExecutionContext) checkLeafThisPropIndex(*heap.FuncProto, *heap.Object, heap.Value, *heap.Object, *heap.CacheEntry) {
}

func (cx *ExecutionContext) checkLeafThisPropSetGlobal(*heap.FuncProto, *heap.Object, heap.Value, *heap.Object, *heap.CacheEntry) {
}

func (cx *ExecutionContext) checkLeafThisPropBitGlobal(*heap.FuncProto, *heap.Object, heap.Value, *heap.Object, *heap.CacheEntry, *heap.CacheEntry) {
}

func (cx *ExecutionContext) checkLeafThisPropSetConst(*heap.FuncProto, *heap.Object, heap.Value, *heap.Object, *heap.CacheEntry) {
}

func (cx *ExecutionContext) checkLeafThisPropBitOrEqGlobal(*heap.FuncProto, *heap.Object, heap.Value, *heap.Object, *heap.CacheEntry) {
}

func (cx *ExecutionContext) checkLeafThisPropCmpGlobalProp(*heap.FuncProto, *heap.Object, heap.Value, *heap.Object, *heap.CacheEntry, heap.Value, *heap.Object, *heap.CacheEntry) {
}

func (cx *ExecutionContext) checkLeafThisPropSelect(*heap.FuncProto, *heap.Object, heap.Value, *heap.Object, *heap.CacheEntry, heap.Value, *heap.Object, *heap.CacheEntry, bool, *heap.CacheEntry) {
}

func (cx *ExecutionContext) checkSimpleCtorInstance(*heap.FuncProto, int, *heap.FuncProto, *heap.Object, *heap.Shape, *heap.Object, *heap.Shape, *heap.Object) {
}

func (cx *ExecutionContext) checkForwardCtor(*heap.FuncProto, int, *heap.FuncProto, *heap.Shape, *heap.Object, *heap.Object, *heap.Object, *heap.Shape, *heap.Object) {
}

func (cx *ExecutionContext) checkSimpleNewWrapper(*heap.FuncProto, *heap.Object, *heap.Object, *heap.FuncProto, *heap.Shape, *heap.Shape, *heap.Object) {
}

func (cx *ExecutionContext) checkAppend(*heap.Object) {}

func (cx *ExecutionContext) checkObjectAppend(*heap.Object) {}

const validateExec = heap.ValidateExec
