package css_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
)

func TestUnterminatedQuotedSelectorDoesNotPanic(t *testing.T) {
	sheets := []string{
		`:not('\)'){`,
		`x:not('\`,
		`x[data-a='\`,
		`x:is("\\`,
		`x:not('\)'){a{b:c}`,
	}
	for _, sheet := range sheets {
		if got := css.ParseForViewport(sheet, 1440); got == nil {
			t.Fatalf("ParseForViewport(%q) returned nil", sheet)
		}
	}
}
