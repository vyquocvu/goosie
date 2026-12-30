package browser

import "github.com/vyquocvu/goosie/internal/frame"

type PDFPaintResult struct {
	Layer      *frame.Layer
	DocHeight  int32
	Background frame.Color
	Session    any
	FinalURL   string
	Err        error
}

func ExecutePDFBranch(isAttachment bool, isPDF func() bool, render func() (string, bool), paint func(html string) PDFPaintResult) (PDFPaintResult, bool) {
	if isAttachment || !isPDF() {
		return PDFPaintResult{}, false
	}
	html, ok := render()
	if !ok {
		return PDFPaintResult{}, false
	}
	return paint(html), true
}
