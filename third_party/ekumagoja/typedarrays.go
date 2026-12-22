package goja

import (
	"fmt"
	"reflect"

	"github.com/hajimehoshi/ekuma"
)

// ArrayBuffer represents an ECMAScript ArrayBuffer or SharedArrayBuffer.
type ArrayBuffer struct {
	runtime       *Runtime
	obj           *Object
	shared        bool
	resizable     bool
	maxByteLength int
}

var arrayBufferType = reflect.TypeOf(ArrayBuffer{})

// Bytes returns a slice containing the current bytes of the ArrayBuffer.
func (a ArrayBuffer) Bytes() []byte {
	if a.runtime == nil || a.obj == nil {
		return nil
	}
	if a.Detached() {
		return nil
	}
	ctx := a.runtime.activeCtx()
	lv, err := a.obj.ev.Get(ctx, "byteLength")
	if err != nil {
		return nil
	}
	n := lv.Int()
	if n <= 0 {
		return []byte{}
	}
	u8, err := a.runtime.helpers.u8View.Invoke(ctx, a.obj.ev)
	if err != nil {
		return nil
	}
	dst := make([]byte, n)
	ekuma.CopyBytesToGo(dst, u8)
	return dst
}

func (a ArrayBuffer) Resizable() bool {
	if a.runtime == nil || a.obj == nil {
		return a.resizable
	}
	ctx := a.runtime.activeCtx()
	if a.Shared() {
		if v, err := a.obj.ev.Get(ctx, "growable"); err == nil && !v.IsUndefined() {
			return v.Truthy()
		}
	} else {
		if v, err := a.obj.ev.Get(ctx, "resizable"); err == nil && !v.IsUndefined() {
			return v.Truthy()
		}
	}
	return a.resizable
}

func (a ArrayBuffer) Shared() bool {
	if a.runtime == nil || a.obj == nil {
		return a.shared
	}
	if a.shared {
		return true
	}
	v, err := a.runtime.helpers.isSAB.Invoke(a.runtime.activeCtx(), a.obj.ev)
	return err == nil && v.Truthy()
}

func (a ArrayBuffer) MaxByteLength() int {
	if a.runtime == nil || a.obj == nil {
		return a.maxByteLength
	}
	ctx := a.runtime.activeCtx()
	if v, err := a.obj.ev.Get(ctx, "maxByteLength"); err == nil && !v.IsUndefined() {
		return v.Int()
	}
	if a.maxByteLength > 0 {
		return a.maxByteLength
	}
	if v, err := a.obj.ev.Get(ctx, "byteLength"); err == nil && !v.IsUndefined() {
		return v.Int()
	}
	return 0
}

func (a ArrayBuffer) Detach() bool {
	if a.runtime == nil || a.obj == nil || a.Shared() {
		return false
	}
	if a.Detached() {
		return true
	}
	a.runtime.vm.DetachArrayBuffer(a.obj.ev)
	return true
}

func (a ArrayBuffer) Detached() bool {
	if a.runtime == nil || a.obj == nil {
		return true
	}
	if a.Shared() {
		return false
	}
	v, err := a.obj.ev.Get(a.runtime.activeCtx(), "detached")
	return err == nil && v.Truthy()
}

// ArrayBufferViewInfo describes metadata for an ArrayBuffer view (TypedArray or DataView).
type ArrayBufferViewInfo struct {
	Buffer         *Object
	InterfaceName  string
	ByteOffset     int
	ByteLength     int
	ElementSize    int
	LengthTracking bool
	OutOfBounds    bool
	DataView       bool
}

func (r *Runtime) NewArrayBuffer(b []byte) ArrayBuffer {
	ev := r.vm.NewArrayBuffer(b)
	obj := r.wrapObject(ev)
	return ArrayBuffer{
		runtime:       r,
		obj:           obj,
		maxByteLength: len(b),
	}
}

func (r *Runtime) NewResizableArrayBuffer(data []byte, maxByteLength int) ArrayBuffer {
	if maxByteLength < len(data) {
		panic(r.NewTypeError(fmt.Sprintf("Invalid maxByteLength: %d", maxByteLength)))
	}
	ctx := r.activeCtx()
	ev, err := r.helpers.newAB.Invoke(ctx, len(data), maxByteLength)
	if err != nil {
		panic(r.convertEkumaError(err))
	}
	if len(data) > 0 {
		if u8, err := r.helpers.u8View.Invoke(ctx, ev); err == nil {
			ekuma.CopyBytesToJS(u8, data)
		}
	}
	obj := r.wrapObject(ev)
	return ArrayBuffer{
		runtime:       r,
		obj:           obj,
		resizable:     true,
		maxByteLength: maxByteLength,
	}
}

func (r *Runtime) NewSharedArrayBuffer(data []byte) ArrayBuffer {
	ctx := r.activeCtx()
	ev, err := r.helpers.newSAB.Invoke(ctx, len(data), -1)
	if err != nil {
		panic(r.convertEkumaError(err))
	}
	if len(data) > 0 {
		if u8, err := r.helpers.u8View.Invoke(ctx, ev); err == nil {
			ekuma.CopyBytesToJS(u8, data)
		}
	}
	obj := r.wrapObject(ev)
	return ArrayBuffer{
		runtime:       r,
		obj:           obj,
		shared:        true,
		maxByteLength: len(data),
	}
}

func (r *Runtime) NewGrowableSharedArrayBuffer(data []byte, maxByteLength int) ArrayBuffer {
	if maxByteLength < len(data) {
		panic(r.NewTypeError(fmt.Sprintf("Invalid maxByteLength: %d", maxByteLength)))
	}
	ctx := r.activeCtx()
	ev, err := r.helpers.newSAB.Invoke(ctx, len(data), maxByteLength)
	if err != nil {
		panic(r.convertEkumaError(err))
	}
	if len(data) > 0 {
		if u8, err := r.helpers.u8View.Invoke(ctx, ev); err == nil {
			ekuma.CopyBytesToJS(u8, data)
		}
	}
	obj := r.wrapObject(ev)
	return ArrayBuffer{
		runtime:       r,
		obj:           obj,
		shared:        true,
		resizable:     true,
		maxByteLength: maxByteLength,
	}
}

func (r *Runtime) asArrayBuffer(obj *Object) (ArrayBuffer, bool) {
	if obj == nil || r == nil {
		return ArrayBuffer{}, false
	}
	ctx := r.activeCtx()
	isAB, err := r.helpers.isAB.Invoke(ctx, obj.ev)
	if err == nil && isAB.Truthy() {
		return ArrayBuffer{runtime: r, obj: obj}, true
	}
	isSAB, err := r.helpers.isSAB.Invoke(ctx, obj.ev)
	if err == nil && isSAB.Truthy() {
		return ArrayBuffer{runtime: r, obj: obj, shared: true}, true
	}
	return ArrayBuffer{}, false
}

func (r *Runtime) ArrayBufferViewInfo(obj *Object) (info ArrayBufferViewInfo, ok bool) {
	if obj == nil || obj.runtime != r {
		return info, false
	}
	ctx := r.activeCtx()
	res, err := r.helpers.abViewInfo.Invoke(ctx, obj.ev)
	if err != nil || res.IsNull() || res.IsUndefined() {
		return info, false
	}
	bufEv, _ := res.Get(ctx, "buffer")
	nameEv, _ := res.Get(ctx, "name")
	offEv, _ := res.Get(ctx, "byteOffset")
	lenEv, _ := res.Get(ctx, "byteLength")
	elemEv, _ := res.Get(ctx, "elementSize")
	dvEv, _ := res.Get(ctx, "isDataView")
	oobEv, _ := res.Get(ctx, "outOfBounds")
	lt, oob, metaOK := obj.ev.ArrayBufferViewMeta()
	if !metaOK {
		oob = oobEv.Truthy()
	}
	info = ArrayBufferViewInfo{
		Buffer:         r.wrapObject(bufEv),
		InterfaceName:  nameEv.String(),
		ByteOffset:     offEv.Int(),
		ByteLength:     lenEv.Int(),
		ElementSize:    elemEv.Int(),
		LengthTracking: lt,
		DataView:       dvEv.Truthy(),
		OutOfBounds:    oob,
	}
	return info, true
}
