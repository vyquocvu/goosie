package goja

import (
	"strconv"

	"github.com/hajimehoshi/ekuma"
)

// DynamicObject allows Go types to intercept property operations dynamically.
type DynamicObject interface {
	Get(key string) Value
	Set(key string, val Value) bool
	Has(key string) bool
	Delete(key string) bool
	Keys() []string
}

// Proxy is a Go wrapper around an ECMAScript Proxy.
type Proxy struct {
	runtime *Runtime
	obj     *Object
	target  *Object
	handler *Object
	revoke  ekuma.Value
}

func (p Proxy) Revoke() {
	if p.runtime == nil || p.revoke.Type() != ekuma.TypeFunction {
		return
	}
	_, _ = p.revoke.Invoke(p.runtime.activeCtx())
}

func (p Proxy) Target() *Object {
	return p.target
}

func (p Proxy) Handler() *Object {
	return p.handler
}

// ProxyTrapConfig configures Go-side Proxy traps.
type ProxyTrapConfig struct {
	GetPrototypeOf              func(target *Object) (prototype *Object)
	SetPrototypeOf              func(target *Object, prototype *Object) (success bool)
	IsExtensible                func(target *Object) (success bool)
	PreventExtensions           func(target *Object) (success bool)
	GetOwnPropertyDescriptor    func(target *Object, prop string) (propertyDescriptor PropertyDescriptor)
	GetOwnPropertyDescriptorIdx func(target *Object, prop int) (propertyDescriptor PropertyDescriptor)
	GetOwnPropertyDescriptorSym func(target *Object, prop *Symbol) (propertyDescriptor PropertyDescriptor)
	DefineProperty              func(target *Object, key string, propertyDescriptor PropertyDescriptor) (success bool)
	DefinePropertyIdx           func(target *Object, key int, propertyDescriptor PropertyDescriptor) (success bool)
	DefinePropertySym           func(target *Object, key *Symbol, propertyDescriptor PropertyDescriptor) (success bool)
	Has                         func(target *Object, property string) (available bool)
	HasIdx                      func(target *Object, property int) (available bool)
	HasSym                      func(target *Object, property *Symbol) (available bool)
	Get                         func(target *Object, property string, receiver Value) (value Value)
	GetIdx                      func(target *Object, property int, receiver Value) (value Value)
	GetSym                      func(target *Object, property *Symbol, receiver Value) (value Value)
	Set                         func(target *Object, property string, value Value, receiver Value) (success bool)
	SetIdx                      func(target *Object, property int, value Value, receiver Value) (success bool)
	SetSym                      func(target *Object, property *Symbol, value Value, receiver Value) (success bool)
	DeleteProperty              func(target *Object, property string) (success bool)
	DeletePropertyIdx           func(target *Object, property int) (success bool)
	DeletePropertySym           func(target *Object, property *Symbol) (success bool)
	OwnKeys                     func(target *Object) (object *Object)
	Apply                       func(target *Object, this Value, argumentsList []Value) (value Value)
	Construct                   func(target *Object, argumentsList []Value, newTarget *Object) (value *Object)
}

func parseArrayIndex(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	if len(s) > 1 && s[0] == '0' {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func (r *Runtime) descriptorToEkuma(d PropertyDescriptor) ekuma.Value {
	if d.Empty() {
		return ekuma.Undefined()
	}
	ctx := r.activeCtx()
	obj := r.newRawObject()
	if d.IsAccessor() {
		if d.Getter != nil {
			_ = obj.Set(ctx, "get", r.toEkuma(d.Getter))
		}
		if d.Setter != nil {
			_ = obj.Set(ctx, "set", r.toEkuma(d.Setter))
		}
	} else {
		if d.Value != nil {
			_ = obj.Set(ctx, "value", r.toEkuma(d.Value))
		}
		if d.Writable != FLAG_NOT_SET {
			_ = obj.Set(ctx, "writable", d.Writable == FLAG_TRUE)
		}
	}
	if d.Configurable != FLAG_NOT_SET {
		_ = obj.Set(ctx, "configurable", d.Configurable == FLAG_TRUE)
	}
	if d.Enumerable != FLAG_NOT_SET {
		_ = obj.Set(ctx, "enumerable", d.Enumerable == FLAG_TRUE)
	}
	return obj
}

func (r *Runtime) ekumaToDescriptor(ev ekuma.Value) PropertyDescriptor {
	var d PropertyDescriptor
	if ev.IsUndefined() || ev.IsNull() {
		return d
	}
	ctx := r.activeCtx()
	if r.hasProp(ev, "value") {
		if v, err := ev.Get(ctx, "value"); err == nil {
			d.Value = r.fromEkuma(v)
		}
	}
	if r.hasProp(ev, "writable") {
		if v, err := ev.Get(ctx, "writable"); err == nil {
			d.Writable = ToFlag(v.Truthy())
		}
	}
	if r.hasProp(ev, "configurable") {
		if v, err := ev.Get(ctx, "configurable"); err == nil {
			d.Configurable = ToFlag(v.Truthy())
		}
	}
	if r.hasProp(ev, "enumerable") {
		if v, err := ev.Get(ctx, "enumerable"); err == nil {
			d.Enumerable = ToFlag(v.Truthy())
		}
	}
	if r.hasProp(ev, "get") {
		if v, err := ev.Get(ctx, "get"); err == nil && !v.IsUndefined() {
			d.Getter = r.fromEkuma(v)
		}
	}
	if r.hasProp(ev, "set") {
		if v, err := ev.Get(ctx, "set"); err == nil && !v.IsUndefined() {
			d.Setter = r.fromEkuma(v)
		}
	}
	return d
}

// NewProxy creates an ECMAScript Proxy with Go trap handlers.
func (r *Runtime) NewProxy(target *Object, traps *ProxyTrapConfig) Proxy {
	ctx := r.activeCtx()
	handlerEv := r.newRawObject()
	if traps != nil {
		if traps.GetPrototypeOf != nil {
			fn := traps.GetPrototypeOf
			_ = handlerEv.Set(ctx, "getPrototypeOf", r.wrapRawCallback("getPrototypeOf", func(args []ekuma.Value) (any, error) {
				tObj := r.wrapObject(args[0])
				p := fn(tObj)
				if p == nil {
					return ekuma.Null(), nil
				}
				return r.toEkuma(p), nil
			}))
		}
		if traps.SetPrototypeOf != nil {
			fn := traps.SetPrototypeOf
			_ = handlerEv.Set(ctx, "setPrototypeOf", r.wrapRawCallback("setPrototypeOf", func(args []ekuma.Value) (any, error) {
				tObj := r.wrapObject(args[0])
				var pObj *Object
				if len(args) > 1 && !args[1].IsNull() && !args[1].IsUndefined() {
					pObj = r.wrapObject(args[1])
				}
				return fn(tObj, pObj), nil
			}))
		}
		if traps.IsExtensible != nil {
			fn := traps.IsExtensible
			_ = handlerEv.Set(ctx, "isExtensible", r.wrapRawCallback("isExtensible", func(args []ekuma.Value) (any, error) {
				return fn(r.wrapObject(args[0])), nil
			}))
		}
		if traps.PreventExtensions != nil {
			fn := traps.PreventExtensions
			_ = handlerEv.Set(ctx, "preventExtensions", r.wrapRawCallback("preventExtensions", func(args []ekuma.Value) (any, error) {
				return fn(r.wrapObject(args[0])), nil
			}))
		}
		if traps.GetOwnPropertyDescriptor != nil || traps.GetOwnPropertyDescriptorIdx != nil || traps.GetOwnPropertyDescriptorSym != nil {
			_ = handlerEv.Set(ctx, "getOwnPropertyDescriptor", r.wrapRawCallback("getOwnPropertyDescriptor", func(args []ekuma.Value) (any, error) {
				tObj := r.wrapObject(args[0])
				key := args[1]
				if key.Type() == ekuma.TypeSymbol {
					if traps.GetOwnPropertyDescriptorSym != nil {
						return r.descriptorToEkuma(traps.GetOwnPropertyDescriptorSym(tObj, r.wrapSymbol(key))), nil
					}
					return r.reflectCall("getOwnPropertyDescriptor", args[0], key)
				}
				prop := key.String()
				if traps.GetOwnPropertyDescriptorIdx != nil {
					if idx, ok := parseArrayIndex(prop); ok {
						return r.descriptorToEkuma(traps.GetOwnPropertyDescriptorIdx(tObj, idx)), nil
					}
				}
				if traps.GetOwnPropertyDescriptor != nil {
					return r.descriptorToEkuma(traps.GetOwnPropertyDescriptor(tObj, prop)), nil
				}
				return r.reflectCall("getOwnPropertyDescriptor", args[0], key)
			}))
		}
		if traps.DefineProperty != nil || traps.DefinePropertyIdx != nil || traps.DefinePropertySym != nil {
			_ = handlerEv.Set(ctx, "defineProperty", r.wrapRawCallback("defineProperty", func(args []ekuma.Value) (any, error) {
				tObj := r.wrapObject(args[0])
				key := args[1]
				desc := r.ekumaToDescriptor(args[2])
				if key.Type() == ekuma.TypeSymbol {
					if traps.DefinePropertySym != nil {
						return traps.DefinePropertySym(tObj, r.wrapSymbol(key), desc), nil
					}
					return r.reflectCall("defineProperty", args[0], key, args[2])
				}
				prop := key.String()
				if traps.DefinePropertyIdx != nil {
					if idx, ok := parseArrayIndex(prop); ok {
						return traps.DefinePropertyIdx(tObj, idx, desc), nil
					}
				}
				if traps.DefineProperty != nil {
					return traps.DefineProperty(tObj, prop, desc), nil
				}
				return r.reflectCall("defineProperty", args[0], key, args[2])
			}))
		}
		if traps.Has != nil || traps.HasIdx != nil || traps.HasSym != nil {
			_ = handlerEv.Set(ctx, "has", r.wrapRawCallback("has", func(args []ekuma.Value) (any, error) {
				tObj := r.wrapObject(args[0])
				key := args[1]
				if key.Type() == ekuma.TypeSymbol {
					if traps.HasSym != nil {
						return traps.HasSym(tObj, r.wrapSymbol(key)), nil
					}
					return r.reflectCall("has", args[0], key)
				}
				prop := key.String()
				if traps.HasIdx != nil {
					if idx, ok := parseArrayIndex(prop); ok {
						return traps.HasIdx(tObj, idx), nil
					}
				}
				if traps.Has != nil {
					return traps.Has(tObj, prop), nil
				}
				return r.reflectCall("has", args[0], key)
			}))
		}
		if traps.Get != nil || traps.GetIdx != nil || traps.GetSym != nil {
			_ = handlerEv.Set(ctx, "get", r.wrapRawCallback("get", func(args []ekuma.Value) (any, error) {
				tObj := r.wrapObject(args[0])
				key := args[1]
				recv := r.fromEkuma(args[2])
				if key.Type() == ekuma.TypeSymbol {
					if traps.GetSym != nil {
						return r.toEkuma(traps.GetSym(tObj, r.wrapSymbol(key), recv)), nil
					}
					return r.reflectCall("get", args[0], key, args[2])
				}
				prop := key.String()
				if traps.GetIdx != nil {
					if idx, ok := parseArrayIndex(prop); ok {
						return r.toEkuma(traps.GetIdx(tObj, idx, recv)), nil
					}
				}
				if traps.Get != nil {
					return r.toEkuma(traps.Get(tObj, prop, recv)), nil
				}
				return r.reflectCall("get", args[0], key, args[2])
			}))
		}
		if traps.Set != nil || traps.SetIdx != nil || traps.SetSym != nil {
			_ = handlerEv.Set(ctx, "set", r.wrapRawCallback("set", func(args []ekuma.Value) (any, error) {
				tObj := r.wrapObject(args[0])
				key := args[1]
				val := r.fromEkuma(args[2])
				recv := r.fromEkuma(args[3])
				if key.Type() == ekuma.TypeSymbol {
					if traps.SetSym != nil {
						return traps.SetSym(tObj, r.wrapSymbol(key), val, recv), nil
					}
					return r.reflectCall("set", args[0], key, args[2], args[3])
				}
				prop := key.String()
				if traps.SetIdx != nil {
					if idx, ok := parseArrayIndex(prop); ok {
						return traps.SetIdx(tObj, idx, val, recv), nil
					}
				}
				if traps.Set != nil {
					return traps.Set(tObj, prop, val, recv), nil
				}
				return r.reflectCall("set", args[0], key, args[2], args[3])
			}))
		}
		if traps.DeleteProperty != nil || traps.DeletePropertyIdx != nil || traps.DeletePropertySym != nil {
			_ = handlerEv.Set(ctx, "deleteProperty", r.wrapRawCallback("deleteProperty", func(args []ekuma.Value) (any, error) {
				tObj := r.wrapObject(args[0])
				key := args[1]
				if key.Type() == ekuma.TypeSymbol {
					if traps.DeletePropertySym != nil {
						return traps.DeletePropertySym(tObj, r.wrapSymbol(key)), nil
					}
					return r.reflectCall("deleteProperty", args[0], key)
				}
				prop := key.String()
				if traps.DeletePropertyIdx != nil {
					if idx, ok := parseArrayIndex(prop); ok {
						return traps.DeletePropertyIdx(tObj, idx), nil
					}
				}
				if traps.DeleteProperty != nil {
					return traps.DeleteProperty(tObj, prop), nil
				}
				return r.reflectCall("deleteProperty", args[0], key)
			}))
		}
		if traps.OwnKeys != nil {
			fn := traps.OwnKeys
			_ = handlerEv.Set(ctx, "ownKeys", r.wrapRawCallback("ownKeys", func(args []ekuma.Value) (any, error) {
				res := fn(r.wrapObject(args[0]))
				if res == nil {
					return r.NewArray().ev, nil
				}
				return r.toEkuma(res), nil
			}))
		}
		if traps.Apply != nil {
			fn := traps.Apply
			_ = handlerEv.Set(ctx, "apply", r.wrapRawCallback("apply", func(args []ekuma.Value) (any, error) {
				tObj := r.wrapObject(args[0])
				thisVal := r.fromEkuma(args[1])
				argList := r.ekumaArrayToValues(args[2])
				return r.toEkuma(fn(tObj, thisVal, argList)), nil
			}))
		}
		if traps.Construct != nil {
			fn := traps.Construct
			_ = handlerEv.Set(ctx, "construct", r.wrapRawCallback("construct", func(args []ekuma.Value) (any, error) {
				tObj := r.wrapObject(args[0])
				argList := r.ekumaArrayToValues(args[1])
				var nt *Object
				if len(args) > 2 && !args[2].IsUndefined() && !args[2].IsNull() {
					nt = r.wrapObject(args[2])
				}
				res := fn(tObj, argList, nt)
				if res == nil {
					return ekuma.Undefined(), nil
				}
				return r.toEkuma(res), nil
			}))
		}
	}

	res, err := r.helpers.newProxy.Invoke(ctx, r.toEkuma(target), handlerEv)
	if err != nil {
		panic(r.convertEkumaError(err))
	}
	proxyEv, _ := res.Get(ctx, "proxy")
	revokeEv, _ := res.Get(ctx, "revoke")
	pObj := r.wrapObject(proxyEv)
	p := Proxy{
		runtime: r,
		obj:     pObj,
		target:  target,
		handler: r.wrapObject(handlerEv),
		revoke:  revokeEv,
	}
	return p
}

// NewDynamicObject wraps a Go DynamicObject as a JS Proxy-backed Object.
func (r *Runtime) NewDynamicObject(d DynamicObject) *Object {
	target := r.NewObject()
	traps := &ProxyTrapConfig{
		Get: func(t *Object, prop string, receiver Value) Value {
			if v := d.Get(prop); v != nil {
				return v
			}
			// Fallback to target's prototype chain so Object.prototype methods work.
			if proto := t.Prototype(); proto != nil {
				if v := proto.Get(prop); v != nil {
					return v
				}
			}
			return _undefined
		},
		Set: func(t *Object, prop string, val Value, receiver Value) bool {
			return d.Set(prop, val)
		},
		Has: func(t *Object, prop string) bool {
			if d.Has(prop) {
				return true
			}
			if proto := t.Prototype(); proto != nil {
				return r.hasProp(proto.ev, prop)
			}
			return false
		},
		DeleteProperty: func(t *Object, prop string) bool {
			return d.Delete(prop)
		},
		OwnKeys: func(t *Object) *Object {
			keys := d.Keys()
			arr := make([]interface{}, len(keys))
			for i, k := range keys {
				arr[i] = k
			}
			return r.NewArray(arr...)
		},
		GetOwnPropertyDescriptor: func(t *Object, prop string) PropertyDescriptor {
			if !d.Has(prop) {
				return PropertyDescriptor{}
			}
			v := d.Get(prop)
			if v == nil {
				v = _undefined
			}
			return PropertyDescriptor{
				Value:        v,
				Writable:     FLAG_TRUE,
				Enumerable:   FLAG_TRUE,
				Configurable: FLAG_TRUE,
			}
		},
	}
	p := r.NewProxy(target, traps)
	p.obj.goVal = d
	return p.obj
}
