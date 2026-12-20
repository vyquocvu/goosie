package goja

import (
	"fmt"
	"reflect"

	"github.com/dop251/goja/unistring"
)

type resultType uint8

const (
	resultNormal resultType = iota
	resultYield
	resultYieldRes      // a yield that expects a value in return
	resultYieldDelegate // yield*
	resultYieldDelegateRes
	resultAwait
	resultAsyncClosePending
)

// used both as an instruction and as a Value
type yieldMarker struct {
	valueNull
	resultType resultType
}

var (
	await = &yieldMarker{resultType: resultAwait}

	yield            = &yieldMarker{resultType: resultYield}
	yieldRes         = &yieldMarker{resultType: resultYieldRes}
	yieldDelegate    = &yieldMarker{resultType: resultYieldDelegate}
	yieldDelegateRes = &yieldMarker{resultType: resultYieldDelegateRes}
	yieldEmpty       = &yieldMarker{resultType: resultYield}
)

// AsyncContextTracker is a handler that allows to track an async execution context to ensure it remains
// consistent across all callback invocations.
// Whenever a Promise reaction job is scheduled the Grab method is called. It is supposed to return the
// current context. The same context will be supplied to the Resumed method before the reaction job is
// executed. The Exited method is called after the reaction job is finished.
// This means that for each invocation of the Grab method there will be exactly one subsequent invocation
// of Resumed and then Exited methods (assuming the Promise is fulfilled or rejected). Also, the Resumed/Exited
// calls cannot be nested, so Exited can simply clear the current context instead of popping from a stack.
// Note, this works for both async functions and regular Promise.then()/Promise.catch() callbacks.
// See TestAsyncContextTracker for more insight.
//
// To register it call Runtime.SetAsyncContextTracker().
type AsyncContextTracker interface {
	Grab() (trackingObject interface{})
	Resumed(trackingObject interface{})
	Exited()
}

type funcObjectImpl interface {
	source() String
}

type baseFuncObject struct {
	baseObject

	lenProp valueProperty
}

type baseJsFuncObject struct {
	baseFuncObject

	stash   *stash
	privEnv *privateEnv

	prg    *Program
	src    string
	strict bool
}

type funcObject struct {
	baseJsFuncObject
}

type generatorFuncObject struct {
	baseJsFuncObject
}

type asyncGeneratorFuncObject struct {
	baseJsFuncObject
}

type asyncFuncObject struct {
	baseJsFuncObject
}

type classFuncObject struct {
	baseJsFuncObject
	initFields   *Program
	computedKeys []Value

	privateEnvType *privateEnvType
	privateMethods []Value

	derived bool
}

type methodFuncObject struct {
	baseJsFuncObject
	homeObject *Object
}

type generatorMethodFuncObject struct {
	methodFuncObject
}

type asyncGeneratorMethodFuncObject struct {
	methodFuncObject
}

type asyncMethodFuncObject struct {
	methodFuncObject
}

type arrowFuncObject struct {
	baseJsFuncObject
	funcObj   *Object
	newTarget Value
}

type asyncArrowFuncObject struct {
	arrowFuncObject
}

type nativeFuncObject struct {
	baseFuncObject

	f         func(FunctionCall) Value
	construct func(args []Value, newTarget *Object) *Object
}

type wrappedFuncObject struct {
	nativeFuncObject
	wrapped reflect.Value
}

type boundFuncObject struct {
	nativeFuncObject
	wrapped *Object
}

type generatorState uint8

const (
	genStateUndefined generatorState = iota
	genStateSuspendedStart
	genStateExecuting
	genStateSuspendedYield
	genStateSuspendedYieldRes
	genStateCompleted
	genStateSuspendedDelegate
	genStateSuspendedDelegateRes
)

type generatorObject struct {
	baseObject
	gen       generator
	delegated *iteratorRecord
	state     generatorState
}

func (f *nativeFuncObject) source() String {
	return newStringValue(fmt.Sprintf("function %s() { [native code] }", nilSafe(f.getStr("name", nil)).toString()))
}

func (f *nativeFuncObject) export(*objectExportCtx) interface{} {
	return f.f
}

func (f *wrappedFuncObject) exportType() reflect.Type {
	return f.wrapped.Type()
}

func (f *wrappedFuncObject) export(*objectExportCtx) interface{} {
	return f.wrapped.Interface()
}

func (f *funcObject) _addProto(n unistring.String) Value {
	if n == "prototype" {
		if _, exists := f.values[n]; !exists {
			return f.addPrototype()
		}
	}
	return nil
}

func (f *funcObject) getStr(p unistring.String, receiver Value) Value {
	return f.getStrWithOwnProp(f.getOwnPropStr(p), p, receiver)
}

func (f *funcObject) getOwnPropStr(name unistring.String) Value {
	if v := f._addProto(name); v != nil {
		return v
	}

	return f.baseObject.getOwnPropStr(name)
}

func (f *funcObject) setOwnStr(name unistring.String, val Value, throw bool) bool {
	f._addProto(name)
	return f.baseObject.setOwnStr(name, val, throw)
}

func (f *funcObject) setForeignStr(name unistring.String, val, receiver Value, throw bool) (bool, bool) {
	return f._setForeignStr(name, f.getOwnPropStr(name), val, receiver, throw)
}

func (f *funcObject) defineOwnPropertyStr(name unistring.String, descr PropertyDescriptor, throw bool) bool {
	f._addProto(name)
	return f.baseObject.defineOwnPropertyStr(name, descr, throw)
}

func (f *funcObject) deleteStr(name unistring.String, throw bool) bool {
	f._addProto(name)
	return f.baseObject.deleteStr(name, throw)
}

func (f *funcObject) addPrototype() Value {
	proto := f.val.runtime.NewObject()
	proto.self._putProp("constructor", f.val, true, false, true)
	return f._putProp("prototype", proto, true, false, false)
}

func (f *funcObject) hasOwnPropertyStr(name unistring.String) bool {
	if f.baseObject.hasOwnPropertyStr(name) {
		return true
	}

	if name == "prototype" {
		return true
	}
	return false
}

func (f *funcObject) stringKeys(all bool, accum []Value) []Value {
	if all {
		if _, exists := f.values["prototype"]; !exists {
			accum = append(accum, asciiString("prototype"))
		}
	}
	return f.baseFuncObject.stringKeys(all, accum)
}

func (f *funcObject) iterateStringKeys() iterNextFunc {
	if _, exists := f.values["prototype"]; !exists {
		f.addPrototype()
	}
	return f.baseFuncObject.iterateStringKeys()
}

func (f *baseFuncObject) createInstance(newTarget *Object) *Object {
	r := f.val.runtime
	if newTarget == nil {
		newTarget = f.val
	}
	proto := r.getPrototypeFromCtor(newTarget, nil, r.global.ObjectPrototype)

	return f.val.runtime.newBaseObject(proto, classObject).val
}

func (f *baseJsFuncObject) source() String {
	return newStringValue(f.src)
}

func (f *baseJsFuncObject) construct(args []Value, newTarget *Object) *Object {
	if newTarget == nil {
		newTarget = f.val
	}
	proto := newTarget.self.getStr("prototype", nil)
	var protoObj *Object
	if p, ok := proto.(*Object); ok {
		protoObj = p
	} else {
		protoObj = f.val.runtime.global.ObjectPrototype
	}

	obj := f.val.runtime.newBaseObject(protoObj, classObject).val
	ret := f.call(FunctionCall{
		This:      obj,
		Arguments: args,
	}, newTarget)

	if ret, ok := ret.(*Object); ok {
		return ret
	}
	return obj
}

func (f *classFuncObject) Call(FunctionCall) Value {
	panic(f.val.runtime.NewTypeError("Class constructor cannot be invoked without 'new'"))
}

func (f *classFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *classFuncObject) vmCall(vm *vm, n int) {
	f.Call(FunctionCall{})
}

func (f *classFuncObject) exportType() reflect.Type {
	return reflectTypeCtor
}

func (f *classFuncObject) Construct(ccall ConstructorCall) *Object {
	return f.construct(ccall.Arguments, ccall.NewTarget)
}

func (f *classFuncObject) export(*objectExportCtx) interface{} {
	return f.Construct
}

func (f *classFuncObject) createInstance(args []Value, newTarget *Object) (instance *Object) {
	if f.derived {
		if ctor := f.prototype.self.assertConstructor(); ctor != nil {
			instance = ctor(args, newTarget)
		} else {
			panic(f.val.runtime.NewTypeError("Super constructor is not a constructor"))
		}
	} else {
		instance = f.baseFuncObject.createInstance(newTarget)
	}
	return
}

func (f *classFuncObject) _initFields(instance *Object) {
	if f.privateEnvType != nil {
		penv := instance.self.getPrivateEnv(f.privateEnvType, true)
		penv.methods = f.privateMethods
	}
	if f.initFields != nil {
		vm := f.val.runtime.vm
		vm.pushCtx()
		vm.prg = f.initFields
		vm.stash = f.stash
		vm.privEnv = f.privEnv
		vm.newTarget = nil
		// enterFunc derives the stack base from vm.args, which otherwise still
		// holds the argument count of whichever function is executing 'new'.
		vm.args = 0

		// so that 'super' base could be correctly resolved (including from direct eval())
		vm.push(f.val)

		vm.sb = vm.sp
		vm.push(instance)
		vm.pc = 0
		ex := vm.runTry()
		vm.popCtx()
		if ex != nil {
			panic(ex)
		}
		vm.sp -= 2
	}
}

func (f *classFuncObject) construct(args []Value, newTarget *Object) *Object {
	if newTarget == nil {
		newTarget = f.val
	}
	if f.prg == nil {
		instance := f.createInstance(args, newTarget)
		f._initFields(instance)
		return instance
	} else {
		var instance *Object
		var thisVal Value
		if !f.derived {
			instance = f.createInstance(args, newTarget)
			f._initFields(instance)
			thisVal = instance
		}
		ret := f._call(args, newTarget, thisVal)

		if ret, ok := ret.(*Object); ok {
			return ret
		}
		if f.derived {
			r := f.val.runtime
			if ret != _undefined {
				panic(r.NewTypeError("Derived constructors may only return object or undefined"))
			}
			if v := r.vm.stack[r.vm.sp+1]; v != nil { // using residual 'this' value (a bit hacky)
				instance = r.toObject(v)
			} else {
				panic(r.newError(r.getReferenceError(), "Must call super constructor in derived class before returning from derived constructor"))
			}
		}
		return instance
	}
}

func (f *classFuncObject) assertConstructor() func(args []Value, newTarget *Object) *Object {
	return f.construct
}

func (f *baseJsFuncObject) Call(call FunctionCall) Value {
	return f.call(call, nil)
}

func (f *arrowFuncObject) Call(call FunctionCall) Value {
	return f._call(call.Arguments, f.newTarget, nil)
}

func (f *baseJsFuncObject) __call(args []Value, newTarget, this Value) (Value, *Exception) {
	vm := f.val.runtime.vm

	vm.stack.expand(vm.sp + len(args) + 1)
	vm.stack[vm.sp] = f.val
	vm.sp++
	vm.stack[vm.sp] = this
	vm.sp++
	for _, arg := range args {
		if arg != nil {
			vm.stack[vm.sp] = arg
		} else {
			vm.stack[vm.sp] = _undefined
		}
		vm.sp++
	}

	vm.pushTryFrame(tryPanicMarker, -1)
	defer vm.popTryFrame()

	var needPop bool
	if vm.prg != nil {
		vm.pushCtx()
		vm.callStack = append(vm.callStack, context{pc: -2}) // extra frame so that run() halts after ret
		needPop = true
	} else {
		vm.pc = -2
		vm.pushCtx()
	}

	vm.args = len(args)
	vm.prg = f.prg
	vm.stash = f.stash
	vm.privEnv = f.privEnv
	vm.newTarget = newTarget
	vm.pc = 0
	for {
		ex := vm.runTryInner()
		if ex != nil {
			return nil, ex
		}
		if vm.halted() {
			break
		}
	}
	if needPop {
		vm.popCtx()
	}

	return vm.pop(), nil
}

func (f *baseJsFuncObject) _call(args []Value, newTarget, this Value) Value {
	res, ex := f.__call(args, newTarget, this)
	if ex != nil {
		panic(ex)
	}
	return res
}

func (f *baseJsFuncObject) call(call FunctionCall, newTarget Value) Value {
	return f._call(call.Arguments, newTarget, nilSafe(call.This))
}

func (f *baseJsFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *baseFuncObject) exportType() reflect.Type {
	return reflectTypeFunc
}

func (f *baseFuncObject) typeOf() String {
	return stringFunction
}

func (f *baseJsFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *funcObject) assertConstructor() func(args []Value, newTarget *Object) *Object {
	return f.construct
}

func (f *baseJsFuncObject) vmCall(vm *vm, n int) {
	vm.pushCtx()
	vm.args = n
	vm.prg = f.prg
	vm.stash = f.stash
	vm.privEnv = f.privEnv
	vm.pc = 0
	vm.stack[vm.sp-n-1], vm.stack[vm.sp-n-2] = vm.stack[vm.sp-n-2], vm.stack[vm.sp-n-1]
}

func (f *arrowFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *arrowFuncObject) vmCall(vm *vm, n int) {
	vm.pushCtx()
	vm.args = n
	vm.prg = f.prg
	vm.stash = f.stash
	vm.privEnv = f.privEnv
	vm.pc = 0
	vm.stack[vm.sp-n-1], vm.stack[vm.sp-n-2] = nil, vm.stack[vm.sp-n-1]
	vm.newTarget = f.newTarget
}

func (f *arrowFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *baseFuncObject) init(name unistring.String, length Value) {
	f.baseObject.init()

	f.lenProp.configurable = true
	f.lenProp.value = length
	f._put("length", &f.lenProp)

	f._putProp("name", stringValueFromRaw(name), false, false, true)
}

func hasInstance(val *Object, v Value) bool {
	if v, ok := v.(*Object); ok {
		o := val.self.getStr("prototype", nil)
		if o1, ok := o.(*Object); ok {
			for {
				v = v.self.proto()
				if v == nil {
					return false
				}
				if o1 == v {
					return true
				}
			}
		} else {
			panic(val.runtime.NewTypeError("prototype is not an object"))
		}
	}

	return false
}

func (f *baseFuncObject) hasInstance(v Value) bool {
	return hasInstance(f.val, v)
}

func (f *nativeFuncObject) defaultConstruct(ccall func(ConstructorCall) *Object, args []Value, newTarget *Object) *Object {
	obj := f.createInstance(newTarget)
	ret := ccall(ConstructorCall{
		This:      obj,
		Arguments: args,
		NewTarget: newTarget,
	})

	if ret != nil {
		return ret
	}
	return obj
}

func (f *nativeFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	if f.f != nil {
		return f.f, true
	}
	return nil, false
}

func (f *nativeFuncObject) vmCall(vm *vm, n int) {
	if f.f != nil {
		vm.pushCtx()
		vm.prg = nil
		vm.sb = vm.sp - n // so that [sb-1] points to the callee
		ret := f.f(FunctionCall{
			Arguments: vm.stack[vm.sp-n : vm.sp],
			This:      vm.stack[vm.sp-n-2],
		})
		if ret == nil {
			ret = _undefined
		}
		vm.stack[vm.sp-n-2] = ret
		vm.popCtx()
	} else {
		vm.stack[vm.sp-n-2] = _undefined
	}
	vm.sp -= n + 1
	vm.pc++
}

func (f *nativeFuncObject) assertConstructor() func(args []Value, newTarget *Object) *Object {
	return f.construct
}

func (f *boundFuncObject) hasInstance(v Value) bool {
	return instanceOfOperator(v, f.wrapped)
}

func (f *baseJsFuncObject) prepareForVmCall(call FunctionCall) {
	vm := f.val.runtime.vm
	args := call.Arguments
	vm.stack.expand(vm.sp + len(args) + 1)
	vm.stack[vm.sp] = call.This
	vm.sp++
	vm.stack[vm.sp] = f.val
	vm.sp++
	for _, arg := range args {
		if arg != nil {
			vm.stack[vm.sp] = arg
		} else {
			vm.stack[vm.sp] = _undefined
		}
		vm.sp++
	}
}

func (f *baseJsFuncObject) asyncCall(call FunctionCall, vmCall func(*vm, int)) Value {
	f.prepareForVmCall(call)
	ar := &asyncRunner{
		f:      f.val,
		vmCall: vmCall,
	}
	ar.start(len(call.Arguments))
	return ar.promiseCap.promise
}

func (f *asyncFuncObject) Call(call FunctionCall) Value {
	return f.asyncCall(call, f.baseJsFuncObject.vmCall)
}

func (f *asyncFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *asyncFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *asyncArrowFuncObject) Call(call FunctionCall) Value {
	return f.asyncCall(call, f.arrowFuncObject.vmCall)
}

func (f *asyncArrowFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *asyncArrowFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *asyncArrowFuncObject) vmCall(vm *vm, n int) {
	f.asyncVmCall(vm, n, f.arrowFuncObject.vmCall)
}

func (f *asyncMethodFuncObject) Call(call FunctionCall) Value {
	return f.asyncCall(call, f.methodFuncObject.vmCall)
}

func (f *asyncMethodFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *asyncMethodFuncObject) export(ctx *objectExportCtx) interface{} {
	return f.Call
}

func (f *asyncMethodFuncObject) vmCall(vm *vm, n int) {
	f.asyncVmCall(vm, n, f.methodFuncObject.vmCall)
}

func (f *baseJsFuncObject) asyncVmCall(vm *vm, n int, vmCall func(*vm, int)) {
	ar := &asyncRunner{
		f:      f.val,
		vmCall: vmCall,
	}
	ar.start(n)
	vm.push(ar.promiseCap.promise)
	vm.pc++
}

func (f *asyncFuncObject) vmCall(vm *vm, n int) {
	f.asyncVmCall(vm, n, f.baseJsFuncObject.vmCall)
}

type asyncRunner struct {
	gen        generator
	promiseCap *promiseCapability
	f          *Object
	vmCall     func(*vm, int)
}

func (ar *asyncRunner) onFulfilled(call FunctionCall) Value {
	ar.gen.vm.curAsyncRunner = ar
	defer func() {
		ar.gen.vm.curAsyncRunner = nil
	}()
	arg := call.Argument(0)
	res, resType, ex := ar.gen.next(arg)
	ar.step(res, resType, ex)
	return _undefined
}

func (ar *asyncRunner) onRejected(call FunctionCall) Value {
	ar.gen.vm.curAsyncRunner = ar
	defer func() {
		ar.gen.vm.curAsyncRunner = nil
	}()
	reason := call.Argument(0)
	res, resType, ex := ar.gen.nextThrow(reason)
	ar.step(res, resType, ex)
	return _undefined
}

func (ar *asyncRunner) step(res Value, resType resultType, ex *Exception) {
	r := ar.f.runtime
	if ex != nil {
		ar.promiseCap.reject(ex.val)
		return
	}
	if resType == resultNormal {
		ar.promiseCap.resolve(res)
		return
	}

	// await
	promise := r.promiseResolve(r.getPromise(), res)
	promise.self.(*Promise).addReactions(&promiseReaction{
		typ:         promiseReactionFulfill,
		handler:     &jobCallback{callback: ar.onFulfilled},
		asyncRunner: ar,
	}, &promiseReaction{
		typ:         promiseReactionReject,
		handler:     &jobCallback{callback: ar.onRejected},
		asyncRunner: ar,
	})
}

func (ar *asyncRunner) start(nArgs int) {
	r := ar.f.runtime
	ar.gen.vm = r.vm
	ar.promiseCap = r.newPromiseCapability(r.getPromise())
	sp := r.vm.sp
	ar.gen.enter()
	ar.vmCall(r.vm, nArgs)
	res, resType, ex := ar.gen.step()
	ar.step(res, resType, ex)
	if ex != nil {
		r.vm.sp = sp - nArgs - 2
	}
	r.vm.popTryFrame()
	r.vm.popCtx()
}

type generator struct {
	ctx       execCtx
	vm        *vm
	returning Value

	tryStackLen, iterStackLen, refStackLen uint32
}

func (g *generator) storeLengths() {
	g.tryStackLen, g.iterStackLen, g.refStackLen = uint32(len(g.vm.tryStack)), uint32(len(g.vm.iterStack)), uint32(len(g.vm.refStack))
}

func (g *generator) enter() {
	g.vm.pushCtx()
	g.vm.pushTryFrame(tryPanicMarker, -1)
	g.vm.prg, g.vm.sb, g.vm.pc = nil, -1, -2 // so that vm.run() halts after ret
	g.storeLengths()
}

func (g *generator) enterNextFinallyFrame() (canContinue bool) {
	vm := g.vm
	callStackLen := len(vm.callStack)

	for len(vm.tryStack) > 0 {
		tf := &vm.tryStack[len(vm.tryStack)-1]
		if int(tf.callStackLen) != callStackLen { // have we breached the function boundary?
			break
		}
		ex := vm.restoreStacks(tf.iterLen, tf.refLen)
		if ex != nil {
			vm.throw(ex)
			return true
		}
		if tf.finallyPos >= 0 {
			vm.sp = int(tf.sp)
			vm.stash = tf.stash
			vm.privEnv = tf.privEnv
			vm.pc = int(tf.finallyPos)
			tf.catchPos = tryPanicMarker
			tf.finallyPos = -1
			tf.finallyRet = -2 // -1 would cause it to continue after leaveFinally
			return true
		}
		vm.popTryFrame()
	}
	return
}

func (g *generator) step() (res Value, resultType resultType, ex *Exception) {
	vm := g.vm
	if g.returning == nil {
		for {
			ex = vm.runTryInner()
			if ex != nil {
				return
			}
			if vm.halted() {
				break
			}
		}
		res = vm.pop()
	} else {
		for {
			ex = vm.runTryInner()
			if ex != nil {
				if vm.prg != nil || vm.pc != -2 {
					// The exception was thrown in the outermost finally block, it never got to leaveFinally
					// which does popTryFrame()
					vm.popTryFrame()
				}
				return
			}

			if vm.prg != nil && vm.pc == -2 { // normal exit from finally
				if g.enterNextFinallyFrame() {
					continue
				}

				// All finally blocks have exited without result
				res, g.returning = g.returning, nil
				ex = vm.restoreStacks(g.iterStackLen, g.refStackLen)
				if ex != nil {
					return
				}
				vm.sp = vm.sb - 1
				vm.callStack = vm.callStack[:len(vm.callStack)-1]

				return
			}
			res = vm.pop()
			if vm.prg == nil { // It was a return, not a yield
				return
			}
			break
		}
	}

	if ym, ok := res.(*yieldMarker); ok {
		resultType = ym.resultType
		g.ctx = execCtx{}
		vm.pc = -vm.pc + 1
		if res != yieldEmpty {
			res = vm.pop()
		} else {
			res = nil
		}
		vm.suspend(&g.ctx, g.tryStackLen, g.iterStackLen, g.refStackLen)
		vm.sp = vm.sb - 1
		vm.callStack = vm.callStack[:len(vm.callStack)-1] // remove the frame with pc == -2, as ret would do
	}
	return
}

func (g *generator) enterNext() {
	g.vm.pushCtx()
	g.vm.pushTryFrame(tryPanicMarker, -1)
	g.vm.callStack = append(g.vm.callStack, context{pc: -2}) // extra frame so that vm.run() halts after ret
	g.storeLengths()
	g.vm.resume(&g.ctx)
}

func (g *generator) next(v Value) (Value, resultType, *Exception) {
	g.enterNext()
	if v != nil {
		g.vm.push(v)
	}
	res, done, ex := g.step()
	g.vm.popTryFrame()
	g.vm.popCtx()
	return res, done, ex
}

func (g *generator) nextThrow(v interface{}) (Value, resultType, *Exception) {
	g.enterNext()
	ex := g.vm.handleThrow(v)
	if ex != nil {
		g.vm.popTryFrame()
		g.vm.popCtx()
		return nil, resultNormal, ex
	}

	res, resType, ex := g.step()
	g.vm.popTryFrame()
	g.vm.popCtx()
	return res, resType, ex
}

func (g *generatorObject) init(vmCall func(*vm, int), nArgs int) {
	g.baseObject.init()
	vm := g.val.runtime.vm
	g.gen.vm = vm

	g.gen.enter()
	vmCall(vm, nArgs)

	_, _, ex := g.gen.step()

	vm.popTryFrame()
	if ex != nil {
		panic(ex)
	}

	g.state = genStateSuspendedStart
	vm.popCtx()
}

func (g *generatorObject) validate() {
	if g.state == genStateExecuting {
		panic(g.val.runtime.NewTypeError("Illegal generator state"))
	}
}

func (g *generatorObject) step(res Value, resType resultType, ex *Exception) Value {
	if ex != nil {
		g.delegated = nil
		g.state = genStateCompleted
		panic(ex)
	}
	switch resType {
	case resultYield:
		g.state = genStateSuspendedYield
		return g.val.runtime.createIterResultObject(res, false)
	case resultYieldDelegate:
		g.state = genStateSuspendedYield
		return g.delegate(res)
	case resultYieldRes:
		g.state = genStateSuspendedYieldRes
		return g.val.runtime.createIterResultObject(res, false)
	case resultYieldDelegateRes:
		g.state = genStateSuspendedYieldRes
		return g.delegate(res)
	case resultNormal:
		g.state = genStateCompleted
		return g.val.runtime.createIterResultObject(res, true)
	default:
		panic(g.val.runtime.NewTypeError("Runtime bug: unexpected result type: %v", resType))
	}
}

func (g *generatorObject) delegate(v Value) Value {
	ex := g.val.runtime.try(func() {
		g.delegated = g.val.runtime.getIterator(v, nil)
	})
	if ex != nil {
		g.delegated = nil
		g.state = genStateCompleted
		return g.step(g.gen.nextThrow(ex))
	}
	return g.next(_undefined)
}

func (g *generatorObject) tryCallDelegated(fn func() (Value, bool)) (ret Value, done bool) {
	ex := g.val.runtime.try(func() {
		ret, done = fn()
	})
	if ex != nil {
		g.delegated = nil
		g.state = genStateExecuting
		return g.step(g.gen.nextThrow(ex)), false
	}
	return
}

func (g *generatorObject) callDelegated(method func(FunctionCall) Value, v Value) (Value, bool) {
	res := g.val.runtime.toObject(method(FunctionCall{This: g.delegated.iterator, Arguments: []Value{v}}))
	if iteratorComplete(res) {
		g.delegated = nil
		return iteratorValue(res), true
	}
	return res, false
}

func (g *generatorObject) next(v Value) Value {
	g.validate()
	if g.state == genStateCompleted {
		return g.val.runtime.createIterResultObject(_undefined, true)
	}
	if g.delegated != nil {
		res, done := g.tryCallDelegated(func() (Value, bool) {
			return g.callDelegated(g.delegated.next, v)
		})
		if !done {
			return res
		} else {
			v = res
		}
	}
	if g.state != genStateSuspendedYieldRes {
		v = nil
	}
	g.state = genStateExecuting
	return g.step(g.gen.next(v))
}

func (g *generatorObject) throw(v Value) Value {
	g.validate()
	if g.state == genStateSuspendedStart {
		g.state = genStateCompleted
	}
	if g.state == genStateCompleted {
		panic(v)
	}
	if d := g.delegated; d != nil {
		res, done := g.tryCallDelegated(func() (Value, bool) {
			method := toMethod(g.delegated.iterator.self.getStr("throw", nil))
			if method != nil {
				return g.callDelegated(method, v)
			}
			g.delegated = nil
			d.returnIter()
			panic(g.val.runtime.NewTypeError("The iterator does not provide a 'throw' method"))
		})
		if !done {
			return res
		}
		if g.state != genStateSuspendedYieldRes {
			res = nil
		}
		g.state = genStateExecuting
		return g.step(g.gen.next(res))
	}
	g.state = genStateExecuting
	return g.step(g.gen.nextThrow(v))
}

func (g *generatorObject) _return(v Value) Value {
	g.validate()
	if g.state == genStateSuspendedStart {
		g.state = genStateCompleted
	}

	if g.state == genStateCompleted {
		return g.val.runtime.createIterResultObject(v, true)
	}

	if d := g.delegated; d != nil {
		res, done := g.tryCallDelegated(func() (Value, bool) {
			method := toMethod(g.delegated.iterator.self.getStr("return", nil))
			if method != nil {
				return g.callDelegated(method, v)
			}
			g.delegated = nil
			return v, true
		})
		if !done {
			return res
		} else {
			v = res
		}
	}

	g.gen.returning = v
	g.state = genStateExecuting
	g.gen.enterNext()
	canContinue := g.gen.enterNextFinallyFrame()
	if !canContinue {
		vm := g.gen.vm
		g.state = genStateCompleted

		vm.popTryFrame()

		ex := vm.restoreStacks(g.gen.iterStackLen, g.gen.refStackLen)

		if ex != nil {
			panic(ex)
		}

		vm.callStack = vm.callStack[:len(vm.callStack)-1]
		vm.sp = vm.sb - 1
		vm.popCtx()

		return g.val.runtime.createIterResultObject(v, true)
	}
	res, done, ex := g.gen.step()
	vm := g.gen.vm
	vm.popTryFrame()
	vm.popCtx()

	return g.step(res, done, ex)
}

func (f *baseJsFuncObject) generatorCall(vmCall func(*vm, int), nArgs int) Value {
	o := &Object{runtime: f.val.runtime}

	genObj := &generatorObject{
		baseObject: baseObject{
			class:      classObject,
			val:        o,
			extensible: true,
		},
	}
	o.self = genObj
	genObj.init(vmCall, nArgs)
	genObj.prototype = o.runtime.getPrototypeFromCtor(f.val, nil, o.runtime.getGeneratorPrototype())
	return o
}

func (f *baseJsFuncObject) generatorVmCall(vmCall func(*vm, int), nArgs int) {
	vm := f.val.runtime.vm
	vm.push(f.generatorCall(vmCall, nArgs))
	vm.pc++
}

func (f *generatorFuncObject) vmCall(_ *vm, nArgs int) {
	f.generatorVmCall(f.baseJsFuncObject.vmCall, nArgs)
}

func (f *generatorFuncObject) Call(call FunctionCall) Value {
	f.prepareForVmCall(call)
	return f.generatorCall(f.baseJsFuncObject.vmCall, len(call.Arguments))
}

func (f *generatorFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *generatorFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *generatorFuncObject) assertConstructor() func(args []Value, newTarget *Object) *Object {
	return nil
}

func (f *generatorMethodFuncObject) vmCall(_ *vm, nArgs int) {
	f.generatorVmCall(f.methodFuncObject.vmCall, nArgs)
}

func (f *generatorMethodFuncObject) Call(call FunctionCall) Value {
	f.prepareForVmCall(call)
	return f.generatorCall(f.methodFuncObject.vmCall, len(call.Arguments))
}

func (f *generatorMethodFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *generatorMethodFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *asyncGeneratorFuncObject) vmCall(_ *vm, nArgs int) {
	f.asyncGeneratorVmCall(f.baseJsFuncObject.vmCall, nArgs)
}

func (f *asyncGeneratorFuncObject) Call(call FunctionCall) Value {
	f.prepareForVmCall(call)
	return f.asyncGeneratorCall(f.baseJsFuncObject.vmCall, len(call.Arguments))
}

func (f *asyncGeneratorFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *asyncGeneratorFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *asyncGeneratorMethodFuncObject) vmCall(_ *vm, nArgs int) {
	f.asyncGeneratorVmCall(f.methodFuncObject.vmCall, nArgs)
}

func (f *asyncGeneratorMethodFuncObject) Call(call FunctionCall) Value {
	f.prepareForVmCall(call)
	return f.asyncGeneratorCall(f.methodFuncObject.vmCall, len(call.Arguments))
}

func (f *asyncGeneratorMethodFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *asyncGeneratorMethodFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (g *generator) suspendMid() {
	vm := g.vm
	g.ctx = execCtx{}
	vm.suspend(&g.ctx, g.tryStackLen, g.iterStackLen, g.refStackLen)
	vm.sp = vm.sb - 1
	vm.callStack = vm.callStack[:len(vm.callStack)-1]
}

type asyncGenReqKind uint8

const (
	asyncGenReqNext asyncGenReqKind = iota
	asyncGenReqReturn
	asyncGenReqThrow
)

type asyncGenRequest struct {
	kind asyncGenReqKind
	arg  Value
	cap  *promiseCapability
}

type asyncGenAwaitKind uint8

const (
	asyncGenAwaitNone asyncGenAwaitKind = iota
	asyncGenAwaitYield
	asyncGenAwaitAwait
	asyncGenAwaitReturn
	asyncGenAwaitCompletedReturn
	asyncGenAwaitDelegatedNext
	asyncGenAwaitDelegatedValue
	asyncGenAwaitDelegatedClose
	asyncGenAwaitCloseResult
)

type asyncGeneratorObject struct {
	baseObject
	gen           generator
	state         generatorState
	queue         []*asyncGenRequest
	current       *asyncGenRequest
	awaiting      asyncGenAwaitKind
	delegated     *asyncIteratorRecord
	delegateRes   bool
	delReqKind    asyncGenReqKind
	delDone       bool
	delCloseErr   Value
	unwindThrow   Value
	pendingCloses []*asyncIteratorRecord
	closeIdx      int
	closeFirstErr Value
}

func (o *asyncGeneratorObject) init(vmCall func(*vm, int), nArgs int) {
	o.baseObject.init()
	vm := o.val.runtime.vm
	o.gen.vm = vm
	o.gen.enter()
	vmCall(vm, nArgs)
	_, _, ex := o.gen.step()
	vm.popTryFrame()
	if ex != nil {
		panic(ex)
	}
	o.state = genStateSuspendedStart
	vm.popCtx()
}

func (o *asyncGeneratorObject) enqueue(kind asyncGenReqKind, arg Value) Value {
	r := o.val.runtime
	req := &asyncGenRequest{kind: kind, arg: arg, cap: r.newPromiseCapability(r.getPromise())}
	o.queue = append(o.queue, req)
	o.resumeNext()
	return req.cap.promise
}

func (o *asyncGeneratorObject) finishCurrent() {
	o.current = nil
}

func (o *asyncGeneratorObject) resumeNext() {
	if o.current != nil {
		return
	}
	for len(o.queue) > 0 {
		req := o.queue[0]
		o.queue = o.queue[1:]
		switch o.state {
		case genStateCompleted:
			if req.kind == asyncGenReqNext {
				req.cap.resolve(o.val.runtime.createIterResultObject(_undefined, true))
				continue
			}
			if req.kind == asyncGenReqThrow {
				req.cap.reject(req.arg)
				continue
			}
			o.current = req
			o.awaiting = asyncGenAwaitCompletedReturn
			o.awaitValue(req.arg)
			return
		case genStateSuspendedStart:
			o.current = req
			if req.kind == asyncGenReqReturn {
				o.state = genStateCompleted
				o.awaiting = asyncGenAwaitCompletedReturn
				o.awaitValue(req.arg)
				return
			}
			if req.kind == asyncGenReqThrow {
				o.state = genStateCompleted
				req.cap.reject(req.arg)
				o.finishCurrent()
				continue
			}
			o.state = genStateExecuting
			o.resumeBodyNormal(nil)
			return
		case genStateSuspendedYield, genStateSuspendedYieldRes, genStateSuspendedDelegate, genStateSuspendedDelegateRes:
			o.current = req
			o.processSuspended(req)
			return
		default:
			o.queue = append([]*asyncGenRequest{req}, o.queue...)
			return
		}
	}
}

func (o *asyncGeneratorObject) sentArg(req *asyncGenRequest) Value {
	if o.state == genStateSuspendedYieldRes {
		return req.arg
	}
	return nil
}

func (o *asyncGeneratorObject) processSuspended(req *asyncGenRequest) {
	if o.delegated != nil {
		o.delegationStep(req.kind, req.arg)
		return
	}
	if o.gen.returning != nil {
		switch req.kind {
		case asyncGenReqNext:
			o.resumeBodyNormal(o.sentArg(req))
		case asyncGenReqThrow:
			o.resumeBodyThrow(req.arg)
		case asyncGenReqReturn:
			o.gen.returning = req.arg
			o.unwindThrow = nil
			if o.state == genStateSuspendedYieldRes {
				o.resumeBodyNormal(_undefined)
			} else {
				o.resumeBodyNormal(nil)
			}
		}
		return
	}
	switch req.kind {
	case asyncGenReqNext:
		o.resumeBodyNormal(o.sentArg(req))
	case asyncGenReqThrow:
		o.resumeBodyThrow(req.arg)
	case asyncGenReqReturn:
		o.startReturnUnwind(req.arg)
	}
}

func (o *asyncGeneratorObject) resumeBodyNormal(arg Value) {
	if o.gen.returning != nil {
		o.resumeReturning(false, arg, false)
	} else {
		o.resumeNormal(arg)
	}
}

func (o *asyncGeneratorObject) resumeBodyThrow(arg Value) {
	if o.gen.returning != nil {
		o.resumeReturning(true, arg, false)
	} else {
		o.resumeThrow(arg)
	}
}

func (o *asyncGeneratorObject) resumeNormal(arg Value) {
	o.state = genStateExecuting
	o.gen.enterNext()
	if arg != nil {
		o.gen.vm.push(arg)
	}
	res, resType, ex := o.gen.step()
	vm := o.gen.vm
	vm.popTryFrame()
	vm.popCtx()
	o.handleOutcome(res, resType, ex)
}

func (o *asyncGeneratorObject) resumeThrow(arg Value) {
	o.state = genStateExecuting
	o.gen.enterNext()
	vm := o.gen.vm
	if ex0 := vm.handleThrow(arg); ex0 != nil {
		vm.popTryFrame()
		vm.popCtx()
		o.handleOutcome(nil, resultNormal, ex0)
		return
	}
	res, resType, ex := o.gen.step()
	vm.popTryFrame()
	vm.popCtx()
	o.handleOutcome(res, resType, ex)
}

func (o *asyncGeneratorObject) resumeReturning(isThrow bool, arg Value, enterFinally bool) {
	o.state = genStateExecuting
	o.gen.enterNext()
	vm := o.gen.vm
	if isThrow {
		if ex0 := vm.handleThrow(arg); ex0 != nil {
			o.gen.suspendMid()
			vm.popTryFrame()
			vm.popCtx()
			o.handleOutcome(nil, resultNormal, ex0)
			return
		}
	} else if arg != nil {
		vm.push(arg)
	}
	res, resType, ex := o.stepReturning(enterFinally)
	vm.popTryFrame()
	vm.popCtx()
	o.handleOutcome(res, resType, ex)
}

func (o *asyncGeneratorObject) resumeReturningEnter() {
	o.resumeReturning(false, nil, true)
}

func (o *asyncGeneratorObject) startReturnUnwind(v Value) {
	o.delegated = nil
	o.gen.returning = nilSafe(v)
	o.unwindThrow = nil
	o.resumeReturningEnter()
}

func (o *asyncGeneratorObject) collectPendingCloses(iterLen, refLen int) bool {
	vm := o.gen.vm
	if len(vm.iterStack) <= iterLen {
		if len(vm.refStack) > refLen {
			for i := range vm.refStack[refLen:] {
				vm.refStack[refLen+i] = nil
			}
			vm.refStack = vm.refStack[:refLen]
		}
		return false
	}
	added := false
	tail := vm.iterStack[iterLen:]
	for i := len(tail) - 1; i >= 0; i-- {
		item := tail[i]
		if item.asyncIter != nil {
			o.pendingCloses = append(o.pendingCloses, item.asyncIter)
			added = true
		} else if item.iter != nil {
			o.pendingCloses = append(o.pendingCloses, &asyncIteratorRecord{iterator: item.iter.iterator, next: item.iter.next, sync: true})
			added = true
		}
		tail[i] = iterStackItem{}
	}
	vm.iterStack = vm.iterStack[:iterLen]
	if len(vm.refStack) > refLen {
		for i := range vm.refStack[refLen:] {
			vm.refStack[refLen+i] = nil
		}
		vm.refStack = vm.refStack[:refLen]
	}
	return added
}

func (o *asyncGeneratorObject) asyncEnterNextFinallyFrame() (canContinue, closePending bool) {
	vm := o.gen.vm
	callStackLen := len(vm.callStack)
	for len(vm.tryStack) > 0 {
		tf := &vm.tryStack[len(vm.tryStack)-1]
		if int(tf.callStackLen) != callStackLen {
			break
		}
		if o.collectPendingCloses(int(tf.iterLen), int(tf.refLen)) {
			return false, true
		}
		if tf.finallyPos >= 0 {
			vm.sp = int(tf.sp)
			vm.stash = tf.stash
			vm.privEnv = tf.privEnv
			vm.pc = int(tf.finallyPos)
			tf.catchPos = tryPanicMarker
			tf.finallyPos = -1
			tf.finallyRet = -2
			return true, false
		}
		vm.popTryFrame()
	}
	return false, false
}

func (o *asyncGeneratorObject) finishUnwind() (res Value, resType resultType, ex *Exception) {
	vm := o.gen.vm
	if o.collectPendingCloses(int(o.gen.iterStackLen), int(o.gen.refStackLen)) {
		o.gen.suspendMid()
		return nil, resultAsyncClosePending, nil
	}
	vm.sp = vm.sb - 1
	vm.callStack = vm.callStack[:len(vm.callStack)-1]
	if o.unwindThrow != nil {
		val := o.unwindThrow
		o.unwindThrow = nil
		o.gen.returning = nil
		return nil, resultNormal, &Exception{val: val}
	}
	res = o.gen.returning
	o.gen.returning = nil
	return res, resultNormal, nil
}

func (o *asyncGeneratorObject) stepReturning(first bool) (res Value, resType resultType, ex *Exception) {
	vm := o.gen.vm
	if first {
		can, pending := o.asyncEnterNextFinallyFrame()
		if pending {
			o.gen.suspendMid()
			return nil, resultAsyncClosePending, nil
		}
		if !can {
			return o.finishUnwind()
		}
	}
	for {
		ex = vm.runTryInner()
		if ex != nil {
			if vm.prg != nil || vm.pc != -2 {
				vm.popTryFrame()
			}
			o.gen.suspendMid()
			return nil, resultNormal, ex
		}
		if vm.prg != nil && vm.pc == -2 {
			can, pending := o.asyncEnterNextFinallyFrame()
			if pending {
				o.gen.suspendMid()
				return nil, resultAsyncClosePending, nil
			}
			if can {
				continue
			}
			return o.finishUnwind()
		}
		res = vm.pop()
		if vm.prg == nil {
			o.gen.returning = nil
			o.unwindThrow = nil
			return res, resultNormal, nil
		}
		break
	}
	if ym, ok := res.(*yieldMarker); ok {
		resType = ym.resultType
		o.gen.ctx = execCtx{}
		vm.pc = -vm.pc + 1
		if res != yieldEmpty {
			res = vm.pop()
		} else {
			res = nil
		}
		vm.suspend(&o.gen.ctx, o.gen.tryStackLen, o.gen.iterStackLen, o.gen.refStackLen)
		vm.sp = vm.sb - 1
		vm.callStack = vm.callStack[:len(vm.callStack)-1]
		return res, resType, nil
	}
	return res, resType, ex
}

func (o *asyncGeneratorObject) completeWithError(val Value) {
	o.state = genStateCompleted
	o.delegated = nil
	o.gen.returning = nil
	o.unwindThrow = nil
	o.awaiting = asyncGenAwaitNone
	o.pendingCloses = nil
	o.closeIdx = 0
	o.closeFirstErr = nil
	if o.current != nil {
		o.current.cap.reject(val)
		o.finishCurrent()
	}
	o.resumeNext()
}

func (o *asyncGeneratorObject) handleOutcome(res Value, resType resultType, ex *Exception) {
	if ex != nil {
		if o.gen.returning != nil {
			o.unwindThrow = ex.val
			o.resumeReturningEnter()
			return
		}
		o.completeWithError(ex.val)
		return
	}
	switch resType {
	case resultAsyncClosePending:
		o.processPendingCloses()
	case resultYield:
		o.state = genStateSuspendedYield
		o.awaiting = asyncGenAwaitYield
		o.awaitValue(res)
	case resultYieldRes:
		o.state = genStateSuspendedYieldRes
		o.awaiting = asyncGenAwaitYield
		o.awaitValue(res)
	case resultYieldDelegate, resultYieldDelegateRes:
		o.startDelegation(res, resType)
	case resultAwait:
		o.awaiting = asyncGenAwaitAwait
		o.awaitValue(res)
	case resultNormal:
		if o.unwindThrow != nil {
			o.completeWithError(o.unwindThrow)
			return
		}
		o.awaiting = asyncGenAwaitReturn
		o.awaitValue(res)
	default:
		o.completeWithError(o.val.runtime.NewTypeError("Runtime bug: unexpected result type: %v", resType))
	}
}

func (o *asyncGeneratorObject) awaitValue(v Value) {
	r := o.val.runtime
	promise := r.promiseResolve(r.getPromise(), nilSafe(v))
	promise.self.(*Promise).addReactions(&promiseReaction{
		typ:     promiseReactionFulfill,
		handler: &jobCallback{callback: o.onAwaitFulfilled},
	}, &promiseReaction{
		typ:     promiseReactionReject,
		handler: &jobCallback{callback: o.onAwaitRejected},
	})
}

func (o *asyncGeneratorObject) onAwaitFulfilled(call FunctionCall) Value {
	v := call.Argument(0)
	switch o.awaiting {
	case asyncGenAwaitYield:
		o.awaiting = asyncGenAwaitNone
		req := o.current
		o.finishCurrent()
		if req != nil {
			req.cap.resolve(o.val.runtime.createIterResultObject(v, false))
		}
		o.resumeNext()
	case asyncGenAwaitAwait:
		o.awaiting = asyncGenAwaitNone
		o.resumeBodyNormal(v)
	case asyncGenAwaitReturn:
		o.awaiting = asyncGenAwaitNone
		o.state = genStateCompleted
		o.delegated = nil
		o.gen.returning = nil
		req := o.current
		o.finishCurrent()
		if req != nil {
			req.cap.resolve(o.val.runtime.createIterResultObject(v, true))
		}
		o.resumeNext()
	case asyncGenAwaitCompletedReturn:
		o.awaiting = asyncGenAwaitNone
		req := o.current
		o.finishCurrent()
		if req != nil {
			req.cap.resolve(o.val.runtime.createIterResultObject(v, true))
		}
		o.resumeNext()
	case asyncGenAwaitDelegatedNext:
		o.awaiting = asyncGenAwaitNone
		o.onDelegatedResultFulfilled(v)
	case asyncGenAwaitDelegatedValue:
		o.awaiting = asyncGenAwaitNone
		o.onDelegatedValueFulfilled(v)
	case asyncGenAwaitDelegatedClose:
		o.awaiting = asyncGenAwaitNone
		o.delegated = nil
		o.resumeBodyThrow(o.delCloseErr)
	case asyncGenAwaitCloseResult:
		o.awaiting = asyncGenAwaitNone
		if _, ok := v.(*Object); !ok {
			o.recordCloseError(o.val.runtime.NewTypeError("Iterator result %s is not an object", v.String()))
		}
		o.advanceCloseList()
	}
	return _undefined
}

func (o *asyncGeneratorObject) onAwaitRejected(call FunctionCall) Value {
	reason := call.Argument(0)
	switch o.awaiting {
	case asyncGenAwaitYield, asyncGenAwaitAwait:
		o.awaiting = asyncGenAwaitNone
		o.resumeBodyThrow(reason)
	case asyncGenAwaitReturn:
		o.awaiting = asyncGenAwaitNone
		o.state = genStateCompleted
		o.delegated = nil
		o.gen.returning = nil
		req := o.current
		o.finishCurrent()
		if req != nil {
			req.cap.reject(reason)
		}
		o.resumeNext()
	case asyncGenAwaitCompletedReturn:
		o.awaiting = asyncGenAwaitNone
		req := o.current
		o.finishCurrent()
		if req != nil {
			req.cap.reject(reason)
		}
		o.resumeNext()
	case asyncGenAwaitDelegatedNext, asyncGenAwaitDelegatedValue:
		o.awaiting = asyncGenAwaitNone
		o.delegated = nil
		o.resumeBodyThrow(reason)
	case asyncGenAwaitDelegatedClose:
		o.awaiting = asyncGenAwaitNone
		o.delegated = nil
		o.resumeBodyThrow(o.delCloseErr)
	case asyncGenAwaitCloseResult:
		o.awaiting = asyncGenAwaitNone
		o.recordCloseError(reason)
		o.advanceCloseList()
	}
	return _undefined
}

func (o *asyncGeneratorObject) lookupIterMethod(rec *asyncIteratorRecord, name string) (func(FunctionCall) Value, *Exception) {
	r := o.val.runtime
	var m func(FunctionCall) Value
	ex := r.vm.try(func() {
		m = toMethod(rec.iterator.self.getStr(unistring.String(name), nil))
	})
	return m, ex
}

func (o *asyncGeneratorObject) recordCloseError(val Value) {
	if o.unwindThrow == nil && o.closeFirstErr == nil {
		o.closeFirstErr = val
	}
}

func (o *asyncGeneratorObject) recordSyncClose(rec *asyncIteratorRecord) {
	r := o.val.runtime
	m, ex := o.lookupIterMethod(rec, "return")
	if ex != nil {
		o.recordCloseError(ex.val)
		return
	}
	if m == nil {
		return
	}
	var raw Value
	ex = r.vm.try(func() {
		raw = m(FunctionCall{This: rec.iterator, Arguments: []Value{_undefined}})
	})
	if ex != nil {
		o.recordCloseError(ex.val)
		return
	}
	if _, ok := raw.(*Object); !ok {
		o.recordCloseError(r.NewTypeError("Iterator result %s is not an object", nilSafe(raw).String()))
	}
}

func (o *asyncGeneratorObject) processPendingCloses() {
	o.closeIdx = 0
	o.closeFirstErr = nil
	o.advanceCloseList()
}

func (o *asyncGeneratorObject) advanceCloseList() {
	for o.closeIdx < len(o.pendingCloses) {
		rec := o.pendingCloses[o.closeIdx]
		o.closeIdx++
		if rec.sync {
			o.recordSyncClose(rec)
			continue
		}
		m, ex := o.lookupIterMethod(rec, "return")
		if ex != nil {
			o.recordCloseError(ex.val)
			continue
		}
		if m == nil {
			continue
		}
		r := o.val.runtime
		var raw Value
		ex = r.vm.try(func() {
			raw = m(FunctionCall{This: rec.iterator, Arguments: []Value{_undefined}})
		})
		if ex != nil {
			o.recordCloseError(ex.val)
			continue
		}
		o.awaiting = asyncGenAwaitCloseResult
		o.awaitValue(raw)
		return
	}
	o.pendingCloses = nil
	o.closeIdx = 0
	if o.closeFirstErr != nil && o.unwindThrow == nil {
		o.unwindThrow = o.closeFirstErr
	}
	o.closeFirstErr = nil
	o.resumeReturningEnter()
}

func (o *asyncGeneratorObject) startDelegation(v Value, resType resultType) {
	r := o.val.runtime
	var rec *asyncIteratorRecord
	ex := r.vm.try(func() {
		rec = r.getAsyncIterator(v)
	})
	if ex != nil {
		o.resumeBodyThrow(ex.val)
		return
	}
	o.delegated = rec
	o.delegateRes = resType == resultYieldDelegateRes
	if o.delegateRes {
		o.state = genStateSuspendedDelegateRes
	} else {
		o.state = genStateSuspendedDelegate
	}
	o.delegationStep(asyncGenReqNext, _undefined)
}

func (o *asyncGeneratorObject) resumeBodyAfterDelegation(v Value) {
	res := o.delegateRes
	o.delegated = nil
	if res {
		o.resumeBodyNormal(nilSafe(v))
	} else {
		o.resumeBodyNormal(nil)
	}
}

func (o *asyncGeneratorObject) onDelegationReturnDone(v Value) {
	if o.gen.returning != nil {
		o.gen.returning = nilSafe(v)
		o.resumeBodyAfterDelegation(v)
		return
	}
	o.startReturnUnwind(v)
}

func (o *asyncGeneratorObject) delegationStep(kind asyncGenReqKind, arg Value) {
	o.delReqKind = kind
	o.state = genStateExecuting
	rec := o.delegated
	r := o.val.runtime
	var method func(FunctionCall) Value
	switch kind {
	case asyncGenReqNext:
		method = rec.next
		if method == nil {
			o.delegated = nil
			o.resumeBodyThrow(r.NewTypeError("iterator.next is not a function"))
			return
		}
	case asyncGenReqThrow:
		m, ex := o.lookupIterMethod(rec, "throw")
		if ex != nil {
			o.delegated = nil
			o.resumeBodyThrow(ex.val)
			return
		}
		if m == nil {
			o.closeDelegatedForThrow(r.NewTypeError("The iterator does not provide a 'throw' method"))
			return
		}
		method = m
	case asyncGenReqReturn:
		m, ex := o.lookupIterMethod(rec, "return")
		if ex != nil {
			o.delegated = nil
			o.resumeBodyThrow(ex.val)
			return
		}
		if m == nil {
			o.delegated = nil
			if o.gen.returning != nil {
				o.gen.returning = nilSafe(arg)
				o.resumeBodyAfterDelegation(nil)
			} else {
				o.startReturnUnwind(arg)
			}
			return
		}
		method = m
	}
	var raw Value
	ex := r.vm.try(func() {
		raw = method(FunctionCall{This: rec.iterator, Arguments: []Value{arg}})
	})
	if ex != nil {
		o.delegated = nil
		o.resumeBodyThrow(ex.val)
		return
	}
	if rec.sync {
		done, val, ex2 := o.processDelegatedSyncResult(raw)
		if ex2 != nil {
			o.delegated = nil
			o.resumeBodyThrow(ex2.val)
			return
		}
		o.delDone = done
		o.awaiting = asyncGenAwaitDelegatedValue
		o.awaitValue(val)
		return
	}
	o.awaiting = asyncGenAwaitDelegatedNext
	o.awaitValue(raw)
}

func (o *asyncGeneratorObject) processDelegatedSyncResult(raw Value) (done bool, val Value, ex *Exception) {
	r := o.val.runtime
	ex = r.vm.try(func() {
		obj, ok := raw.(*Object)
		if !ok {
			panic(r.NewTypeError("Iterator result %s is not an object", nilSafe(raw).String()))
		}
		done = iteratorComplete(obj)
		val = iteratorValue(obj)
	})
	return
}

func (o *asyncGeneratorObject) onDelegatedResultFulfilled(v Value) {
	r := o.val.runtime
	var done bool
	var val Value
	ex := r.vm.try(func() {
		obj, ok := v.(*Object)
		if !ok {
			panic(r.NewTypeError("Iterator result %s is not an object", nilSafe(v).String()))
		}
		done = iteratorComplete(obj)
		val = iteratorValue(obj)
	})
	if ex != nil {
		o.delegated = nil
		o.resumeBodyThrow(ex.val)
		return
	}
	if done {
		o.delegated = nil
		if o.delReqKind == asyncGenReqReturn {
			o.onDelegationReturnDone(val)
		} else {
			o.resumeBodyAfterDelegation(val)
		}
		return
	}
	if o.delegateRes {
		o.state = genStateSuspendedDelegateRes
	} else {
		o.state = genStateSuspendedDelegate
	}
	req := o.current
	o.finishCurrent()
	if req != nil {
		req.cap.resolve(r.createIterResultObject(val, false))
	}
	o.resumeNext()
}

func (o *asyncGeneratorObject) onDelegatedValueFulfilled(v Value) {
	if o.delDone {
		o.delegated = nil
		if o.delReqKind == asyncGenReqReturn {
			o.onDelegationReturnDone(v)
		} else {
			o.resumeBodyAfterDelegation(v)
		}
		return
	}
	if o.delegateRes {
		o.state = genStateSuspendedDelegateRes
	} else {
		o.state = genStateSuspendedDelegate
	}
	req := o.current
	o.finishCurrent()
	if req != nil {
		req.cap.resolve(o.val.runtime.createIterResultObject(v, false))
	}
	o.resumeNext()
}

func (o *asyncGeneratorObject) closeDelegatedForThrow(errVal Value) {
	rec := o.delegated
	r := o.val.runtime
	m, ex := o.lookupIterMethod(rec, "return")
	if ex != nil || m == nil {
		o.delegated = nil
		o.resumeBodyThrow(errVal)
		return
	}
	var raw Value
	ex = r.vm.try(func() {
		raw = m(FunctionCall{This: rec.iterator, Arguments: []Value{_undefined}})
	})
	if ex != nil || rec.sync {
		o.delegated = nil
		o.resumeBodyThrow(errVal)
		return
	}
	o.delCloseErr = errVal
	o.awaiting = asyncGenAwaitDelegatedClose
	o.awaitValue(raw)
}

func (f *baseJsFuncObject) asyncGeneratorCall(vmCall func(*vm, int), nArgs int) Value {
	o := &Object{runtime: f.val.runtime}
	genObj := &asyncGeneratorObject{
		baseObject: baseObject{
			class:      classObject,
			val:        o,
			extensible: true,
		},
	}
	o.self = genObj
	genObj.init(vmCall, nArgs)
	genObj.prototype = o.runtime.getPrototypeFromCtor(f.val, nil, o.runtime.getAsyncGeneratorPrototype())
	return o
}

func (f *baseJsFuncObject) asyncGeneratorVmCall(vmCall func(*vm, int), nArgs int) {
	vm := f.val.runtime.vm
	vm.push(f.asyncGeneratorCall(vmCall, nArgs))
	vm.pc++
}
