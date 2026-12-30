package browser

import (
	"context"
	"errors"
)

type NavErrorKind uint8

const (
	NavErrorOther NavErrorKind = iota
	NavErrorDownloadCanceled
	NavErrorCanceled
	NavErrorInternalBlocked
	NavErrorSchemeBlocked
)

func ClassifyNavError(err error) NavErrorKind {
	switch {
	case errors.Is(err, ErrDownloadSaveCanceled):
		return NavErrorDownloadCanceled
	case errors.Is(err, context.Canceled):
		return NavErrorCanceled
	case errors.Is(err, ErrInternalNavigationFromContent):
		return NavErrorInternalBlocked
	case errors.Is(err, ErrNavigationSchemeFromContent):
		return NavErrorSchemeBlocked
	default:
		return NavErrorOther
	}
}

func NavErrorSuppressesURLUpdate(kind NavErrorKind) bool {
	return kind == NavErrorInternalBlocked || kind == NavErrorSchemeBlocked
}
