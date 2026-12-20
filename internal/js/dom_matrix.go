package js

import (
	"math"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
)

func (r *Runtime) installGeometryInterfaces() {
	_ = r.vm.Set("__goosieParseTransformMatrix__", func(value string) map[string]interface{} {
		matrix, is2D, errKind := parseTransformMatrixString(value)
		result := map[string]interface{}{"is2D": is2D, "err": errKind}
		if errKind == "" {
			result["m"] = matrix
		}
		return result
	})
	_, _ = r.vm.RunString(geometryInterfacesScript)
	_ = r.vm.Set("__goosieParseTransformMatrix__", nil)
}

func identityMatrix4() []float64 {
	return []float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
}

func multiplyMatrix4(a, b []float64) []float64 {
	out := make([]float64, 16)
	for row := 0; row < 4; row++ {
		for column := 0; column < 4; column++ {
			sum := 0.0
			for k := 0; k < 4; k++ {
				sum += a[row*4+k] * b[k*4+column]
			}
			out[row*4+column] = sum
		}
	}
	return out
}

func translationMatrix4(tx, ty, tz float64) []float64 {
	m := identityMatrix4()
	m[12], m[13], m[14] = tx, ty, tz
	return m
}

func scaleMatrix4(sx, sy, sz, ox, oy, oz float64) []float64 {
	m := identityMatrix4()
	m[0], m[5], m[10] = sx, sy, sz
	m[12], m[13], m[14] = ox*(1-sx), oy*(1-sy), oz*(1-sz)
	return m
}

func rotationZMatrix4(radians float64) []float64 {
	sin, cos := math.Sincos(radians)
	m := identityMatrix4()
	m[0], m[1], m[4], m[5] = cos, sin, -sin, cos
	return m
}

func skewMatrix4(ax, ay float64) []float64 {
	m := identityMatrix4()
	m[4] = math.Sin(ax) / math.Cos(ax)
	m[1] = math.Sin(ay) / math.Cos(ay)
	return m
}

type transformToken struct {
	name string
	args []string
}

func isTransformSpaceByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func tokenizeTransformList(value string) ([]transformToken, bool) {
	var tokens []transformToken
	i := 0
	for i < len(value) {
		for i < len(value) && isTransformSpaceByte(value[i]) {
			i++
		}
		if i >= len(value) {
			break
		}
		start := i
		for i < len(value) && value[i] != '(' {
			i++
		}
		if i >= len(value) {
			return nil, false
		}
		name := strings.ToLower(strings.TrimSpace(value[start:i]))
		if name == "" {
			return nil, false
		}
		i++
		argStart := i
		depth := 1
		for i < len(value) && depth > 0 {
			switch value[i] {
			case '(':
				depth++
			case ')':
				depth--
			}
			if depth > 0 {
				i++
			}
		}
		if depth != 0 {
			return nil, false
		}
		tokens = append(tokens, transformToken{name: name, args: splitMatrixArgs(value[argStart:i])})
		i++
	}
	if len(tokens) == 0 {
		return nil, false
	}
	return tokens, true
}

func splitMatrixArgs(s string) []string {
	var parts []string
	depth := 0
	start := 0
	flush := func(end int) {
		if part := strings.TrimSpace(s[start:end]); part != "" {
			parts = append(parts, part)
		}
	}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				flush(i)
				start = i + 1
			}
		default:
			if depth == 0 && isTransformSpaceByte(s[i]) {
				flush(i)
				start = i + 1
			}
		}
	}
	flush(len(s))
	return parts
}

func parseMatrixLength(value string) (float64, string) {
	text := strings.TrimSpace(value)
	lower := strings.ToLower(text)
	if strings.HasSuffix(lower, "%") {
		return 0, "relative"
	}
	scale := 1.0
	switch {
	case strings.HasSuffix(lower, "rem"):
		text, scale = text[:len(text)-3], 16
	case strings.HasSuffix(lower, "em"):
		text, scale = text[:len(text)-2], 16
	case strings.HasSuffix(lower, "px"):
		text = text[:len(text)-2]
	case strings.HasSuffix(lower, "pt"):
		text, scale = text[:len(text)-2], 96.0/72.0
	case strings.HasSuffix(lower, "pc"):
		text, scale = text[:len(text)-2], 16
	case strings.HasSuffix(lower, "in"):
		text, scale = text[:len(text)-2], 96
	case strings.HasSuffix(lower, "cm"):
		text, scale = text[:len(text)-2], 96.0/2.54
	case strings.HasSuffix(lower, "mm"):
		text, scale = text[:len(text)-2], 96.0/25.4
	case strings.HasSuffix(lower, "q"):
		text, scale = text[:len(text)-1], 96.0/25.4/4
	}
	number, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil {
		return 0, "parse"
	}
	return number * scale, ""
}

func parseMatrixAngle(value string) (float64, string) {
	text := strings.TrimSpace(value)
	lower := strings.ToLower(text)
	scale := math.NaN()
	switch {
	case strings.HasSuffix(lower, "grad"):
		text, scale = text[:len(text)-4], math.Pi/200
	case strings.HasSuffix(lower, "turn"):
		text, scale = text[:len(text)-4], 2*math.Pi
	case strings.HasSuffix(lower, "deg"):
		text, scale = text[:len(text)-3], math.Pi/180
	case strings.HasSuffix(lower, "rad"):
		text, scale = text[:len(text)-3], 1
	}
	if math.IsNaN(scale) {
		number, err := strconv.ParseFloat(text, 64)
		if err != nil || number != 0 {
			return 0, "parse"
		}
		return 0, ""
	}
	number, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil {
		return 0, "parse"
	}
	return number * scale, ""
}

func matrixLengthAt(args []string, index int, fallback float64) (float64, string) {
	if index >= len(args) {
		return fallback, ""
	}
	return parseMatrixLength(args[index])
}

func matrixAngleAt(args []string, index int, fallback float64) (float64, string) {
	if index >= len(args) {
		return fallback, ""
	}
	return parseMatrixAngle(args[index])
}

func matrixNumberAt(args []string, index int, fallback float64) (float64, string) {
	if index >= len(args) {
		return fallback, ""
	}
	number, err := strconv.ParseFloat(strings.TrimSpace(args[index]), 64)
	if err != nil {
		return 0, "parse"
	}
	return number, ""
}

func parseTransformMatrixString(value string) ([]float64, bool, string) {
	trimmed := strings.TrimSpace(value)
	matrix := identityMatrix4()
	if trimmed == "" || strings.EqualFold(trimmed, "none") {
		return matrix, true, ""
	}
	tokens, ok := tokenizeTransformList(trimmed)
	if !ok {
		return nil, false, "parse"
	}
	is2D := true
	for _, token := range tokens {
		args := token.args
		switch token.name {
		case "matrix3d":
			if len(args) != 16 {
				return nil, false, "parse"
			}
			values := make([]float64, 16)
			for i, arg := range args {
				number, err := strconv.ParseFloat(strings.TrimSpace(arg), 64)
				if err != nil {
					return nil, false, "parse"
				}
				values[i] = number
			}
			matrix = multiplyMatrix4(values, matrix)
			is2D = false
			continue
		case "matrix":
			if len(args) != 6 {
				return nil, false, "parse"
			}
			values := identityMatrix4()
			for i, arg := range args {
				number, err := strconv.ParseFloat(strings.TrimSpace(arg), 64)
				if err != nil {
					return nil, false, "parse"
				}
				switch i {
				case 0:
					values[0] = number
				case 1:
					values[1] = number
				case 2:
					values[4] = number
				case 3:
					values[5] = number
				case 4:
					values[12] = number
				case 5:
					values[13] = number
				}
			}
			matrix = multiplyMatrix4(values, matrix)
			continue
		}
		if len(css.ParseTransform(token.name+"("+strings.Join(args, ", ")+")")) != 1 {
			return nil, false, "parse"
		}
		switch token.name {
		case "translate":
			if len(args) < 1 || len(args) > 2 {
				return nil, false, "parse"
			}
			tx, errKind := matrixLengthAt(args, 0, 0)
			if errKind != "" {
				return nil, false, errKind
			}
			ty, errKind := matrixLengthAt(args, 1, 0)
			if errKind != "" {
				return nil, false, errKind
			}
			matrix = multiplyMatrix4(translationMatrix4(tx, ty, 0), matrix)
		case "translatex":
			if len(args) != 1 {
				return nil, false, "parse"
			}
			tx, errKind := matrixLengthAt(args, 0, 0)
			if errKind != "" {
				return nil, false, errKind
			}
			matrix = multiplyMatrix4(translationMatrix4(tx, 0, 0), matrix)
		case "translatey":
			if len(args) != 1 {
				return nil, false, "parse"
			}
			ty, errKind := matrixLengthAt(args, 0, 0)
			if errKind != "" {
				return nil, false, errKind
			}
			matrix = multiplyMatrix4(translationMatrix4(0, ty, 0), matrix)
		case "rotate":
			if len(args) != 1 {
				return nil, false, "parse"
			}
			angle, errKind := matrixAngleAt(args, 0, 0)
			if errKind != "" {
				return nil, false, errKind
			}
			matrix = multiplyMatrix4(rotationZMatrix4(angle), matrix)
		case "scale":
			if len(args) < 1 || len(args) > 2 {
				return nil, false, "parse"
			}
			sx, errKind := matrixNumberAt(args, 0, 1)
			if errKind != "" {
				return nil, false, errKind
			}
			sy, errKind := matrixNumberAt(args, 1, sx)
			if errKind != "" {
				return nil, false, errKind
			}
			matrix = multiplyMatrix4(scaleMatrix4(sx, sy, 1, 0, 0, 0), matrix)
		case "scalex":
			if len(args) != 1 {
				return nil, false, "parse"
			}
			sx, errKind := matrixNumberAt(args, 0, 1)
			if errKind != "" {
				return nil, false, errKind
			}
			matrix = multiplyMatrix4(scaleMatrix4(sx, 1, 1, 0, 0, 0), matrix)
		case "scaley":
			if len(args) != 1 {
				return nil, false, "parse"
			}
			sy, errKind := matrixNumberAt(args, 0, 1)
			if errKind != "" {
				return nil, false, errKind
			}
			matrix = multiplyMatrix4(scaleMatrix4(1, sy, 1, 0, 0, 0), matrix)
		case "skew":
			if len(args) < 1 || len(args) > 2 {
				return nil, false, "parse"
			}
			ax, errKind := matrixAngleAt(args, 0, 0)
			if errKind != "" {
				return nil, false, errKind
			}
			ay, errKind := matrixAngleAt(args, 1, 0)
			if errKind != "" {
				return nil, false, errKind
			}
			matrix = multiplyMatrix4(skewMatrix4(ax, ay), matrix)
		case "skewx":
			if len(args) != 1 {
				return nil, false, "parse"
			}
			angle, errKind := matrixAngleAt(args, 0, 0)
			if errKind != "" {
				return nil, false, errKind
			}
			matrix = multiplyMatrix4(skewMatrix4(angle, 0), matrix)
		case "skewy":
			if len(args) != 1 {
				return nil, false, "parse"
			}
			angle, errKind := matrixAngleAt(args, 0, 0)
			if errKind != "" {
				return nil, false, errKind
			}
			matrix = multiplyMatrix4(skewMatrix4(0, angle), matrix)
		default:
			return nil, false, "parse"
		}
	}
	return matrix, is2D, ""
}

const geometryInterfacesScript = `
(function () {
  const parseCSSMatrix = __goosieParseTransformMatrix__;
  const MATRIX_SLOT = Symbol('matrix');
  const POINT_SLOT = Symbol('point');
  const QUAD_SLOT = Symbol('quad');
  const IDENTITY = [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1];
  const ALIASES = [['a', 0], ['b', 1], ['c', 4], ['d', 5], ['e', 12], ['f', 13]];

  function copyValues(values) {
    const out = [];
    for (let i = 0; i < values.length; i++) out.push(values[i]);
    return out;
  }

  function toNumber(value, fallback) {
    return value === undefined ? fallback : Number(value);
  }

  function toRadians(degrees) {
    return degrees * Math.PI / 180;
  }

  function is2DMatrix(m) {
    return m[2] === 0 && m[3] === 0 && m[6] === 0 && m[7] === 0 &&
      m[8] === 0 && m[9] === 0 && m[10] === 1 && m[11] === 0 &&
      m[14] === 0 && m[15] === 1;
  }

  function isIdentityMatrix(m) {
    for (let i = 0; i < 16; i++) {
      if (m[i] !== IDENTITY[i]) return false;
    }
    return true;
  }

  function matrixState(value) {
    const state = value[MATRIX_SLOT];
    if (!state) throw new TypeError('Illegal invocation');
    return state;
  }

  function pointState(value) {
    const state = value[POINT_SLOT];
    if (!state) throw new TypeError('Illegal invocation');
    return state;
  }

  function quadState(value) {
    const state = value[QUAD_SLOT];
    if (!state) throw new TypeError('Illegal invocation');
    return state;
  }

  function makeState(values, is2D) {
    return { m: copyValues(values), is2D: !!is2D };
  }

  function makeMatrix(values, is2D) {
    const out = Object.create(DOMMatrix.prototype);
    Object.defineProperty(out, MATRIX_SLOT, { value: makeState(values, is2D) });
    return out;
  }

  function multiply(a, b) {
    const out = new Array(16);
    for (let row = 0; row < 4; row++) {
      for (let column = 0; column < 4; column++) {
        out[row * 4 + column] =
          a[row * 4] * b[column] +
          a[row * 4 + 1] * b[4 + column] +
          a[row * 4 + 2] * b[8 + column] +
          a[row * 4 + 3] * b[12 + column];
      }
    }
    return out;
  }

  function invert(m) {
    const a00 = m[0], a01 = m[1], a02 = m[2], a03 = m[3];
    const a10 = m[4], a11 = m[5], a12 = m[6], a13 = m[7];
    const a20 = m[8], a21 = m[9], a22 = m[10], a23 = m[11];
    const a30 = m[12], a31 = m[13], a32 = m[14], a33 = m[15];
    const b00 = a00 * a11 - a01 * a10;
    const b01 = a00 * a12 - a02 * a10;
    const b02 = a00 * a13 - a03 * a10;
    const b03 = a01 * a12 - a02 * a11;
    const b04 = a01 * a13 - a03 * a11;
    const b05 = a02 * a13 - a03 * a12;
    const b06 = a20 * a31 - a21 * a30;
    const b07 = a20 * a32 - a22 * a30;
    const b08 = a20 * a33 - a23 * a30;
    const b09 = a21 * a32 - a22 * a31;
    const b10 = a21 * a33 - a23 * a31;
    const b11 = a22 * a33 - a23 * a32;
    let determinant = b00 * b11 - b01 * b10 + b02 * b09 + b03 * b08 - b04 * b07 + b05 * b06;
    if (!determinant) {
      const nan = new Array(16);
      for (let i = 0; i < 16; i++) nan[i] = NaN;
      return nan;
    }
    determinant = 1.0 / determinant;
    return [
      (a11 * b11 - a12 * b10 + a13 * b09) * determinant,
      (a02 * b10 - a01 * b11 - a03 * b09) * determinant,
      (a31 * b05 - a32 * b04 + a33 * b03) * determinant,
      (a22 * b04 - a21 * b05 - a23 * b03) * determinant,
      (a12 * b08 - a10 * b11 - a13 * b07) * determinant,
      (a00 * b11 - a02 * b08 + a03 * b07) * determinant,
      (a32 * b02 - a30 * b05 - a33 * b01) * determinant,
      (a20 * b05 - a22 * b02 + a23 * b01) * determinant,
      (a10 * b10 - a11 * b08 + a13 * b06) * determinant,
      (a01 * b08 - a00 * b10 - a03 * b06) * determinant,
      (a30 * b04 - a31 * b02 + a33 * b00) * determinant,
      (a21 * b02 - a20 * b04 - a23 * b00) * determinant,
      (a11 * b07 - a10 * b09 - a12 * b06) * determinant,
      (a00 * b09 - a01 * b07 + a02 * b06) * determinant,
      (a31 * b01 - a30 * b03 - a32 * b00) * determinant,
      (a20 * b03 - a21 * b01 + a22 * b00) * determinant
    ];
  }

  function translation(tx, ty, tz) {
    const m = IDENTITY.slice();
    m[12] = tx;
    m[13] = ty;
    m[14] = tz;
    return m;
  }

  function scaling(sx, sy, sz, ox, oy, oz) {
    const m = IDENTITY.slice();
    m[0] = sx;
    m[5] = sy;
    m[10] = sz;
    m[12] = ox * (1 - sx);
    m[13] = oy * (1 - sy);
    m[14] = oz * (1 - sz);
    return m;
  }

  function rotationX(radians) {
    const sin = Math.sin(radians), cos = Math.cos(radians);
    const m = IDENTITY.slice();
    m[5] = cos;
    m[6] = sin;
    m[9] = -sin;
    m[10] = cos;
    return m;
  }

  function rotationY(radians) {
    const sin = Math.sin(radians), cos = Math.cos(radians);
    const m = IDENTITY.slice();
    m[0] = cos;
    m[2] = -sin;
    m[8] = sin;
    m[10] = cos;
    return m;
  }

  function rotationZ(radians) {
    const sin = Math.sin(radians), cos = Math.cos(radians);
    const m = IDENTITY.slice();
    m[0] = cos;
    m[1] = sin;
    m[4] = -sin;
    m[5] = cos;
    return m;
  }

  function skew(ax, ay) {
    const m = IDENTITY.slice();
    m[4] = Math.sin(ax) / Math.cos(ax);
    m[1] = Math.sin(ay) / Math.cos(ay);
    return m;
  }

  function rotation3D(rx, ry, rz) {
    return multiply(rotationX(toRadians(rx)), multiply(rotationY(toRadians(ry)), rotationZ(toRadians(rz))));
  }

  function matrixFromSequence(sequence, name) {
    const length = Number(sequence.length);
    const values = [];
    for (let i = 0; i < length; i++) values.push(Number(sequence[i]));
    if (length === 6) {
      const m = IDENTITY.slice();
      m[0] = values[0];
      m[1] = values[1];
      m[4] = values[2];
      m[5] = values[3];
      m[12] = values[4];
      m[13] = values[5];
      return makeState(m, true);
    }
    if (length === 16) return makeState(values, false);
    throw new TypeError("Failed to construct '" + name + "': The sequence must contain 6 elements for a 2D matrix or 16 elements for a 3D matrix.");
  }

  function matrixFromInit(init, name) {
    if (init === undefined) return makeState(IDENTITY, true);
    if (init instanceof DOMMatrixReadOnly) {
      const state = matrixState(init);
      return makeState(state.m, state.is2D);
    }
    if (init !== null && typeof init === 'object' && (Array.isArray(init) || typeof init.length === 'number')) {
      return matrixFromSequence(init, name);
    }
    const text = String(init);
    const parsed = parseCSSMatrix(text);
    if (parsed.err === 'relative') {
      throw new SyntaxError("Failed to construct '" + name + "': Lengths must be absolute, not relative");
    }
    if (parsed.err || !parsed.m) {
      throw new SyntaxError("Failed to construct '" + name + "': Failed to parse '" + text + "'.");
    }
    return makeState(parsed.m, parsed.is2D);
  }

  function matrixFromDictionary(init, name) {
    if (init instanceof DOMMatrixReadOnly) {
      const state = matrixState(init);
      return makeState(state.m, state.is2D);
    }
    const source = (init === undefined || init === null) ? {} : Object(init);
    const m = IDENTITY.slice();
    for (let i = 0; i < ALIASES.length; i++) {
      const alias = ALIASES[i][0], index = ALIASES[i][1];
      const value = source[alias];
      if (value !== undefined) m[index] = Number(value);
    }
    for (let index = 0; index < 16; index++) {
      const key = 'm' + (Math.floor(index / 4) + 1) + (index % 4 + 1);
      const value = source[key];
      if (value === undefined) continue;
      for (let i = 0; i < ALIASES.length; i++) {
        const alias = ALIASES[i][0], aliasIndex = ALIASES[i][1];
        if (aliasIndex === index) {
          const aliasValue = source[alias];
          if (aliasValue !== undefined && Number(aliasValue) !== Number(value)) {
            throw new TypeError("Failed to construct '" + name + "': " + key + " and " + alias + " are both specified and are not equal.");
          }
        }
      }
      m[index] = Number(value);
    }
    let is2D = source.is2D;
    if (is2D === undefined) {
      is2D = is2DMatrix(m);
    } else {
      is2D = !!is2D;
      if (is2D && !is2DMatrix(m)) {
        throw new TypeError("Failed to construct '" + name + "': is2D is true but the matrix is not 2D.");
      }
    }
    return makeState(m, is2D);
  }

  function matrixFromValue(value, method, name) {
    if (value instanceof DOMMatrixReadOnly) return matrixState(value);
    if (value === undefined || value === null) return makeState(IDENTITY, true);
    if (typeof value === 'object') return matrixFromDictionary(value, name);
    throw new TypeError("Failed to execute '" + method + "' on '" + name + "': The provided value is not of type 'DOMMatrixInit'.");
  }

  function pointFromInit(init) {
    if (init instanceof DOMPointReadOnly) return pointState(init);
    if (init === undefined || init === null) return { x: 0, y: 0, z: 0, w: 1 };
    if (typeof init !== 'object') {
      throw new TypeError("Failed to execute 'transformPoint' on 'DOMMatrixReadOnly': The provided value is not of type 'DOMPointInit'.");
    }
    return {
      x: toNumber(init.x, 0),
      y: toNumber(init.y, 0),
      z: toNumber(init.z, 0),
      w: toNumber(init.w, 1)
    };
  }

  function sequenceFromTypedArray(values, name) {
    const length = values.length;
    const out = [];
    for (let i = 0; i < length; i++) out.push(Number(values[i]));
    if (length === 6) {
      const m = IDENTITY.slice();
      m[0] = out[0];
      m[1] = out[1];
      m[4] = out[2];
      m[5] = out[3];
      m[12] = out[4];
      m[13] = out[5];
      return m;
    }
    if (length === 16) return out;
    throw new TypeError("Failed to execute '" + name + "' on 'DOMMatrix': The sequence must contain 6 elements for a 2D matrix or 16 elements for a 3D matrix.");
  }

  class DOMMatrixReadOnly {
    constructor(init) {
      const name = new.target && new.target.name === 'DOMMatrixReadOnly' ? 'DOMMatrixReadOnly' : 'DOMMatrix';
      Object.defineProperty(this, MATRIX_SLOT, { value: matrixFromInit(init, name) });
    }

    get is2D() { return matrixState(this).is2D; }
    get isIdentity() { return isIdentityMatrix(matrixState(this).m); }

    translate(tx, ty, tz) {
      const state = matrixState(this);
      const result = multiply(translation(toNumber(tx, 0), toNumber(ty, 0), toNumber(tz, 0)), state.m);
      return makeMatrix(result, state.is2D && is2DMatrix(result));
    }

    scale(sx, sy, sz, ox, oy, oz) {
      const state = matrixState(this);
      const scaleX = toNumber(sx, 1);
      const scaleY = sy === undefined ? scaleX : Number(sy);
      const result = multiply(scaling(scaleX, scaleY, toNumber(sz, 1), toNumber(ox, 0), toNumber(oy, 0), toNumber(oz, 0)), state.m);
      return makeMatrix(result, state.is2D && is2DMatrix(result));
    }

    rotate(rx, ry, rz) {
      const state = matrixState(this);
      let rotation;
      if (arguments.length <= 1) {
        rotation = rotationZ(toRadians(toNumber(rx, 0)));
      } else {
        const x = toNumber(rx, 0), y = toNumber(ry, 0), z = toNumber(rz, 0);
        rotation = (x === 0 && y === 0) ? rotationZ(toRadians(z)) : rotation3D(x, y, z);
      }
      const result = multiply(rotation, state.m);
      return makeMatrix(result, state.is2D && is2DMatrix(result));
    }

    rotateAxisAngle(x, y, z, angle) {
      const state = matrixState(this);
      const ax = toNumber(x, 0), ay = toNumber(y, 0), az = toNumber(z, 0);
      const radians = toRadians(toNumber(angle, 0));
      let rotation = IDENTITY.slice();
      const length = Math.sqrt(ax * ax + ay * ay + az * az);
      if (length > 0) {
        if (ax === 0 && ay === 0) {
          rotation = rotationZ(az < 0 ? -radians : radians);
        } else {
          const nx = ax / length, ny = ay / length, nz = az / length;
          const s = Math.sin(radians), c = Math.cos(radians), t = 1 - c;
          rotation = [
            t * nx * nx + c, t * nx * ny + nz * s, t * nx * nz - ny * s, 0,
            t * nx * ny - nz * s, t * ny * ny + c, t * ny * nz + nx * s, 0,
            t * nx * nz + ny * s, t * ny * nz - nx * s, t * nz * nz + c, 0,
            0, 0, 0, 1
          ];
        }
      }
      const result = multiply(rotation, state.m);
      return makeMatrix(result, state.is2D && is2DMatrix(result));
    }

    skewX(angle) {
      const state = matrixState(this);
      const result = multiply(skew(toRadians(toNumber(angle, 0)), 0), state.m);
      return makeMatrix(result, state.is2D && is2DMatrix(result));
    }

    skewY(angle) {
      const state = matrixState(this);
      const result = multiply(skew(0, toRadians(toNumber(angle, 0))), state.m);
      return makeMatrix(result, state.is2D && is2DMatrix(result));
    }

    multiply(other) {
      const state = matrixState(this);
      const otherState = matrixFromValue(other, 'multiply', 'DOMMatrixReadOnly');
      return makeMatrix(multiply(otherState.m, state.m), state.is2D && otherState.is2D);
    }

    inverse() {
      const state = matrixState(this);
      const result = invert(state.m);
      return makeMatrix(result, state.is2D && is2DMatrix(result));
    }

    transformPoint(point) {
      const state = matrixState(this);
      const p = pointFromInit(point);
      const m = state.m;
      return new DOMPoint(
        m[0] * p.x + m[4] * p.y + m[8] * p.z + m[12] * p.w,
        m[1] * p.x + m[5] * p.y + m[9] * p.z + m[13] * p.w,
        m[2] * p.x + m[6] * p.y + m[10] * p.z + m[14] * p.w,
        m[3] * p.x + m[7] * p.y + m[11] * p.z + m[15] * p.w
      );
    }

    toFloat32Array() {
      return new Float32Array(matrixState(this).m);
    }

    toFloat64Array() {
      return new Float64Array(matrixState(this).m);
    }

    toString() {
      const state = matrixState(this);
      const m = state.m;
      for (let i = 0; i < 16; i++) {
        if (!isFinite(m[i])) {
          throw new DOMException('DOMMatrix cannot be serialized with NaN or Infinity values.', 'InvalidStateError');
        }
      }
      if (state.is2D) {
        return 'matrix(' + [m[0], m[1], m[4], m[5], m[12], m[13]].join(', ') + ')';
      }
      return 'matrix3d(' + m.join(', ') + ')';
    }

    toJSON() {
      const state = matrixState(this);
      const m = state.m;
      const out = {};
      for (let i = 0; i < ALIASES.length; i++) out[ALIASES[i][0]] = m[ALIASES[i][1]];
      for (let index = 0; index < 16; index++) {
        out['m' + (Math.floor(index / 4) + 1) + (index % 4 + 1)] = m[index];
      }
      out.is2D = state.is2D;
      out.isIdentity = isIdentityMatrix(m);
      return out;
    }

    static fromMatrix(other) {
      const state = matrixFromDictionary(other, 'DOMMatrix');
      return makeMatrix(state.m, state.is2D);
    }

    static fromFloat32Array(array32) {
      if (!(array32 instanceof Float32Array)) {
        throw new TypeError("Failed to execute 'fromFloat32Array' on 'DOMMatrix': parameter 1 is not of type 'Float32Array'.");
      }
      return makeMatrix(sequenceFromTypedArray(array32, 'fromFloat32Array'), array32.length === 6);
    }

    static fromFloat64Array(array64) {
      if (!(array64 instanceof Float64Array)) {
        throw new TypeError("Failed to execute 'fromFloat64Array' on 'DOMMatrix': parameter 1 is not of type 'Float64Array'.");
      }
      return makeMatrix(sequenceFromTypedArray(array64, 'fromFloat64Array'), array64.length === 6);
    }
  }

  class DOMMatrix extends DOMMatrixReadOnly {
    translateSelf(tx, ty, tz) {
      const state = matrixState(this);
      state.m = multiply(translation(toNumber(tx, 0), toNumber(ty, 0), toNumber(tz, 0)), state.m);
      state.is2D = state.is2D && is2DMatrix(state.m);
      return this;
    }

    scaleSelf(sx, sy, sz, ox, oy, oz) {
      const state = matrixState(this);
      const scaleX = toNumber(sx, 1);
      const scaleY = sy === undefined ? scaleX : Number(sy);
      state.m = multiply(scaling(scaleX, scaleY, toNumber(sz, 1), toNumber(ox, 0), toNumber(oy, 0), toNumber(oz, 0)), state.m);
      state.is2D = state.is2D && is2DMatrix(state.m);
      return this;
    }

    rotateSelf(rx, ry, rz) {
      const state = matrixState(this);
      let rotation;
      if (arguments.length <= 1) {
        rotation = rotationZ(toRadians(toNumber(rx, 0)));
      } else {
        const x = toNumber(rx, 0), y = toNumber(ry, 0), z = toNumber(rz, 0);
        rotation = (x === 0 && y === 0) ? rotationZ(toRadians(z)) : rotation3D(x, y, z);
      }
      state.m = multiply(rotation, state.m);
      state.is2D = state.is2D && is2DMatrix(state.m);
      return this;
    }

    rotateAxisAngleSelf(x, y, z, angle) {
      const state = matrixState(this);
      const ax = toNumber(x, 0), ay = toNumber(y, 0), az = toNumber(z, 0);
      const radians = toRadians(toNumber(angle, 0));
      let rotation = IDENTITY.slice();
      const length = Math.sqrt(ax * ax + ay * ay + az * az);
      if (length > 0) {
        if (ax === 0 && ay === 0) {
          rotation = rotationZ(az < 0 ? -radians : radians);
        } else {
          const nx = ax / length, ny = ay / length, nz = az / length;
          const s = Math.sin(radians), c = Math.cos(radians), t = 1 - c;
          rotation = [
            t * nx * nx + c, t * nx * ny + nz * s, t * nx * nz - ny * s, 0,
            t * nx * ny - nz * s, t * ny * ny + c, t * ny * nz + nx * s, 0,
            t * nx * nz + ny * s, t * ny * nz - nx * s, t * nz * nz + c, 0,
            0, 0, 0, 1
          ];
        }
      }
      state.m = multiply(rotation, state.m);
      state.is2D = state.is2D && is2DMatrix(state.m);
      return this;
    }

    skewXSelf(angle) {
      const state = matrixState(this);
      state.m = multiply(skew(toRadians(toNumber(angle, 0)), 0), state.m);
      state.is2D = state.is2D && is2DMatrix(state.m);
      return this;
    }

    skewYSelf(angle) {
      const state = matrixState(this);
      state.m = multiply(skew(0, toRadians(toNumber(angle, 0))), state.m);
      state.is2D = state.is2D && is2DMatrix(state.m);
      return this;
    }

    multiplySelf(other) {
      const state = matrixState(this);
      const otherState = matrixFromValue(other, 'multiplySelf', 'DOMMatrix');
      state.m = multiply(otherState.m, state.m);
      state.is2D = state.is2D && otherState.is2D;
      return this;
    }

    preMultiplySelf(other) {
      const state = matrixState(this);
      const otherState = matrixFromValue(other, 'preMultiplySelf', 'DOMMatrix');
      state.m = multiply(state.m, otherState.m);
      state.is2D = otherState.is2D && state.is2D;
      return this;
    }

    invertSelf() {
      const state = matrixState(this);
      state.m = invert(state.m);
      state.is2D = state.is2D && is2DMatrix(state.m);
      return this;
    }

    setMatrixValue(value) {
      const state = matrixState(this);
      const next = matrixFromInit(String(value), 'DOMMatrix');
      state.m = next.m;
      state.is2D = next.is2D;
    }
  }

  for (let index = 0; index < 16; index++) {
    const name = 'm' + (Math.floor(index / 4) + 1) + (index % 4 + 1);
    Object.defineProperty(DOMMatrixReadOnly.prototype, name, {
      get() { return matrixState(this).m[index]; },
      enumerable: true,
      configurable: true
    });
    Object.defineProperty(DOMMatrix.prototype, name, {
      get() { return matrixState(this).m[index]; },
      set(value) {
        const state = matrixState(this);
        state.m[index] = Number(value);
        state.is2D = state.is2D && is2DMatrix(state.m);
      },
      enumerable: true,
      configurable: true
    });
  }

  for (let i = 0; i < ALIASES.length; i++) {
    const alias = ALIASES[i][0], index = ALIASES[i][1];
    Object.defineProperty(DOMMatrixReadOnly.prototype, alias, {
      get() { return matrixState(this).m[index]; },
      enumerable: true,
      configurable: true
    });
    Object.defineProperty(DOMMatrix.prototype, alias, {
      get() { return matrixState(this).m[index]; },
      set(value) {
        const state = matrixState(this);
        state.m[index] = Number(value);
        state.is2D = state.is2D && is2DMatrix(state.m);
      },
      enumerable: true,
      configurable: true
    });
  }

  class DOMPointReadOnly {
    constructor(x, y, z, w) {
      Object.defineProperty(this, POINT_SLOT, {
        value: { x: toNumber(x, 0), y: toNumber(y, 0), z: toNumber(z, 0), w: toNumber(w, 1) }
      });
    }

    get x() { return pointState(this).x; }
    get y() { return pointState(this).y; }
    get z() { return pointState(this).z; }
    get w() { return pointState(this).w; }

    matrixTransform(matrix) {
      const m = matrixFromValue(matrix, 'matrixTransform', 'DOMPointReadOnly').m;
      const p = pointState(this);
      return new DOMPoint(
        m[0] * p.x + m[4] * p.y + m[8] * p.z + m[12] * p.w,
        m[1] * p.x + m[5] * p.y + m[9] * p.z + m[13] * p.w,
        m[2] * p.x + m[6] * p.y + m[10] * p.z + m[14] * p.w,
        m[3] * p.x + m[7] * p.y + m[11] * p.z + m[15] * p.w
      );
    }

    toJSON() {
      const p = pointState(this);
      return { x: p.x, y: p.y, z: p.z, w: p.w };
    }

    static fromPoint(point) {
      if (point instanceof DOMPointReadOnly) {
        const p = pointState(point);
        return new DOMPoint(p.x, p.y, p.z, p.w);
      }
      if (point === undefined || point === null) return new DOMPoint();
      if (typeof point !== 'object') {
        throw new TypeError("Failed to execute 'fromPoint' on 'DOMPoint': The provided value is not of type 'DOMPointInit'.");
      }
      return new DOMPoint(
        toNumber(point.x, 0),
        toNumber(point.y, 0),
        toNumber(point.z, 0),
        toNumber(point.w, 1)
      );
    }
  }

  class DOMPoint extends DOMPointReadOnly {}

  for (let i = 0; i < 4; i++) {
    const key = ['x', 'y', 'z', 'w'][i];
    Object.defineProperty(DOMPoint.prototype, key, {
      get() { return pointState(this)[key]; },
      set(value) { pointState(this)[key] = Number(value); },
      enumerable: true,
      configurable: true
    });
  }

  class DOMQuad {
    constructor(p1, p2, p3, p4) {
      Object.defineProperty(this, QUAD_SLOT, {
        value: [DOMPoint.fromPoint(p1), DOMPoint.fromPoint(p2), DOMPoint.fromPoint(p3), DOMPoint.fromPoint(p4)]
      });
    }

    get p1() { return quadState(this)[0]; }
    get p2() { return quadState(this)[1]; }
    get p3() { return quadState(this)[2]; }
    get p4() { return quadState(this)[3]; }

    getBounds() {
      const points = quadState(this);
      let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
      for (let i = 0; i < points.length; i++) {
        const point = points[i];
        minX = Math.min(minX, point.x);
        minY = Math.min(minY, point.y);
        maxX = Math.max(maxX, point.x);
        maxY = Math.max(maxY, point.y);
      }
      return new DOMRect(minX, minY, maxX - minX, maxY - minY);
    }

    toJSON() {
      const points = quadState(this);
      return { p1: points[0].toJSON(), p2: points[1].toJSON(), p3: points[2].toJSON(), p4: points[3].toJSON() };
    }

    static fromRect(rect) {
      const source = (rect === undefined || rect === null) ? {} : rect;
      const x = toNumber(source.x, 0), y = toNumber(source.y, 0);
      const width = toNumber(source.width, 0), height = toNumber(source.height, 0);
      return new DOMQuad({ x: x, y: y }, { x: x + width, y: y }, { x: x + width, y: y + height }, { x: x, y: y + height });
    }

    static fromQuad(quad) {
      const source = (quad === undefined || quad === null) ? {} : quad;
      return new DOMQuad(source.p1, source.p2, source.p3, source.p4);
    }
  }

  window.DOMMatrixReadOnly = DOMMatrixReadOnly;
  window.DOMMatrix = DOMMatrix;
  window.DOMPointReadOnly = DOMPointReadOnly;
  window.DOMPoint = DOMPoint;
  window.DOMQuad = DOMQuad;
})();
`
