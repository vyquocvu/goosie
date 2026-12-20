package js_test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func geometryRuntime(t *testing.T) *js.Runtime {
	t.Helper()
	return newRuntime(t, js.Options{URL: "https://example.test/page", DOM: domtest.Parse("<html><body></body></html>")})
}

func evaluate(t *testing.T, rt *js.Runtime, script string) string {
	t.Helper()
	got, err := rt.Evaluate(script)
	if err != nil {
		t.Fatalf("Evaluate(%s): %v", script, err)
	}
	return got
}

func matrixComponents(expr string) string {
	return "(() => { const m = (" + expr + "); return [m.m11, m.m12, m.m13, m.m14, m.m21, m.m22, m.m23, m.m24, m.m31, m.m32, m.m33, m.m34, m.m41, m.m42, m.m43, m.m44].join(','); })()"
}

func matrix2DComponents(expr string) string {
	return "(() => { const m = (" + expr + "); return [m.a, m.b, m.c, m.d, m.e, m.f].join(','); })()"
}

func checkNumbers(t *testing.T, got string, want []float64, tolerance float64) {
	t.Helper()
	parts := strings.Split(got, ",")
	if len(parts) != len(want) {
		t.Fatalf("got %d components %q, want %d", len(parts), got, len(want))
	}
	for i, part := range parts {
		value, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			t.Fatalf("component %d %q is not a number: %v", i, part, err)
		}
		if math.Abs(value-want[i]) > tolerance {
			t.Errorf("component %d = %v, want %v (tolerance %v)", i, value, want[i], tolerance)
		}
	}
}

func TestDOMMatrixConstructorForms(t *testing.T) {
	rt := geometryRuntime(t)
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"identity", "new DOMMatrix().toString()", "matrix(1, 0, 0, 1, 0, 0)"},
		{"none", "new DOMMatrix('none').toString()", "matrix(1, 0, 0, 1, 0, 0)"},
		{"empty string", "new DOMMatrix('').toString()", "matrix(1, 0, 0, 1, 0, 0)"},
		{"matrix string", "new DOMMatrix('matrix(1, 2, 3, 4, 5, 6)').toString()", "matrix(1, 2, 3, 4, 5, 6)"},
		{"matrix3d string", "new DOMMatrix('matrix3d(1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16)').toString()", "matrix3d(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)"},
		{"sequence of 6", "new DOMMatrix([1, 2, 3, 4, 5, 6]).toString()", "matrix(1, 2, 3, 4, 5, 6)"},
		{"sequence of 16", "new DOMMatrix([1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16]).toString()", "matrix3d(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)"},
		{"float32 sequence", "new DOMMatrix(new Float32Array([1, 2, 3, 4, 5, 6])).toString()", "matrix(1, 2, 3, 4, 5, 6)"},
		{"copy matrix", "new DOMMatrix(new DOMMatrix('matrix(2, 0, 0, 3, 4, 5)')).toString()", "matrix(2, 0, 0, 3, 4, 5)"},
		{"copy readonly", "new DOMMatrixReadOnly(new DOMMatrix('matrix(2, 0, 0, 3, 4, 5)')).toString()", "matrix(2, 0, 0, 3, 4, 5)"},
		{"readonly sequence", "new DOMMatrixReadOnly([1, 2, 3, 4, 5, 6]).toString()", "matrix(1, 2, 3, 4, 5, 6)"},
		{"transform list", "new DOMMatrix('translate(5px, 10px) rotate(0deg)').toString()", "matrix(1, 0, 0, 1, 5, 10)"},
		{"invalid string name", "(() => { try { new DOMMatrix('bogus(1)'); return 'none'; } catch (e) { return e.name; } })()", "SyntaxError"},
		{"invalid string message", "(() => { try { new DOMMatrix('bogus(1)'); return 'none'; } catch (e) { return e.message; } })()", "Failed to construct 'DOMMatrix': Failed to parse 'bogus(1)'."},
		{"readonly invalid message", "(() => { try { new DOMMatrixReadOnly('bogus(1)'); return 'none'; } catch (e) { return e.message; } })()", "Failed to construct 'DOMMatrixReadOnly': Failed to parse 'bogus(1)'."},
		{"short matrix", "(() => { try { new DOMMatrix('matrix(1, 2)'); return 'none'; } catch (e) { return e.name; } })()", "SyntaxError"},
		{"relative length", "(() => { try { new DOMMatrix('translate(10%)'); return 'none'; } catch (e) { return e.message; } })()", "Failed to construct 'DOMMatrix': Lengths must be absolute, not relative"},
		{"short sequence", "(() => { try { new DOMMatrix([1, 2, 3]); return 'none'; } catch (e) { return e.name; } })()", "TypeError"},
		{"short sequence message", "(() => { try { new DOMMatrix([1, 2, 3]); return 'none'; } catch (e) { return e.message; } })()", "Failed to construct 'DOMMatrix': The sequence must contain 6 elements for a 2D matrix or 16 elements for a 3D matrix."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evaluate(t, rt, tc.script); got != tc.want {
				t.Errorf("%s = %q, want %q", tc.script, got, tc.want)
			}
		})
	}
}

func TestDOMMatrixProperties(t *testing.T) {
	rt := geometryRuntime(t)
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"2d aliases", "(() => { const m = new DOMMatrix('matrix(1, 2, 3, 4, 5, 6)'); return [m.a, m.b, m.c, m.d, m.e, m.f, m.m11, m.m12, m.m21, m.m22, m.m41, m.m42].join(','); })()", "1,2,3,4,5,6,1,2,3,4,5,6"},
		{"3d fields", matrixComponents("new DOMMatrix('matrix3d(1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16)')"), "1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16"},
		{"matrix3d is not 2d", "new DOMMatrix('matrix3d(1,0,0,0,0,1,0,0,0,0,1,0,0,0,0,1)').is2D", "false"},
		{"matrix3d identity flag", "(() => { const m = new DOMMatrix('matrix3d(1,0,0,0,0,1,0,0,0,0,1,0,0,0,0,1)'); return [m.isIdentity, m.is2D].join(','); })()", "true,false"},
		{"2d identity flags", "(() => { const m = new DOMMatrix(); return [m.isIdentity, m.is2D].join(','); })()", "true,true"},
		{"nonzero flags", "(() => { const m = new DOMMatrix('matrix(1, 2, 3, 4, 5, 6)'); return [m.isIdentity, m.is2D].join(','); })()", "false,true"},
		{"setters alias getters", "(() => { const m = new DOMMatrix(); m.a = 2; m.m12 = 3; return [m.a, m.m11, m.b, m.m12, m.toString()].join('|'); })()", "2|2|3|3|matrix(2, 3, 0, 1, 0, 0)"},
		{"setters all", "(() => { const m = new DOMMatrix(); m.d = 9; m.e = 7; m.f = 8; m.c = 6; m.b = 5; return m.toString(); })()", "matrix(1, 5, 6, 9, 7, 8)"},
		{"readonly has no setter", "(() => { const m = new DOMMatrixReadOnly('matrix(1, 2, 3, 4, 5, 6)'); m.a = 9; return m.a; })()", "1"},
		{"is2d sticky on setter", "(() => { const m = new DOMMatrix(); m.m13 = 1; m.m13 = 0; return m.is2D; })()", "false"},
		{"is2d sticky on m33", "(() => { const m = new DOMMatrix(); m.m33 = 2; m.m33 = 1; return m.is2D; })()", "false"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evaluate(t, rt, tc.script); got != tc.want {
				t.Errorf("%s = %q, want %q", tc.script, got, tc.want)
			}
		})
	}
}

func TestDOMMatrixCompositionOrder(t *testing.T) {
	rt := geometryRuntime(t)
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"translate then scale", "new DOMMatrix().translate(5, 10).scale(2, 3).toString()", "matrix(2, 0, 0, 3, 5, 10)"},
		{"scale then translate", "new DOMMatrix().scale(2, 3).translate(5, 10).toString()", "matrix(2, 0, 0, 3, 10, 30)"},
		{"translate then scale from string", "new DOMMatrix('translate(5px, 10px)').scale(2, 3).toString()", "matrix(2, 0, 0, 3, 5, 10)"},
		{"scale with origin", "new DOMMatrix().scale(2, 3, 4, 5, 6, 7).toString()", "matrix3d(2, 0, 0, 0, 0, 3, 0, 0, 0, 0, 4, 0, -5, -12, -21, 1)"},
		{"translate z", "new DOMMatrix().translate(1, 2, 3).toString()", "matrix3d(1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 1, 2, 3, 1)"},
		{"scale one argument", "new DOMMatrix().scale(2).toString()", "matrix(2, 0, 0, 2, 0, 0)"},
		{"rotate z only stays 2d", "new DOMMatrix().rotate(0, 0, 45).is2D", "true"},
		{"rotate x is 3d", "new DOMMatrix().rotate(90, 0, 0).is2D", "false"},
		{"translate z is 3d", "new DOMMatrix().translate(1, 2, 3).is2D", "false"},
		{"translate xy is 2d", "new DOMMatrix().translate(1, 2, 0).is2D", "true"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evaluate(t, rt, tc.script); got != tc.want {
				t.Errorf("%s = %q, want %q", tc.script, got, tc.want)
			}
		})
	}
}

func TestDOMMatrixTrignometricValues(t *testing.T) {
	rt := geometryRuntime(t)
	cases := []struct {
		name      string
		script    string
		want      []float64
		tolerance float64
	}{
		{
			"rotate 10",
			matrix2DComponents("new DOMMatrix().rotate(10)"),
			[]float64{0.984807753012208, 0.17364817766693033, -0.17364817766693033, 0.984807753012208, 0, 0},
			1e-12,
		},
		{
			"rotate 10 then translate",
			matrix2DComponents("new DOMMatrix().rotate(10).translate(5, 10)"),
			[]float64{0.984807753012208, 0.17364817766693033, -0.17364817766693033, 0.984807753012208, 3.1875569883917363, 10.716318418456732},
			1e-12,
		},
		{
			"transform list matches methods",
			matrix2DComponents("new DOMMatrix('rotate(10deg) translate(5px, 10px)')"),
			[]float64{0.984807753012208, 0.17364817766693033, -0.17364817766693033, 0.984807753012208, 3.1875569883917363, 10.716318418456732},
			1e-12,
		},
		{
			"skew x 30",
			matrix2DComponents("new DOMMatrix().skewX(30)"),
			[]float64{1, 0, 0.5773502691896256, 1, 0, 0},
			1e-12,
		},
		{
			"skew y 30",
			matrix2DComponents("new DOMMatrix().skewY(30)"),
			[]float64{1, 0.5773502691896256, 0, 1, 0, 0},
			1e-12,
		},
		{
			"rotate 90 around z",
			matrix2DComponents("new DOMMatrix().rotate(90)"),
			[]float64{0, 1, -1, 0, 0, 0},
			1e-12,
		},
		{
			"rotate axis angle",
			matrixComponents("new DOMMatrix().rotateAxisAngle(1, 2, 3, 45)"),
			[]float64{0.7280277253875085, 0.6087885979157627, -0.3152016404063446, 0, -0.525104821111919, 0.7907905579903911, 0.31450790171037896, 0, 0.44072730561210993, -0.0634565712988483, 0.8953952789951956, 0, 0, 0, 0, 1},
			1e-12,
		},
		{
			"rotate xyz",
			matrixComponents("new DOMMatrix().rotate(45, 45, 0)"),
			[]float64{0.7071067811865476, 0, -0.7071067811865476, 0, 0.5000000000000001, 0.7071067811865476, 0.5000000000000001, 0, 0.5000000000000001, -0.7071067811865476, 0.5000000000000001, 0, 0, 0, 0, 1},
			1e-12,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			checkNumbers(t, evaluate(t, rt, tc.script), tc.want, tc.tolerance)
		})
	}
}

func TestDOMMatrixMultiply(t *testing.T) {
	rt := geometryRuntime(t)
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"multiply preconcatenates", "new DOMMatrix('matrix(2,0,0,3,0,0)').multiply(new DOMMatrix('translate(5px, 10px)')).toString()", "matrix(2, 0, 0, 3, 10, 30)"},
		{"multiply keeps translation", "new DOMMatrix('translate(5px, 10px)').multiply(new DOMMatrix('matrix(2,0,0,3,0,0)')).toString()", "matrix(2, 0, 0, 3, 5, 10)"},
		{"multiply dictionary", "new DOMMatrix().multiply({a: 2}).toString()", "matrix(2, 0, 0, 1, 0, 0)"},
		{"multiply null", "new DOMMatrix().multiply(null).toString()", "matrix(1, 0, 0, 1, 0, 0)"},
		{"multiplySelf", "(() => { const m = new DOMMatrix('translate(5px, 10px)'); m.multiplySelf(new DOMMatrix('matrix(2,0,0,3,0,0)')); return m.toString(); })()", "matrix(2, 0, 0, 3, 5, 10)"},
		{"preMultiplySelf", "(() => { const m = new DOMMatrix('translate(5px, 10px)'); m.preMultiplySelf(new DOMMatrix('matrix(2,0,0,3,0,0)')); return m.toString(); })()", "matrix(2, 0, 0, 3, 10, 30)"},
		{"multiply 3d", "new DOMMatrix('matrix3d(1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16)').multiply(new DOMMatrix()).toString()", "matrix3d(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evaluate(t, rt, tc.script); got != tc.want {
				t.Errorf("%s = %q, want %q", tc.script, got, tc.want)
			}
		})
	}
}

func TestDOMMatrixInverse(t *testing.T) {
	rt := geometryRuntime(t)
	t.Run("values", func(t *testing.T) {
		got := evaluate(t, rt, matrix2DComponents("new DOMMatrix('matrix(2, 0, 0, 3, 4, 5)').inverse()"))
		checkNumbers(t, got, []float64{0.5, 0, 0, 0.3333333333333333, -2, -1.6666666666666665}, 1e-12)
	})
	t.Run("roundtrip", func(t *testing.T) {
		got := evaluate(t, rt, `
			(() => {
				const m = new DOMMatrix('rotate(10deg) translate(5px, 10px)');
				const product = m.inverse().multiply(m);
				const expected = [1, 0, 0, 1, 0, 0];
				const actual = [product.a, product.b, product.c, product.d, product.e, product.f];
				let worst = 0;
				for (let i = 0; i < actual.length; i++) worst = Math.max(worst, Math.abs(actual[i] - expected[i]));
				return String(worst);
			})()
		`)
		worst, err := strconv.ParseFloat(got, 64)
		if err != nil {
			t.Fatalf("roundtrip returned %q: %v", got, err)
		}
		if worst > 1e-12 {
			t.Errorf("inverse roundtrip deviation = %v, want <= 1e-12", worst)
		}
	})
	t.Run("invertSelf mutates", func(t *testing.T) {
		got := evaluate(t, rt, "(() => { const m = new DOMMatrix('matrix(2, 0, 0, 4, 0, 0)'); const r = m.invertSelf(); return [r === m, m.toString()].join('|'); })()")
		if got != "true|matrix(0.5, 0, 0, 0.25, 0, 0)" {
			t.Errorf("invertSelf = %q", got)
		}
	})
	t.Run("singular throws on serialize", func(t *testing.T) {
		got := evaluate(t, rt, "(() => { try { return new DOMMatrix([0, 0, 0, 0, 0, 0]).inverse().toString(); } catch (e) { return e.name; } })()")
		if got != "InvalidStateError" {
			t.Errorf("singular inverse = %q, want InvalidStateError", got)
		}
	})
}

func TestDOMMatrixTransformPoint(t *testing.T) {
	rt := geometryRuntime(t)
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"row vector", "(() => { const m = new DOMMatrix([1,2,3,4, 5,6,7,8, 9,10,11,12, 13,14,15,16]); const p = m.transformPoint(new DOMPoint(1, 1, 1, 1)); return [p.x, p.y, p.z, p.w].join(','); })()", "28,32,36,40"},
		{"w is carried not divided", "(() => { const m = new DOMMatrix([1,0,0,0, 0,1,0,0, 0,0,1,0, 0,0,0,2]); const p = m.transformPoint(new DOMPoint(1, 2, 3, 1)); return [p.x, p.y, p.z, p.w].join(','); })()", "1,2,3,2"},
		{"point dictionary", "(() => { const p = new DOMMatrix('matrix(2, 0, 0, 3, 0, 0)').transformPoint({x: 1, y: 2}); return [p.x, p.y, p.z, p.w].join(','); })()", "2,6,0,1"},
		{"point matrixTransform", "(() => { const p = new DOMPoint(1, 2).matrixTransform(new DOMMatrix([1,0,0,0, 0,1,0,0, 0,0,1,0, 0,0,0,2])); return [p.x, p.y, p.z, p.w].join(','); })()", "1,2,0,2"},
		{"point matrixTransform dictionary", "new DOMPoint(1, 2).matrixTransform({a: 2}).x", "2"},
		{"point matrixTransform default", "new DOMPoint(1, 2).matrixTransform().x", "1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evaluate(t, rt, tc.script); got != tc.want {
				t.Errorf("%s = %q, want %q", tc.script, got, tc.want)
			}
		})
	}
}

func TestDOMMatrixToString(t *testing.T) {
	rt := geometryRuntime(t)
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"matrix3d identity", "new DOMMatrix('matrix3d(1,0,0,0,0,1,0,0,0,0,1,0,0,0,0,1)').toString()", "matrix3d(1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1)"},
		{"decimals", "new DOMMatrix('matrix(0.5, -1.25, 2, 3.75, -4, 5)').toString()", "matrix(0.5, -1.25, 2, 3.75, -4, 5)"},
		{"negative zero", "(() => { const m = new DOMMatrix(); m.a = -0; return m.toString(); })()", "matrix(0, 0, 0, 1, 0, 0)"},
		{"nan", "(() => { const m = new DOMMatrix(); m.a = NaN; try { return m.toString(); } catch (e) { return e.name; } })()", "InvalidStateError"},
		{"toJSON order", "Object.keys(new DOMMatrix().toJSON()).join(',')", "a,b,c,d,e,f,m11,m12,m13,m14,m21,m22,m23,m24,m31,m32,m33,m34,m41,m42,m43,m44,is2D,isIdentity"},
		{"toJSON values", "JSON.stringify(new DOMMatrix().toJSON())", `{"a":1,"b":0,"c":0,"d":1,"e":0,"f":0,"m11":1,"m12":0,"m13":0,"m14":0,"m21":0,"m22":1,"m23":0,"m24":0,"m31":0,"m32":0,"m33":1,"m34":0,"m41":0,"m42":0,"m43":0,"m44":1,"is2D":true,"isIdentity":true}`},
		{"float64 array", "new DOMMatrix('matrix(1, 2, 3, 4, 5, 6)').toFloat64Array().join(',')", "1,2,0,0,3,4,0,0,0,0,1,0,5,6,0,1"},
		{"float32 array type", "new DOMMatrix().toFloat32Array() instanceof Float32Array", "true"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evaluate(t, rt, tc.script); got != tc.want {
				t.Errorf("%s = %q, want %q", tc.script, got, tc.want)
			}
		})
	}
}

func TestDOMMatrixMutationSemantics(t *testing.T) {
	rt := geometryRuntime(t)
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"translate returns new", "(() => { const a = new DOMMatrix(); const b = a.translate(5, 10); return [a.toString(), b.toString(), a === b].join('|'); })()", "matrix(1, 0, 0, 1, 0, 0)|matrix(1, 0, 0, 1, 5, 10)|false"},
		{"translateSelf returns this", "(() => { const a = new DOMMatrix(); const b = a.translateSelf(5, 10); return [a.toString(), b.toString(), a === b].join('|'); })()", "matrix(1, 0, 0, 1, 5, 10)|matrix(1, 0, 0, 1, 5, 10)|true"},
		{"readonly translate returns dom matrix", "new DOMMatrixReadOnly('rotate(10deg)').translate(1, 2) instanceof DOMMatrix", "true"},
		{"readonly has no self methods", "(() => { const m = new DOMMatrixReadOnly(); return [typeof m.translateSelf, typeof m.multiplySelf, typeof m.invertSelf, typeof m.setMatrixValue].join(','); })()", "undefined,undefined,undefined,undefined"},
		{"matrix has self methods", "(() => { const m = new DOMMatrix(); return [typeof m.translateSelf, typeof m.multiplySelf, typeof m.invertSelf, typeof m.setMatrixValue].join(','); })()", "function,function,function,function"},
		{"setMatrixValue replaces", "(() => { const m = new DOMMatrix('rotate(10deg)'); m.setMatrixValue('matrix(2, 0, 0, 2, 3, 4)'); return [m.is2D, m.toString()].join('|'); })()", "true|matrix(2, 0, 0, 2, 3, 4)"},
		{"setMatrixValue resets is2d", "(() => { const m = new DOMMatrix('matrix3d(2,0,0,0,0,2,0,0,0,0,2,0,0,0,0,2)'); m.setMatrixValue('translate(5px)'); return m.is2D; })()", "true"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evaluate(t, rt, tc.script); got != tc.want {
				t.Errorf("%s = %q, want %q", tc.script, got, tc.want)
			}
		})
	}
}

func TestDOMMatrixStatics(t *testing.T) {
	rt := geometryRuntime(t)
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"fromMatrix aliases", "DOMMatrix.fromMatrix({a: 1, b: 2, c: 3, d: 4, e: 5, f: 6}).toString()", "matrix(1, 2, 3, 4, 5, 6)"},
		{"fromMatrix members", "DOMMatrix.fromMatrix({m11: 1, m12: 2, m21: 3, m22: 4, m41: 5, m42: 6}).toString()", "matrix(1, 2, 3, 4, 5, 6)"},
		{"fromMatrix matrix", "DOMMatrix.fromMatrix(new DOMMatrix('rotate(10deg)')).toString()", "matrix(0.9848077530122081, 0.17364817766693033, -0.17364817766693033, 0.9848077530122081, 0, 0)"},
		{"fromMatrix empty", "DOMMatrix.fromMatrix({}).toString()", "matrix(1, 0, 0, 1, 0, 0)"},
		{"fromFloat32Array", "DOMMatrix.fromFloat32Array(new Float32Array([1, 2, 3, 4, 5, 6])).toString()", "matrix(1, 2, 3, 4, 5, 6)"},
		{"fromFloat64Array", "DOMMatrix.fromFloat64Array(new Float64Array([1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16])).toString()", "matrix3d(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)"},
		{"fromFloat32Array length", "(() => { try { DOMMatrix.fromFloat32Array(new Float32Array([1, 2, 3])); return 'none'; } catch (e) { return e.name; } })()", "TypeError"},
		{"fromMatrix is2d", "DOMMatrix.fromMatrix({m33: 3}).is2D", "false"},
		{"fromMatrix conflict", "(() => { try { DOMMatrix.fromMatrix({a: 1, m11: 2}); return 'none'; } catch (e) { return e.name; } })()", "TypeError"},
		{"fromMatrix bad is2d", "(() => { try { DOMMatrix.fromMatrix({is2D: true, m13: 1}); return 'none'; } catch (e) { return e.name; } })()", "TypeError"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evaluate(t, rt, tc.script); got != tc.want {
				t.Errorf("%s = %q, want %q", tc.script, got, tc.want)
			}
		})
	}
}

func TestDOMPointAndDOMQuad(t *testing.T) {
	rt := geometryRuntime(t)
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"point defaults", "(() => { const p = new DOMPoint(); return [p.x, p.y, p.z, p.w].join(','); })()", "0,0,0,1"},
		{"point arguments", "(() => { const p = new DOMPoint(1, 2, 3, 4); return [p.x, p.y, p.z, p.w].join(','); })()", "1,2,3,4"},
		{"point fromPoint", "(() => { const p = DOMPoint.fromPoint({x: 1, y: 2}); return [p.x, p.y, p.z, p.w].join(','); })()", "1,2,0,1"},
		{"point fromPoint copies", "(() => { const p = new DOMPoint(1, 2); return DOMPoint.fromPoint(p) === p; })()", "false"},
		{"point toJSON", "JSON.stringify(new DOMPoint(1, 2).toJSON())", `{"x":1,"y":2,"z":0,"w":1}`},
		{"point setter", "(() => { const p = new DOMPoint(1, 2); p.x = 9; return [p.x, p.toJSON().x].join(','); })()", "9,9"},
		{"point readonly setter ignored", "(() => { const p = new DOMPointReadOnly(1, 2); p.x = 9; return p.x; })()", "1"},
		{"point prototype chain", "(() => { const a = new DOMPoint(); const b = new DOMPointReadOnly(); return [a instanceof DOMPointReadOnly, b instanceof DOMPoint].join(','); })()", "true,false"},
		{"quad fromRect", "(() => { const q = DOMQuad.fromRect({x: 1, y: 2, width: 3, height: 4}); return [q.p1.x, q.p1.y, q.p2.x, q.p2.y, q.p3.x, q.p3.y, q.p4.x, q.p4.y].join(','); })()", "1,2,4,2,4,6,1,6"},
		{"quad fromRect domRect", "(() => { const q = DOMQuad.fromRect(new DOMRect(1, 2, 3, 4)); return [q.p1.x, q.p1.y, q.p2.x, q.p2.y, q.p3.x, q.p3.y, q.p4.x, q.p4.y].join(','); })()", "1,2,4,2,4,6,1,6"},
		{"quad defaults", "(() => { const q = new DOMQuad(); return [q.p1.x, q.p1.y, q.p1.z, q.p1.w].join(','); })()", "0,0,0,1"},
		{"quad point init", "(() => { const q = new DOMQuad({x: 1, y: 2}); return [q.p1.x, q.p1.y, q.p1.z, q.p1.w].join(','); })()", "1,2,0,1"},
		{"quad fromQuad", "(() => { const q = DOMQuad.fromQuad({p1: {x: 0, y: 0}, p2: {x: 2, y: 0}, p3: {x: 2, y: 2}, p4: {x: 0, y: 2}}); return [q.p1.x, q.p2.x, q.p2.y, q.p3.x, q.p3.y, q.p4.x, q.p4.y].join(','); })()", "0,2,0,2,2,0,2"},
		{"quad bounds", "(() => { const q = new DOMQuad(new DOMPoint(2, 3), new DOMPoint(0, 1), new DOMPoint(4, 5), new DOMPoint(-1, 0)); const b = q.getBounds(); return [b.x, b.y, b.width, b.height].join(','); })()", "-1,0,5,5"},
		{"quad toJSON", "JSON.stringify(new DOMQuad(new DOMPoint(1, 2)).toJSON())", `{"p1":{"x":1,"y":2,"z":0,"w":1},"p2":{"x":0,"y":0,"z":0,"w":1},"p3":{"x":0,"y":0,"z":0,"w":1},"p4":{"x":0,"y":0,"z":0,"w":1}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evaluate(t, rt, tc.script); got != tc.want {
				t.Errorf("%s = %q, want %q", tc.script, got, tc.want)
			}
		})
	}
}

func TestDOMMatrixAppleGalleryRepro(t *testing.T) {
	t.Run("inline transform", func(t *testing.T) {
		doc := domtest.Parse(`<html><body><div id="gallery" style="transform: rotate(10deg)"></div></body></html>`)
		rt := newRuntime(t, js.Options{URL: "https://www.apple.com/", DOM: doc})
		got := evaluate(t, rt, `
			window.DOMMatrix = window.DOMMatrix || window.WebKitCSSMatrix || window.CSSMatrix || window.MSCSSMatrix;
			var element = document.getElementById('gallery');
			var matrix = new DOMMatrix(getComputedStyle(element).transform);
			[matrix.a.toFixed(6), matrix.b.toFixed(6), matrix.c.toFixed(6), matrix.d.toFixed(6), matrix.e, matrix.f].join(',')
		`)
		if got != "0.984808,0.173648,-0.173648,0.984808,0,0" {
			t.Errorf("apple gallery inline repro = %q, want %q", got, "0.984808,0.173648,-0.173648,0.984808,0,0")
		}
	})
	t.Run("computed transform", func(t *testing.T) {
		doc := domtest.Parse(`<html><body><div id="gallery"></div></body></html>`)
		rt := newRuntime(t, js.Options{URL: "https://www.apple.com/", DOM: doc})
		rt.SetComputedStyleProvider(func(node *dom.Node) map[string]string {
			if node != nil && node.GetAttribute("id") == "gallery" {
				return map[string]string{"transform": "matrix(0.984807753012208, 0.17364817766693033, -0.17364817766693033, 0.984807753012208, 0, 0)"}
			}
			return nil
		})
		got := evaluate(t, rt, `
			var element = document.getElementById('gallery');
			var matrix = new DOMMatrix(getComputedStyle(element).transform);
			[matrix.a, matrix.b, matrix.c, matrix.d, matrix.e, matrix.f].join(',')
		`)
		if got != "0.984807753012208,0.17364817766693033,-0.17364817766693033,0.984807753012208,0,0" {
			t.Errorf("apple gallery computed repro = %q", got)
		}
	})
	t.Run("untransformed element", func(t *testing.T) {
		doc := domtest.Parse(`<html><body><div id="gallery"></div></body></html>`)
		rt := newRuntime(t, js.Options{URL: "https://www.apple.com/", DOM: doc})
		got := evaluate(t, rt, `
			var element = document.getElementById('gallery');
			new DOMMatrix(getComputedStyle(element).transform).isIdentity
		`)
		if got != "true" {
			t.Errorf("untransformed element identity = %q, want true", got)
		}
	})
}
