// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !race && !ekumavalidate

package jstest

import "time"

const testTimeout = 5 * time.Second
