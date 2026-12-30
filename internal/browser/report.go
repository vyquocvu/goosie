package browser

import (
	"fmt"
	"io"
)

func ReportScriptErrors(w io.Writer, rawURL string, total, count int, first string) {
	if total == 0 || count == 0 {
		return
	}
	fmt.Fprintf(w, "goosie: %d uncaught script error(s) in %s; first: %s\n",
		total, rawURL, first)
}

func ReportRefusedDocument(w io.Writer, rawURL string, statusCode, bodyLen int) {
	fmt.Fprintf(w, "goosie: the source refused %s with HTTP %d; rendered %d bytes of that refusal, not the page\n",
		rawURL, statusCode, bodyLen)
}
