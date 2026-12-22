// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !windows && !js

package datetime

import (
	"bytes"
	"os"
)

func systemZoneName() string {
	if target, err := os.Readlink("/etc/localtime"); err == nil {
		if name := zoneNameFromPath(target); name != "" {
			if id, _, _, ok := LoadZone(name); ok {
				return id
			}
		}
	}
	data, err := os.ReadFile("/etc/timezone")
	if err != nil {
		return ""
	}
	return parseEtcTimezone(data)
}

// parseEtcTimezone parses the contents of /etc/timezone and returns its canonical IANA
// identifier when recognized, or an empty string.
func parseEtcTimezone(data []byte) string {
	name := string(bytes.Trim(data, " \t\r\n"))
	if id, _, _, ok := LoadZone(name); ok {
		return id
	}
	return ""
}
