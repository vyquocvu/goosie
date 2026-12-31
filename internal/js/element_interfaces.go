package js

import "github.com/dop251/goja"

func (r *Runtime) setupProtoChain() {
	r.tagProtos = make(map[string]*goja.Object)
	if r.ifaceCtors == nil {
		r.ifaceCtors = make(map[string]*goja.Object)
	}

	r.eventTargetProto = r.vm.NewObject()
	if r.windowProto != nil {
		_ = r.windowProto.SetPrototype(r.eventTargetProto)
	}
	r.nodeProto = r.newChildProto(r.eventTargetProto)
	r.attrProto = r.newChildProto(r.nodeProto)
	r.elementProto = r.newChildProto(r.nodeProto)
	r.svgElementProto = r.newChildProto(r.elementProto)
	r.htmlElementProto = r.newChildProto(r.elementProto)
	r.unknownElementProto = r.newChildProto(r.htmlElementProto)
	r.setupDocumentProto()
	r.setupFragmentTextProtos()
	r.setupCommentPIProtos()
	r.setupSVGInterfaces()
	r.setupNodeConstructors()
}
