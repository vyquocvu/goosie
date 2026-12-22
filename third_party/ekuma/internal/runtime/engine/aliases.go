// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// These are the embedded types. An embedded type gives the field its name, and the fields must not
// be exported.
type (
	propertyObject = heap.PropertyObject
	realmPart      = heap.RealmPart
	space          = heap.Space
)
