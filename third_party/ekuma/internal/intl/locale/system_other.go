// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !android && !darwin && !js && !linux && !windows

package locale

func systemLocale() string { return "" }
