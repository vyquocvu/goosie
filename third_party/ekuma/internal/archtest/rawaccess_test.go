// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package archtest_test

import (
	"maps"
	"slices"
	"testing"
)

// rawStoreCalls lists the interpreter's raw writes and accesses to writable storage.
var rawStoreCalls = map[string]map[string]int{
	"ExtendElems":  {"agent.execFast": 10},
	"ExtendNums":   {"agent.execFast": 8},
	"ExtendInts":   {"agent.execFast": 6},
	"ExtendSlots":  {"agent.execFast": 2},
	"ElemRef":      {"agent.execFast": 8},
	"SetElem":      {"agent.execFast": 12},
	"SetNum":       {"agent.execFast": 16},
	"SetInt":       {"agent.execFast": 8},
	"SetLength":    {"agent.exec": 1, "agent.execFast": 15},
	"SetShape":     {"agent.exec": 2, "agent.execFast": 2},
	"SetSlot":      {"agent.execFast": 5},
	"Nums":         {"agent.exec": 1, "agent.execFast": 12},
	"Ints":         {"agent.exec": 1, "agent.execFast": 7},
	"SlotRef":      {"agent.execFast": 3},
	"TailBuf":      {"agent.execFast": 1},
	"DequeBuf":     {"agent.execFast": 1},
	"SetBufText":   {"agent.execFast": 2},
	"SetDequeText": {"agent.execFast": 2},
}

// rawLoadMethods are the other methods.
var rawLoadMethods = []string{"BoxedElemCount", "BoxedElemRoom", "Elem", "ElemsShared", "Ext", "HasWritableNums", "Int", "IsPacked", "IsPackedInts", "IsPackedNums", "Num", "NumCount", "NumRoom", "Slot", "SlotCount", "SlotRoom"}

// unguardedUses are the operations of heap that skip the checks of the property operations,
// with the functions outside heap that use them and how often they do.
var unguardedUses = map[string]map[string]int{
	"CacheEntry.AddTo": {
		"agent.exec": 1,
	},
	"CacheEntry.OwnValue": {
		"ExecutionContext.GetVCached": 1,
		"agent.execQuiet":             1,
	},
	"GlobalCache.Remember": {
		"ExecutionContext.getGlobal":        1,
		"ExecutionContext.getGlobalLexical": 1,
		"ExecutionContext.setGlobal":        2,
	},
	"ObjectAccessorAt": {
		"ExecutionContext.GetVCached":     1,
		"ExecutionContext.getOwnProperty": 1,
		"ExecutionContext.setNamed":       1,
		"agent.exec":                      1,
	},
	"ObjectAppendElem": {
		"agent.exec": 2,
	},
	"ObjectFreezeLength": {
		"ExecutionContext.defineArrayLength": 1,
		"agent.execClassDecorateImportOp":    1,
	},
	"ObjectGrowLength": {
		"ExecutionContext.setArrayLength": 1,
	},
	"ObjectInitBinding": {
		"ExecutionContext.initGlobalLex": 1,
	},
	"ObjectPushElement": {
		"ExecutionContext.arrayAppend": 1,
		"ExecutionContext.arrayHole":   1,
	},
	"ObjectSetArrayIndex": {
		"ExecutionContext.newIndexString": 1,
	},
	"ObjectSlotValue": {
		"ExecutionContext.getGlobal":         1,
		"ExecutionContext.getGlobalLexical":  1,
		"ExecutionContext.getIndex":          1,
		"ExecutionContext.getOwnProperty":    1,
		"ExecutionContext.getPrivate":        1,
		"ExecutionContext.readPendingGlobal": 1,
		"ExecutionContext.setGlobal":         1,
		"ExecutionContext.setPrivate":        1,
	},
	"ObjectStoreElement": {
		"ExecutionContext.setIndex":   1,
		"ExecutionContext.storeValue": 1,
	},
	"ObjectStoreMapped": {
		"ExecutionContext.defineMappedArgument": 3,
	},
	"PollerTruncateElements": {
		"ExecutionContext.setArrayLength": 1,
		"ExecutionContext.truncateArray":  1,
	},
	"PropCache.AddTo": {
		"ExecutionContext.definePublicField": 1,
		"agent.exec":                         1,
	},
	"PropCache.RememberAbsent": {
		"ExecutionContext.getNamed": 1,
	},
	"RealmAddMappedElement": {
		"ExecutionContext.newArguments": 1,
	},
	"SpaceRemove": {
		"ExecutionContext.deleteMappedArgument": 1,
		"ExecutionContext.deleteOwnSlot":        1,
		"ExecutionContext.setArrayLength":       1,
	},
}

// TestUnguardedOperations tests that the functions outside heap that use the operations in
// unguardedUses are those listed there. It does not see a function value made from an operation
// in heap.
func TestUnguardedOperations(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		var checks []useCountCheck
		for _, name := range slices.Sorted(maps.Keys(unguardedUses)) {
			checks = append(checks, useCountCheck{
				what: "use of " + name,
				objs: prog.function(t, name),
				want: useCounts{
					"": unguardedUses[name],
				},
			})
		}
		prog.checkUseCountsBatch(t, checks, func(p *checkedPackage) bool {
			return p.path == storagePath
		})
	})
}

// TestRawAccess tests that only the interpreter uses heap.Raw, apart from the files that check the
// others in the ekumavalidate build, and how often it stores through it.
func TestRawAccess(t *testing.T) {
	t.Parallel()
	checkAllPrograms(t, func(t *testing.T, prog *program) {
		prog.checkUses(t, useRule{
			what:         "raw access to an object",
			objs:         prog.function(t, "ObjectRaw"),
			owners:       []string{"agent.exec", "agent.execFast", "agent.trySimpleNewWrapper"},
			skipValidate: true,
		})
		methods := map[string]bool{}
		for m := range prog.typ(t, "Raw").Methods() {
			methods[m.Name()] = true
		}
		var checks []useCountCheck
		for _, name := range slices.Sorted(maps.Keys(rawStoreCalls)) {
			checks = append(checks, useCountCheck{
				what: "call of Raw." + name,
				objs: prog.function(t, "Raw."+name),
				want: useCounts{
					"fast or slow interpreter": rawStoreCalls[name],
				},
			})
			delete(methods, name)
		}
		prog.checkUseCountsBatch(t, checks, nil)
		for _, name := range rawLoadMethods {
			delete(methods, name)
		}
		for _, name := range slices.Sorted(maps.Keys(methods)) {
			t.Errorf("Raw.%s is in neither list", name)
		}
	})
}
