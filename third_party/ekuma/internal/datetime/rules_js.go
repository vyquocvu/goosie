// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package datetime

import (
	"cmp"
	"strings"
	"syscall/js"
	"time"
)

// intlZone holds the rules of a zone identified by the JavaScript host.
type intlZone struct {
	locationZone
}

func (z intlZone) Offset(t float64) (float64, string) {
	off, _ := z.locationZone.Offset(t)
	// Wasm Date strings omit the zone abbreviation.
	return off, ""
}

func isJSRecoverable(r any) bool {
	switch r.(type) {
	case js.Error, *js.ValueError:
		return true
	}
	return false
}

// hostZoneID resolves name through Intl.DateTimeFormat, or the host's default zone if name is empty.
func hostZoneID(name string) (id string) {
	intl := js.Global().Get("Intl")
	if intl.Type() != js.TypeObject {
		return ""
	}
	f := intl.Get("DateTimeFormat")
	if f.Type() != js.TypeFunction {
		return ""
	}
	opts := map[string]any{}
	if name != "" {
		opts["timeZone"] = name
	}
	// Intl.DateTimeFormat throws for an unrecognized identifier.
	defer func() {
		if r := recover(); r != nil {
			if !isJSRecoverable(r) {
				panic(r)
			}
			id = ""
		}
	}()
	v := f.New("en-US", opts).Call("resolvedOptions").Get("timeZone")
	if v.Type() != js.TypeString {
		return ""
	}
	return v.String()
}

// findZone looks an allowlisted IANA identifier id up in the time zones of the JavaScript host.
func findZone(id string) loadedZone {
	hostID := hostZoneID(id)
	if hostID == "" || hostID == "Local" {
		return loadedZone{}
	}
	// ICU may map an IANA link to a fixed offset with different historical rules.
	primary, link := zoneLinks[id]
	if !link {
		primary = id
		if _, known := lookupZoneTab(id); !known {
			// The host may also supply aliases absent from the IANA tables.
			primary = cmp.Or(zoneLinks[hostID], hostID)
		}
	}
	loc, err := time.LoadLocation(primary)
	if err != nil && id != primary {
		loc, err = time.LoadLocation(id)
	}
	if err != nil && hostID != primary && hostID != id {
		loc, err = time.LoadLocation(hostID)
	}
	if err != nil {
		return loadedZone{}
	}
	return loadedZone{
		id:      id,
		primary: primaryOfUTC(primary),
		zone: intlZone{
			locationZone: locationZone{
				loc: loc,
			},
		},
		ok: true,
	}
}

// addPlatformZoneIDs adds the time zone identifiers reported by the JavaScript host's
// Intl.supportedValuesOf("timeZone") to ids.
func addPlatformZoneIDs(ids map[string]string) {
	defer func() {
		if r := recover(); r != nil {
			if !isJSRecoverable(r) {
				panic(r)
			}
		}
	}()
	intl := js.Global().Get("Intl")
	if intl.Type() != js.TypeObject {
		return
	}
	// Reflect.get turns a throwing accessor into a recoverable syscall/js call.
	supported := js.Global().Get("Reflect").Call("get", intl, "supportedValuesOf")
	if supported.Type() != js.TypeFunction {
		return
	}
	list := supported.Call("call", intl, "timeZone")
	for i := range list.Length() {
		id := list.Index(i).String()
		key := strings.ToLower(id)
		if _, ok := ids[key]; !ok {
			ids[key] = id
		}
	}
}

// localZoneName returns the IANA time zone identifier of time.Local, which is not the
// zone of the host on GOOS=js.
func localZoneName() string {
	return "UTC"
}

func platformZoneName(tz TimeZone) string {
	switch z := tz.(type) {
	case intlZone:
		return z.loc.String()
	case jsZone:
		return z.id
	}
	return ""
}
