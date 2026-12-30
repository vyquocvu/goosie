package browser

import "github.com/vyquocvu/goosie/internal/net"

func PromoteStreamAttachment(shouldDownload, isAttachment, streamIsPDF bool) bool {
	return shouldDownload && !isAttachment && !streamIsPDF
}

func StreamContentTooLarge(contentLength int64) bool {
	return contentLength > net.MaxResponseBytes
}

func BodyTooLarge(bodyLen int) bool {
	return int64(bodyLen) > net.MaxResponseBytes
}
