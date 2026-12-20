package js

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"io"

	"github.com/dop251/goja"
)

type compressionState struct {
	format string
	out    *bytes.Buffer
	w      io.WriteCloser
	raw    *flate.Writer
	zw     *zlib.Writer
	gw     *gzip.Writer
	in     *bytes.Buffer
}

func newCompressionState(format string, decompress bool) *compressionState {
	st := &compressionState{format: format, out: &bytes.Buffer{}}
	if decompress {
		st.in = &bytes.Buffer{}
		return st
	}
	switch format {
	case "gzip":
		st.gw = gzip.NewWriter(st.out)
		st.w = st.gw
	case "deflate":
		st.zw = zlib.NewWriter(st.out)
		st.w = st.zw
	case "deflate-raw":
		st.raw, _ = flate.NewWriter(st.out, flate.DefaultCompression)
		st.w = st.raw
	}
	return st
}

func (st *compressionState) write(p []byte) {
	if st.w != nil {
		_, _ = st.w.Write(p)
		if st.raw != nil {
			_ = st.raw.Flush()
		} else if st.zw != nil {
			_ = st.zw.Flush()
		} else if st.gw != nil {
			_ = st.gw.Flush()
		}
		return
	}
	_, _ = st.in.Write(p)
}

func (st *compressionState) end() ([]byte, error) {
	if st.w != nil {
		if err := st.w.Close(); err != nil {
			return nil, err
		}
		return st.out.Bytes(), nil
	}
	var rd io.Reader
	switch st.format {
	case "gzip":
		gz, err := gzip.NewReader(bytes.NewReader(st.in.Bytes()))
		if err != nil {
			return nil, err
		}
		rd = gz
	case "deflate":
		zr, err := zlib.NewReader(bytes.NewReader(st.in.Bytes()))
		if err != nil {
			return nil, err
		}
		rd = zr
	default:
		rd = flate.NewReader(bytes.NewReader(st.in.Bytes()))
	}
	return io.ReadAll(rd)
}

func (r *Runtime) setupCompressionStreams() {
	states := map[int]*compressionState{}
	next := 1
	formatOf := func(v goja.Value) string {
		f := v.String()
		switch f {
		case "gzip", "deflate", "deflate-raw":
			return f
		}
		panic(r.vm.NewTypeError("Unsupported compression format: " + f))
	}
	open := func(decompress bool) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			st := newCompressionState(formatOf(call.Argument(0)), decompress)
			id := next
			next++
			states[id] = st
			return r.vm.ToValue(id)
		}
	}
	chunk := func(call goja.FunctionCall) goja.Value {
		id := int(call.Argument(0).ToInteger())
		st := states[id]
		if st == nil {
			panic(r.vm.NewTypeError("compression stream is not open"))
		}
		data, ok := r.bufferSourceBytes(call.Argument(1))
		if !ok {
			data = []byte(call.Argument(1).String())
		}
		st.write(data)
		out := append([]byte(nil), st.out.Bytes()...)
		st.out.Reset()
		return r.vm.ToValue(r.vm.NewArrayBuffer(out))
	}
	end := func(call goja.FunctionCall) goja.Value {
		id := int(call.Argument(0).ToInteger())
		st := states[id]
		if st == nil {
			panic(r.vm.NewTypeError("compression stream is not open"))
		}
		delete(states, id)
		out, err := st.end()
		if err != nil {
			panic(r.domError("TypeError", err.Error()))
		}
		return r.vm.ToValue(r.vm.NewArrayBuffer(out))
	}
	for _, name := range []string{"__goosieNewCompressor", "__goosieNewDecompressor", "__goosieCompressChunk", "__goosieCompressEnd"} {
		_ = r.vm.Set(name, goja.Undefined())
	}
	_ = r.vm.Set("__goosieNewCompressor", open(false))
	_ = r.vm.Set("__goosieNewDecompressor", open(true))
	_ = r.vm.Set("__goosieCompressChunk", chunk)
	_ = r.vm.Set("__goosieCompressEnd", end)
}
