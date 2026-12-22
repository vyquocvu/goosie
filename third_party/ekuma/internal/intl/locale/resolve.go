// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package locale

import (
	"slices"

	"github.com/hajimehoshi/ekuma/internal/localetag"
	"github.com/hajimehoshi/ekuma/internal/poll"
)

// ExtensionKey is a relevant extension key of a service constructor for ResolveLocale.
type ExtensionKey struct {
	// Key is the key of the Unicode locale extension, such as "nu".
	Key string
	// Option is the value of the option for the key, when HasOption is true.
	Option    string
	HasOption bool
	// OptionNull makes the option null, which is an empty string in Values.
	OptionNull bool
	// Values returns the values that the available locale l supports for the key, the
	// default first.
	Values func(l string) []string
	// ValuesWithResolved, when non-nil, is called instead of Values with the already-resolved
	// values of earlier keys.
	ValuesWithResolved func(l string, resolved []string) []string
}

// Resolution is the result of ResolveLocale.
type Resolution struct {
	// Locale is the [[Locale]] of the result: the available locale that matched, with the
	// keywords of the request that apply.
	Locale string
	// DataLocale is the CLDR locale whose data applies.
	DataLocale CLDR
	// Values are the resolved values of the keys, in the order of the keys.
	Values []string
}

// CanonicalizeUValue implements CanonicalizeUValue of ECMA-402.
func CanonicalizeUValue(poller poll.Poller, key, value string) string {
	return canonicalValue(key, localetag.Lower(poller, value))
}

// ResolveLocale resolves the requested canonical tags and extension keys using best fit or
// lookup, calling poller periodically over long lists or tags.
func ResolveLocale(poller poll.Poller, requested []string, defaultLocale string, bestFit bool, keys []ExtensionKey) Resolution {
	found, request := allLocales.Match(poller, requested, defaultLocale, bestFit)
	r := Resolution{
		DataLocale: DataLocale(found),
	}
	var supported []Keyword
	for _, k := range keys {
		var values []string
		if k.ValuesWithResolved != nil {
			values = k.ValuesWithResolved(found, r.Values)
		} else {
			values = k.Values(found)
		}
		value := values[0]
		var keyword *Keyword
		if v, ok := request.Keyword(k.Key); ok {
			switch {
			case v != "":
				if idx := slices.Index(values, v); idx >= 0 {
					canon := values[idx]
					value = canon
					keyword = &Keyword{
						Key:   k.Key,
						Value: canon,
					}
				}
			case v == "" && slices.Contains(values, "true"):
				value = "true"
				keyword = &Keyword{
					Key: k.Key,
				}
			}
		}
		if k.HasOption {
			var o string
			if !k.OptionNull {
				o = CanonicalizeUValue(poller, k.Key, k.Option)
				if o == "" {
					o = "true"
				}
			}
			if idx := slices.Index(values, o); o != value && idx >= 0 {
				value = values[idx]
				keyword = nil
			}
		}
		if keyword != nil {
			supported = append(supported, *keyword)
		}
		r.Values = append(r.Values, value)
	}
	if len(supported) > 0 {
		if t, ok := Parse(poller, found); ok {
			t.HasUnicode = true
			t.Keywords = supported
			found = t.Canonicalize(poller).String(poller)
		}
	}
	r.Locale = found
	return r
}
