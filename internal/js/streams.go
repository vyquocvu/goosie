package js

func (r *Runtime) setupStreams() {
	if _, err := r.vm.RunString(streamsScript); err != nil {
		panic(err)
	}
}

const streamsScript = `
globalThis.ReadableStream = class ReadableStream {
	constructor(source, strategy) {
		if (source === undefined) source = {};
		if (source === null || typeof source !== "object") throw new TypeError("ReadableStream constructor: Argument 1 is not an object");
		this._queue = [];
		this._pendingReads = [];
		this._closed = false;
		this._streamError = null;
		this._locked = false;
		this._source = source;
		this._pulling = false;
		this._blobBytes = source.__goosieBlobBytes instanceof Uint8Array ? source.__goosieBlobBytes : null;
		this._blobOffset = 0;
		this._blobByteStream = false;
		const stream = this;
		this._controller = {
			enqueue(chunk) { stream._enqueueChunk(chunk); },
			close() { stream._closeStream(); },
			error(err) { stream._errorStream(err); },
			get desiredSize() { return stream._closed ? null : 1 - stream._queue.length; }
		};
		if (typeof source.__goosieBlobText === "string") {
			if (source.__goosieBlobText.length > 0) this._queue.push(source.__goosieBlobText);
			this._closed = true;
		}
		if (typeof source.start === "function") {
			let result;
			try { result = source.start(this._controller); } catch (e) { this._errorStream(e); }
			if (result && typeof result.then === "function") result.then(undefined, function (e) { stream._errorStream(e); });
		}
	}
	_enqueueChunk(chunk) {
		if (this._closed) throw new TypeError("Invalid state: ReadableStream is closed");
		if (this._streamError !== null) throw new TypeError("Invalid state: ReadableStream is errored");
		if (this._pendingReads.length > 0) {
			const pending = this._pendingReads.shift();
			pending.resolve({ value: chunk, done: false });
			return;
		}
		this._queue.push(chunk);
	}
	_closeStream() {
		if (this._closed) return;
		this._closed = true;
		while (this._pendingReads.length > 0) {
			const pending = this._pendingReads.shift();
			pending.resolve({ value: undefined, done: true });
		}
	}
	_errorStream(err) {
		if (this._closed || this._streamError !== null) return;
		this._streamError = err === undefined ? new Error("ReadableStream errored") : err;
		this._queue.length = 0;
		while (this._pendingReads.length > 0) {
			const pending = this._pendingReads.shift();
			pending.reject(this._streamError);
		}
	}
	_pullSource() {
		if (this._pulling || this._closed || this._streamError !== null) return;
		if (typeof this._source.pull !== "function") return;
		this._pulling = true;
		const stream = this;
		let result;
		try { result = this._source.pull(this._controller); } catch (e) {
			this._pulling = false;
			this._errorStream(e);
			return;
		}
		if (result && typeof result.then === "function") {
			result.then(function () { stream._pulling = false; }, function (e) { stream._pulling = false; stream._errorStream(e); });
		} else {
			this._pulling = false;
		}
	}
	get locked() { return this._locked; }
	getReader(options) {
		if (this._locked) throw new TypeError("ReadableStream is locked");
		let mode;
		if (options && typeof options === "object") mode = options.mode;
		if (mode !== undefined && mode !== "byob") throw new RangeError("Unsupported reader mode");
		if (mode === "byob" && !this._blobByteStream) throw new TypeError("BYOB requires a byte stream");
		this._locked = true;
		const stream = this;
		let released = false;
		return {
			read(view) {
				if (released) return Promise.reject(new TypeError("Reader lock was released"));
				if (mode === "byob") {
					if (!(view instanceof Uint8Array) || view.byteLength === 0) return Promise.reject(new TypeError("BYOB read requires a non-empty Uint8Array"));
					if (stream._blobBytes === null) return Promise.reject(new TypeError("BYOB requires a byte stream"));
					if (stream._blobOffset >= stream._blobBytes.length) return Promise.resolve({ value: undefined, done: true });
					const count = Math.min(view.byteLength, stream._blobBytes.length - stream._blobOffset);
					view.set(stream._blobBytes.subarray(stream._blobOffset, stream._blobOffset + count));
					stream._blobOffset += count;
					return Promise.resolve({ value: view.subarray(0, count), done: false });
				}
				if (stream._blobBytes !== null) {
					if (stream._blobOffset >= stream._blobBytes.length) return Promise.resolve({ value: undefined, done: true });
					const end = Math.min(stream._blobOffset + 65536, stream._blobBytes.length);
					const value = stream._blobBytes.slice(stream._blobOffset, end);
					stream._blobOffset = end;
					return Promise.resolve({ value: value, done: false });
				}
				if (stream._queue.length > 0) return Promise.resolve({ value: stream._queue.shift(), done: false });
				if (stream._streamError !== null) return Promise.reject(stream._streamError);
				if (stream._closed) return Promise.resolve({ value: undefined, done: true });
				stream._pullSource();
				if (stream._queue.length > 0) return Promise.resolve({ value: stream._queue.shift(), done: false });
				if (stream._streamError !== null) return Promise.reject(stream._streamError);
				if (stream._closed) return Promise.resolve({ value: undefined, done: true });
				return new Promise(function (resolve, reject) {
					stream._pendingReads.push({ resolve: resolve, reject: reject });
				});
			},
			cancel(reason) {
				stream._queue.length = 0;
				stream._closeStream();
				return Promise.resolve();
			},
			releaseLock() {
				if (!released) { released = true; stream._locked = false; }
			}
		};
	}
	cancel(reason) {
		const stream = this;
		let result;
		if (typeof this._source.cancel === "function") {
			try { result = this._source.cancel(reason); } catch (e) { return Promise.reject(e); }
		}
		this._queue.length = 0;
		this._closeStream();
		return Promise.resolve(result);
	}
	pipeTo(destination, options) {
		if (!destination || typeof destination.getWriter !== "function") throw new TypeError("ReadableStream.pipeTo: destination is not a WritableStream");
		const reader = this.getReader();
		const writer = destination.getWriter();
		const preventClose = !!(options && options.preventClose);
		const pump = function () {
			return reader.read().then(function (step) {
				if (step.done) {
					if (preventClose) { reader.releaseLock(); writer.releaseLock(); return undefined; }
					return writer.close().then(function () { reader.releaseLock(); writer.releaseLock(); });
				}
				return writer.write(step.value).then(pump);
			});
		};
		return pump();
	}
	pipeThrough(transform, options) {
		if (!transform || typeof transform !== "object") throw new TypeError("ReadableStream.pipeThrough: transform is required");
		const readable = transform.readable;
		const writable = transform.writable;
		if (!readable || !writable) throw new TypeError("ReadableStream.pipeThrough: transform must have readable and writable");
		const reader = this.getReader();
		const writer = writable.getWriter();
		const preventClose = !!(options && options.preventClose);
		const preventAbort = !!(options && options.preventAbort);
		const pump = function () {
			return reader.read().then(function (step) {
				if (step.done) {
					if (preventClose) { reader.releaseLock(); writer.releaseLock(); return undefined; }
					return writer.close().then(function () { reader.releaseLock(); writer.releaseLock(); });
				}
				return writer.write(step.value).then(pump);
			}, function (err) {
				if (!preventAbort) return writer.abort(err).then(function () { reader.releaseLock(); writer.releaseLock(); }, function () { reader.releaseLock(); writer.releaseLock(); });
				reader.releaseLock();
				writer.releaseLock();
				return undefined;
			});
		};
		pump().then(undefined, function () {});
		return readable;
	}
};
if (typeof Symbol.asyncIterator !== "undefined") {
	globalThis.ReadableStream.prototype[Symbol.asyncIterator] = function () {
		const reader = this.getReader();
		const iterator = {
			next() {
				return reader.read().then(function (step) {
					if (step.done) return { value: undefined, done: true };
					return { value: step.value, done: false };
				});
			},
			return() {
				if (typeof reader.cancel === "function") return reader.cancel().then(function () { reader.releaseLock(); return { value: undefined, done: true }; });
				reader.releaseLock();
				return Promise.resolve({ value: undefined, done: true });
			},
			throw(err) {
				reader.releaseLock();
				return Promise.reject(err);
			}
		};
		iterator[Symbol.asyncIterator] = function () { return this; };
		return iterator;
	};
}
globalThis.WritableStream = class WritableStream {
	constructor(sink, strategy) {
		if (sink === undefined) sink = {};
		if (sink === null || typeof sink !== "object") throw new TypeError("WritableStream constructor: Argument 1 is not an object");
		this._sink = sink;
		this._locked = false;
		this._closed = false;
		this._streamError = null;
		const stream = this;
		this._controller = {
			get desiredSize() { return stream._closed ? null : 1; },
			error(err) { stream._errorStream(err); }
		};
		if (typeof sink.start === "function") {
			let result;
			try { result = sink.start(this._controller); } catch (e) { this._errorStream(e); }
			if (result && typeof result.then === "function") result.then(undefined, function (e) { stream._errorStream(e); });
		}
	}
	_errorStream(err) {
		if (this._streamError !== null) return;
		this._streamError = err === undefined ? new Error("WritableStream errored") : err;
	}
	get locked() { return this._locked; }
	getWriter() {
		if (this._locked) throw new TypeError("WritableStream is locked");
		this._locked = true;
		const stream = this;
		let released = false;
		let closedResolve;
		const closedPromise = new Promise(function (resolve) { closedResolve = resolve; });
		const writer = {
			get ready() { return Promise.resolve(); },
			get closed() { return closedPromise; },
			get desiredSize() { return stream._closed ? null : 1; },
			write(chunk) {
				if (released) return Promise.reject(new TypeError("Writer lock was released"));
				if (stream._streamError !== null) return Promise.reject(stream._streamError);
				if (stream._closed) return Promise.reject(new TypeError("Invalid state: WritableStream is closed"));
				let result;
				try {
					result = typeof stream._sink.write === "function" ? stream._sink.write(chunk, stream._controller) : undefined;
				} catch (e) {
					stream._errorStream(e);
					return Promise.reject(e);
				}
				return Promise.resolve(result).then(undefined, function (e) { stream._errorStream(e); throw e; });
			},
			close() {
				if (released) return Promise.reject(new TypeError("Writer lock was released"));
				if (stream._closed) return closedPromise;
				let result;
				try {
					result = typeof stream._sink.close === "function" ? stream._sink.close(stream._controller) : undefined;
				} catch (e) {
					stream._errorStream(e);
					return Promise.reject(e);
				}
				stream._closed = true;
				closedResolve(undefined);
				return Promise.resolve(result).then(undefined, function (e) { stream._errorStream(e); throw e; });
			},
			abort(reason) {
				if (released) return Promise.reject(new TypeError("Writer lock was released"));
				let result;
				try {
					result = typeof stream._sink.abort === "function" ? stream._sink.abort(reason, stream._controller) : undefined;
				} catch (e) {
					return Promise.reject(e);
				}
				stream._closed = true;
				closedResolve(undefined);
				return Promise.resolve(result).then(undefined, function () { return undefined; });
			},
			releaseLock() {
				if (!released) { released = true; stream._locked = false; }
			}
		};
		return writer;
	}
};
globalThis.TransformStream = class TransformStream {
	constructor(transformer, writableStrategy, readableStrategy) {
		if (transformer === undefined) transformer = {};
		if (transformer === null || typeof transformer !== "object") throw new TypeError("TransformStream constructor: Argument 1 is not an object");
		const stream = this;
		this._readableController = null;
		this.readable = new ReadableStream({
			start(controller) { stream._readableController = controller; }
		});
		this.writable = new WritableStream({
			write(chunk) {
				if (typeof transformer.transform === "function") return transformer.transform(chunk, stream._readableController);
				stream._readableController.enqueue(chunk);
				return undefined;
			},
			close() {
				let result;
				if (typeof transformer.flush === "function") result = transformer.flush(stream._readableController);
				const finish = function () { stream._readableController.close(); };
				if (result && typeof result.then === "function") return result.then(finish, function (e) { stream._readableController.error(e); throw e; });
				finish();
				return undefined;
			},
			abort(reason) {
				stream._readableController.error(reason === undefined ? new Error("TransformStream aborted") : reason);
			}
		});
	}
};
function __goosieStreamBytes(chunk) {
	if (chunk instanceof Uint8Array) return chunk;
	if (chunk instanceof ArrayBuffer) return new Uint8Array(chunk);
	if (typeof ArrayBuffer !== "undefined" && ArrayBuffer.isView && ArrayBuffer.isView(chunk)) return new Uint8Array(chunk.buffer, chunk.byteOffset, chunk.byteLength);
	if (typeof chunk === "string") return new TextEncoder().encode(chunk);
	return new TextEncoder().encode(String(chunk));
}
globalThis.CompressionStream = class CompressionStream {
	constructor(format) {
		const id = __goosieNewCompressor(String(format));
		const transform = new TransformStream({
			transform(chunk, controller) {
				const out = new Uint8Array(__goosieCompressChunk(id, __goosieStreamBytes(chunk)));
				if (out.length > 0) controller.enqueue(out);
			},
			flush(controller) {
				const out = new Uint8Array(__goosieCompressEnd(id));
				if (out.length > 0) controller.enqueue(out);
			}
		});
		this.readable = transform.readable;
		this.writable = transform.writable;
	}
};
globalThis.DecompressionStream = class DecompressionStream {
	constructor(format) {
		const id = __goosieNewDecompressor(String(format));
		const transform = new TransformStream({
			transform(chunk, controller) {
				const out = new Uint8Array(__goosieCompressChunk(id, __goosieStreamBytes(chunk)));
				if (out.length > 0) controller.enqueue(out);
			},
			flush(controller) {
				const out = new Uint8Array(__goosieCompressEnd(id));
				if (out.length > 0) controller.enqueue(out);
			}
		});
		this.readable = transform.readable;
		this.writable = transform.writable;
	}
};
globalThis.TextEncoderStream = class TextEncoderStream {
	constructor() {
		const transform = new TransformStream({
			transform(chunk, controller) {
				let text;
				if (typeof chunk === "string") text = chunk;
				else if (chunk instanceof Uint8Array) text = new TextDecoder().decode(chunk);
				else if (chunk instanceof ArrayBuffer) text = new TextDecoder().decode(new Uint8Array(chunk));
				else if (typeof ArrayBuffer !== "undefined" && ArrayBuffer.isView && ArrayBuffer.isView(chunk)) text = new TextDecoder().decode(new Uint8Array(chunk.buffer, chunk.byteOffset, chunk.byteLength));
				else text = String(chunk);
				controller.enqueue(new TextEncoder().encode(text));
			}
		});
		this.readable = transform.readable;
		this.writable = transform.writable;
		Object.defineProperty(this, "encoding", { value: "utf-8", enumerable: true });
	}
};
globalThis.TextDecoderStream = class TextDecoderStream {
	constructor(label, options) {
		let encoding = "utf-8";
		let fatal = false;
		let ignoreBOM = false;
		if (typeof label === "string" && label.length > 0) encoding = label.toLowerCase();
		if (label && typeof label === "object") {
			if (typeof label.encoding === "string") encoding = label.encoding.toLowerCase();
			if (label.fatal !== undefined) fatal = !!label.fatal;
			if (label.ignoreBOM !== undefined) ignoreBOM = !!label.ignoreBOM;
		}
		if (options && typeof options === "object") {
			if (options.fatal !== undefined) fatal = !!options.fatal;
			if (options.ignoreBOM !== undefined) ignoreBOM = !!options.ignoreBOM;
		}
		const decoder = new TextDecoder(encoding);
		let pending = new Uint8Array(0);
		function toBytes(chunk) {
			if (chunk instanceof Uint8Array) return chunk;
			if (chunk instanceof ArrayBuffer) return new Uint8Array(chunk);
			if (typeof ArrayBuffer !== "undefined" && ArrayBuffer.isView && ArrayBuffer.isView(chunk)) return new Uint8Array(chunk.buffer, chunk.byteOffset, chunk.byteLength);
			if (typeof chunk === "string") return new TextEncoder().encode(chunk);
			return new TextEncoder().encode(String(chunk));
		}
		function completeLength(bytes) {
			let i = 0;
			while (i < bytes.length) {
				const b = bytes[i];
				let need = 1;
				if (b >= 240) need = 4;
				else if (b >= 224) need = 3;
				else if (b >= 192) need = 2;
				else if (b >= 128) { i++; continue; }
				if (i + need > bytes.length) return i;
				i += need;
			}
			return bytes.length;
		}
		const transform = new TransformStream({
			transform(chunk, controller) {
				const bytes = toBytes(chunk);
				const merged = new Uint8Array(pending.length + bytes.length);
				merged.set(pending);
				merged.set(bytes, pending.length);
				const cut = completeLength(merged);
				pending = merged.slice(cut);
				if (cut > 0) controller.enqueue(decoder.decode(merged.subarray(0, cut)));
			},
			flush(controller) {
				if (pending.length > 0) {
					controller.enqueue(decoder.decode(pending));
					pending = new Uint8Array(0);
				}
			}
		});
		this.readable = transform.readable;
		this.writable = transform.writable;
		Object.defineProperty(this, "encoding", { value: encoding, enumerable: true });
		Object.defineProperty(this, "fatal", { value: fatal, enumerable: true });
		Object.defineProperty(this, "ignoreBOM", { value: ignoreBOM, enumerable: true });
	}
};
`
