package main

import (
	"errors"
	"fmt"
	"strings"
)

const programLabel = "goosie: "

func programErrorLine(err error) string {
	msg := err.Error()
	for strings.HasPrefix(msg, programLabel) {
		msg = strings.TrimPrefix(msg, programLabel)
	}
	return programLabel + msg
}

var errScreenshotDownload = errors.New("screenshot response routed to downloader")

type screenshotDownloadError struct{ dd downloadDone }

func (e screenshotDownloadError) Error() string {
	return fmt.Sprintf("goosie: no screenshot for %s: the response was routed to the downloader (%s), saved to %s; nothing to paint", e.dd.url, e.dd.trigger(), e.dd.path)
}

func (e screenshotDownloadError) Unwrap() error { return errScreenshotDownload }

func exitCodeFor(err error) int {
	switch {
	case errors.Is(err, errUsage):
		return 2
	case errors.Is(err, errScreenshotDownload):
		return 3
	default:
		return 1
	}
}
