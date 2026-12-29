package style

import (
	"math"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
)

const maxVarSubstitutions = 4096

type varExpander struct {
	custom     map[string]string
	registered map[string]dom.PropertyDefinition
	done       map[string]string
	visiting   map[string]bool
	budget     int
	failed     bool
}

func expanderFor(custom map[string]string, normal, important []cascadeEntry, registered map[string]dom.PropertyDefinition) *varExpander {
	for _, es := range [][]cascadeEntry{normal, important} {
		for _, e := range es {
			if hasSubstitution(e.decl.Value) {
				return newVarExpander(custom, registered)
			}
		}
	}
	return nil
}

func hasSubstitution(value string) bool {
	return strings.Contains(value, "var(") || strings.Contains(value, "env(")
}

func envValue(name string) (string, bool) {
	switch strings.ToLower(name) {
	case "safe-area-inset-top", "safe-area-inset-right", "safe-area-inset-bottom", "safe-area-inset-left":
		return "0px", true
	}
	return "", false
}

func newVarExpander(custom map[string]string, registered map[string]dom.PropertyDefinition) *varExpander {
	return &varExpander{custom: custom, registered: registered, budget: maxVarSubstitutions}
}

func (e *varExpander) expand(value string) string {
	for e.budget > 0 {
		vi := strings.Index(value, "var(")
		ei := strings.Index(value, "env(")
		i := vi
		isEnv := false
		if i < 0 || (ei >= 0 && ei < i) {
			i, isEnv = ei, ei >= 0
		}
		if i < 0 {
			return value
		}
		paren := 1
		j := i + 4
		for j < len(value) {
			switch value[j] {
			case '(':
				paren++
			case ')':
				paren--
			}
			if paren == 0 {
				break
			}
			j++
		}
		if paren != 0 {
			e.failed = true
			return value[:i]
		}
		e.budget--
		inner := value[i+4 : j]
		repl := ""
		name, fallback, hasFallback := inner, "", false
		if comma := strings.IndexByte(inner, ','); comma >= 0 {
			name, fallback, hasFallback = strings.TrimSpace(inner[:comma]), strings.TrimSpace(inner[comma+1:]), true
		} else {
			name = strings.TrimSpace(name)
		}
		var ok bool
		if isEnv {
			repl, ok = envValue(name)
		} else {
			repl, ok = e.resolve(name)
		}
		if !ok {
			if hasFallback {
				repl = e.expand(fallback)
			} else {
				e.failed = true
			}
		}
		value = value[:i] + repl + value[j+1:]
	}
	return value
}

const varInvalid = "\x00cycle"

func (e *varExpander) resolve(name string) (string, bool) {
	if e.done == nil {
		e.done = make(map[string]string)
		e.visiting = make(map[string]bool)
	}
	if v, ok := e.done[name]; ok {
		return v, v != varInvalid
	}
	raw, ok := e.custom[name]
	if !ok {
		if e.registered != nil {
			if reg, rok := e.registered[name]; rok && reg.InitialValue != "" {
				return reg.InitialValue, true
			}
		}
		return "", false
	}
	if strings.TrimSpace(raw) == "initial" {
		e.done[name] = varInvalid
		return "", false
	}
	if e.visiting[name] {
		e.done[name] = varInvalid
		return "", false
	}
	e.visiting[name] = true
	prevFailed := e.failed
	e.failed = false
	v := e.expand(raw)
	hadFailure := e.failed
	e.failed = prevFailed
	delete(e.visiting, name)
	if existing, bad := e.done[name]; bad && existing == varInvalid {
		return "", false
	}
	if hadFailure {
		e.done[name] = varInvalid
		return "", false
	}
	e.done[name] = v
	return v, true
}

func clampFontSize(f float32) float32 {
	if !(f >= 0) {
		return 0
	}
	if f > 4096 {
		return 4096
	}
	return f
}

func mathScriptLevelScale(level int, scales MathScriptScales, hasScales bool) float64 {
	switch {
	case level <= 0:
		return math.Pow(0.71, float64(level))
	case level == 1:
		if hasScales && scales.Script > 0 {
			return float64(scales.Script)
		}
		return 0.71
	case level == 2:
		if hasScales && scales.ScriptScript > 0 {
			return float64(scales.ScriptScript)
		}
		return 0.71 * 0.71
	default:
		return mathScriptLevelScale(2, scales, hasScales) * math.Pow(0.71, float64(level-2))
	}
}

func clampOpacity(f float64) float32 {
	if f < 0 {
		return 0
	}
	if f > 1 {
		return 1
	}
	return float32(f)
}
