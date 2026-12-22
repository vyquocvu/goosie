// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

// closureObject is a function object together with its function state.
type closureObject struct {
	PropertyObject
	state Function
}

// closureObjectWith is a closureObject together with the storage of its upvalues and of the
// upvalues that hold copies of variables.
type closureObjectWith[U, C any] struct {
	closureObject

	// copies comes first so that an empty C adds no padding at the end.
	copies C
	upvals U
}

// NewClosure returns a function object with the function state of a new closure of p, whose
// upvalues are nil, and the storage for its copied upvalues.
func NewClosure(p *FuncProto) (*Object, []Upvalue) {
	if len(p.Upvals) == 0 && !p.IsMethod && !p.isClassConstructor {
		if p.plainFunction == nil {
			p.plainFunction = &Function{
				code:        p,
				constructor: p.isConstructor,
				shared:      true,
			}
		}
		return (&PropertyObject{
			kind:  kindFunction,
			class: ClassFunction,
			flags: objExotic,
			fn:    p.plainFunction,
		}).init(), nil
	}
	o, copies := newClosureObject(len(p.Upvals), p.ncopied)
	o.kind = kindFunction
	o.class = ClassFunction
	o.flags = objExotic
	o.fn.code = p
	o.fn.constructor = p.isConstructor
	o.fn.classConstructor = p.isClassConstructor
	o.fn.derived = p.isDerived
	return o, copies
}

// ObjectOwnFunction gives o its own function state before an instance-specific change.
func ObjectOwnFunction(o *Object) *Function {
	if o.fn.shared {
		f := *o.fn
		f.shared = false
		o.fn = &f
	}
	return o.fn
}

// newClosureObject returns a zero object whose function state has n nil upvalues, and
// storage for the ncopied of them that hold copies of variables. Small closures are a single
// allocation.
func newClosureObject(n, ncopied int) (*Object, []Upvalue) {
	var c *closureObject
	var upvals []*Upvalue
	var copies []Upvalue
	switch n<<2 | ncopied {
	case 0:
		c = &closureObject{}
	case 1 << 2:
		w := &closureObjectWith[[1]*Upvalue, struct{}]{}
		c, upvals = &w.closureObject, w.upvals[:]
	case 1<<2 | 1:
		w := &closureObjectWith[[1]*Upvalue, [1]Upvalue]{}
		c, upvals, copies = &w.closureObject, w.upvals[:], w.copies[:]
	case 2 << 2:
		w := &closureObjectWith[[2]*Upvalue, struct{}]{}
		c, upvals = &w.closureObject, w.upvals[:]
	case 2<<2 | 1:
		w := &closureObjectWith[[2]*Upvalue, [1]Upvalue]{}
		c, upvals, copies = &w.closureObject, w.upvals[:], w.copies[:]
	case 2<<2 | 2:
		w := &closureObjectWith[[2]*Upvalue, [2]Upvalue]{}
		c, upvals, copies = &w.closureObject, w.upvals[:], w.copies[:]
	case 3 << 2:
		w := &closureObjectWith[[3]*Upvalue, struct{}]{}
		c, upvals = &w.closureObject, w.upvals[:]
	case 3<<2 | 1:
		w := &closureObjectWith[[3]*Upvalue, [1]Upvalue]{}
		c, upvals, copies = &w.closureObject, w.upvals[:], w.copies[:]
	case 3<<2 | 2:
		w := &closureObjectWith[[3]*Upvalue, [2]Upvalue]{}
		c, upvals, copies = &w.closureObject, w.upvals[:], w.copies[:]
	case 3<<2 | 3:
		w := &closureObjectWith[[3]*Upvalue, [3]Upvalue]{}
		c, upvals, copies = &w.closureObject, w.upvals[:], w.copies[:]
	default:
		c, upvals, copies = newLargeClosureObject(n, ncopied)
	}
	c.state.upvals = upvals
	c.fn = &c.state
	return c.init(), copies
}

// newLargeClosureObject is newClosureObject for more than three upvalues.
func newLargeClosureObject(n, ncopied int) (*closureObject, []*Upvalue, []Upvalue) {
	// Up to 32 upvalues and up to 8 copies share the allocation of the closure. The capacities
	// fill an allocation size class up to 512 bytes. A larger block also carries a malloc header,
	// so it leaves part of its size class unused.
	switch {
	case n > 32:
		var copies []Upvalue
		if ncopied > 0 {
			copies = make([]Upvalue, ncopied)
		}
		return &closureObject{}, make([]*Upvalue, n), copies
	case ncopied > 8:
		c, upvals, _ := newLargeClosureObject(n, 0)
		return c, upvals, make([]Upvalue, ncopied)
	case ncopied == 0:
		switch {
		case n <= 6:
			w := &closureObjectWith[[6]*Upvalue, struct{}]{}
			return &w.closureObject, w.upvals[:n:n], nil
		case n <= 8:
			w := &closureObjectWith[[8]*Upvalue, struct{}]{}
			return &w.closureObject, w.upvals[:n:n], nil
		case n <= 12:
			w := &closureObjectWith[[12]*Upvalue, struct{}]{}
			return &w.closureObject, w.upvals[:n:n], nil
		case n <= 16:
			w := &closureObjectWith[[16]*Upvalue, struct{}]{}
			return &w.closureObject, w.upvals[:n:n], nil
		case n <= 24:
			w := &closureObjectWith[[24]*Upvalue, struct{}]{}
			return &w.closureObject, w.upvals[:n:n], nil
		default:
			w := &closureObjectWith[[32]*Upvalue, struct{}]{}
			return &w.closureObject, w.upvals[:n:n], nil
		}
	case n <= 4:
		switch {
		case ncopied <= 1:
			w := &closureObjectWith[[4]*Upvalue, [1]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		case ncopied <= 2:
			w := &closureObjectWith[[4]*Upvalue, [2]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		default:
			w := &closureObjectWith[[4]*Upvalue, [4]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		}
	case n <= 8:
		switch {
		case ncopied <= 1:
			w := &closureObjectWith[[8]*Upvalue, [1]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		case ncopied <= 2:
			w := &closureObjectWith[[8]*Upvalue, [2]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		case ncopied <= 4:
			w := &closureObjectWith[[8]*Upvalue, [4]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		default:
			w := &closureObjectWith[[8]*Upvalue, [8]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		}
	case n <= 16:
		switch {
		case ncopied <= 1:
			w := &closureObjectWith[[16]*Upvalue, [1]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		case ncopied <= 2:
			w := &closureObjectWith[[16]*Upvalue, [2]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		case ncopied <= 4:
			w := &closureObjectWith[[16]*Upvalue, [4]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		default:
			w := &closureObjectWith[[16]*Upvalue, [8]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		}
	default:
		switch {
		case ncopied <= 1:
			w := &closureObjectWith[[32]*Upvalue, [1]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		case ncopied <= 2:
			w := &closureObjectWith[[32]*Upvalue, [2]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		case ncopied <= 4:
			w := &closureObjectWith[[32]*Upvalue, [4]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		default:
			w := &closureObjectWith[[32]*Upvalue, [8]Upvalue]{}
			return &w.closureObject, w.upvals[:n:n], w.copies[:ncopied:ncopied]
		}
	}
}

// NewScriptFunction returns a function object for a script, eval, or module body.
func NewScriptFunction(s *Shape, code *FuncProto, upvals []*Upvalue, scopes *[]*Object) *Object {
	return newFunctionObject(s, &Function{
		code:   code,
		upvals: upvals,
		scopes: scopes,
	})
}

// NewModuleClosure returns a closure of p with shape s and the given upvalues.
func NewModuleClosure(s *Shape, p *FuncProto, upvals []*Upvalue) *Object {
	return newFunctionObject(s, &Function{
		code:             p,
		upvals:           upvals,
		constructor:      p.isConstructor,
		classConstructor: p.isClassConstructor,
		derived:          p.isDerived,
	})
}

// boundObject is a bound function object together with its state and the storage of its
// length and name properties, so that creating one is a single allocation.
type boundObject struct {
	PropertyObject
	state Function
	bound boundFunc
	props [2]Value
}

// NewBoundFunction returns a bound function object with shape s, copying args.
func NewBoundFunction(s *Shape, target *Object, this Value, args []Value) *Object {
	b := &boundObject{
		bound: boundFunc{
			target: target,
			this:   this,
			args:   appendSlice(&s.space.Poller, nil, args),
		},
	}
	b.state = Function{
		bound:        &b.bound,
		materialized: true,
		// The state of a bound target already says whether its own target is a constructor.
		constructor: target.fn.constructor,
	}
	return b.initMaterializedFunction(s, &b.state, b.props[:])
}

// newFunctionObject returns a new function object with the shape s and the function state fn,
// whose initial properties are implicit (see [RealmFunctionShapeFor]).
func newFunctionObject(s *Shape, fn *Function) *Object {
	return (&PropertyObject{
		kind:  kindFunction,
		class: ClassFunction,
		flags: objExotic,
		shape: s,
		fn:    fn,
	}).init()
}

// initFunction makes o, which must be zero, what [newFunctionObject] returns, with the internal
// state state.
func (o *PropertyObject) initFunction(s *Shape, fn *Function, state any) *Object {
	o.kind = kindFunction
	o.class = ClassFunction
	o.flags = objExotic
	o.shape = s
	o.fn = fn
	o.ext = state
	return o.init()
}

// initMaterializedFunction makes o, which must be zero, a function object with the shape s and the
// function state fn, none of whose properties are implicit. room, which is in the allocation of o,
// is the storage of its properties.
func (o *PropertyObject) initMaterializedFunction(s *Shape, fn *Function, room []Value) *Object {
	o.kind = kindFunction
	o.class = ClassFunction
	o.shape = s
	o.fn = fn
	o.initSlots(room[:0])
	o.pinned = pinnedSlots
	return o.init()
}

// ObjectMakeHTMLDDA gives the function object o the internal slot [[IsHTMLDDA]].
func ObjectMakeHTMLDDA(o *Object) {
	o.kind = kindHTMLDDA
}

// RealmMaterialize creates the properties that a function has from the start but that are only
// stored once something looks at them.
func RealmMaterialize(r *RealmPart, o *Object) {
	if o.fn.materialized {
		return
	}
	if o.shape.realm != nil {
		r = o.shape.realm
	}
	f := ObjectOwnFunction(o)
	f.materialized = true
	o.flags &^= objExotic
	if o.shape == r.shapes.function {
		o.shape = r.shapes.materializedFunction
	} else {
		r.rebuildShape(o, o.shape.proto, OrdinaryRoot)
	}
	if c := f.code; c != nil {
		SpaceAdd(r.Space, o, r.Key(KeyLength), Number(float64(c.length)), FlagConfigurable)
		SpaceAdd(r.Space, o, r.Key(KeyName), r.SharedString(c.name), FlagConfigurable)
		if c.legacyCallerArguments {
			// Accessors, as the values change while the properties are neither writable nor
			// configurable.
			SpaceAdd(r.Space, o, r.Key(keyArguments), NewAccessor(c.realm.intrinsics[IntrinsicFunctionArgumentsGetter], nil), FlagAccessor)
			SpaceAdd(r.Space, o, r.Key(keyCaller), NewAccessor(c.realm.intrinsics[IntrinsicFunctionCallerGetter], nil), FlagAccessor)
		}
		switch {
		case c.isGenerator:
			proto := c.realm.intrinsics[IntrinsicGeneratorPrototype]
			if c.isAsync {
				proto = c.realm.intrinsics[IntrinsicAsyncGeneratorPrototype]
			}
			p := NewObject(SpaceShapeForRealm(r.Space, proto, c.realm))
			SpaceAdd(r.Space, o, r.Key(KeyPrototype), Value{o: p}, FlagWritable)
		case f.constructor:
			proto := c.realm.intrinsics[IntrinsicObjectPrototype]
			p := NewObject(SpaceShapeForRealm(r.Space, proto, c.realm))
			SpaceAdd(r.Space, p, r.Key(KeyConstructor), Value{o: o}, FlagsHidden)
			flags := FlagWritable
			if f.classConstructor {
				flags = 0
			}
			SpaceAdd(r.Space, o, r.Key(KeyPrototype), Value{o: p}, flags)
		}
		return
	}
	var length int32
	if f.info != nil {
		length = f.info.length
	}
	SpaceAdd(r.Space, o, r.Key(KeyLength), Number(float64(length)), FlagConfigurable)
	SpaceAdd(r.Space, o, r.Key(KeyName), r.SharedString(f.NativeName()), FlagConfigurable)
}

// SpaceIsLazyKey reports whether key names a property that [RealmMaterialize] creates.
func SpaceIsLazyKey(sp *Space, key *Object) bool {
	return key == sp.Key(KeyPrototype) || key == sp.Key(KeyName) || key == sp.Key(KeyLength) || key == sp.Key(keyCaller) || key == sp.Key(keyArguments)
}

// ObjectNeedsFunctionIntrinsics reports whether [RealmMaterialize] needs %Function% intrinsics
// that are not initialized yet.
func ObjectNeedsFunctionIntrinsics(o *Object) bool {
	if o.fn == nil || o.fn.materialized || o.fn.code == nil {
		return false
	}
	c := o.fn.code
	return c.legacyCallerArguments && c.realm.intrinsics[IntrinsicFunctionArgumentsGetter] == nil
}

// RealmOwnFunctionPrototypeSlot returns the own prototype slot of an ordinary function, or nil.
func RealmOwnFunctionPrototypeSlot(r *RealmPart, ctor *Object, site *PropCache) *Value {
	if ctor.class != ClassFunction {
		return nil
	}
	if ctor.flags&objExotic != 0 {
		if ObjectIsLazyPrototype(ctor) || ObjectNeedsFunctionIntrinsics(ctor) {
			return nil
		}
		RealmMaterialize(r, ctor)
	}
	p, ok := ctor.shape.Lookup(r.Key(KeyPrototype))
	if !ok {
		return nil
	}
	slot := ctor.slotAt(int(p.slot))
	if site != nil && ctor.flags&objExotic == 0 && slot.IsObject() && RealmCanCacheShape(r, ctor.shape) {
		// Caching the constructor's own prototype slot also relies on @@hasInstance staying inherited.
		site.Keep(ctor.shape)
		site.setInheritedOwn(ctor.shape, p.slot, r.protoEpoch)
	}
	return slot
}

// ObjectStartMaterialized makes the function o, which has no properties, one with the shape s and no
// implicit properties, and returns its state.
func ObjectStartMaterialized(o *Object, s *Shape) *Function {
	fn := ObjectOwnFunction(o)
	fn.materialized = true
	o.flags &^= objExotic
	o.shape = s
	return fn
}
