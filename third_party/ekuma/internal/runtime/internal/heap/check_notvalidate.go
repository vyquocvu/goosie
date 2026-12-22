// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !ekumavalidate

package heap

// ValidateExec says whether the interpreter checks the code that it runs, as check_validate.go
// describes.
const ValidateExec = false

func CheckValue(v Value) {}

func (r *RealmPart) checkArrayIteration() {}

func RealmCheckNoIteratorReturn(r *RealmPart) {}

func RealmCheckPlainArrayIteration(r *RealmPart, _ *Object) {}

// CheckStringInvariants is a no-op outside the ekumavalidate build.
func CheckStringInvariants(Value) {}

// ObjectCheckArrayInvariants is a no-op outside the ekumavalidate build.
func ObjectCheckArrayInvariants(_ *Object) {}

func (r *RealmPart) checkUnmodifiedRegExp(*Object) {}

func (r *RealmPart) checkRegExpShape(*Object) {}

func (s *Shape) checkEnumerable() {}

func (c *sparseIndexCache) checkSparseIndices(*Shape) {}

func (r *RealmPart) checkArrayProtoPlain() {}
