package pdf

import (
	"testing"
)

func TestIsPDFDetection(t *testing.T) {
	if !IsPDF([]byte("%PDF-1.4..."), "", "") {
		t.Error("expected IsPDF to return true for %PDF- header")
	}
	if !IsPDF([]byte("not a pdf"), "application/pdf", "") {
		t.Error("expected IsPDF to return true for application/pdf content type")
	}
	if !IsPDF([]byte("not a pdf"), "", "https://example.com/doc.pdf") {
		t.Error("expected IsPDF to return true for .pdf extension in URL")
	}
	if IsPDF([]byte("not a pdf"), "text/html", "https://example.com/doc.html") {
		t.Error("expected IsPDF to return false for regular HTML page")
	}
}
