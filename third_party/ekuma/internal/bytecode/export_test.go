// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package bytecode

var (
	ErrExtra     = errExtra
	ErrHandler   = errHandler
	ErrIndex     = errIndex
	ErrOpcode    = errOpcode
	ErrPosition  = errPosition
	ErrRegister  = errRegister
	ErrSequence  = errSequence
	ErrSite      = errSite
	ErrTarget    = errTarget
	ErrValue     = errValue
	MayReadRange = mayReadRange
)

type (
	Operands        = operands
	ValidationError = validationError
)

const (
	OperandOptReg = operandOptReg
	OperandReg    = operandReg
	OperandUnused = operandUnused
)
