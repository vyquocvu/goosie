package dom

import (
	"testing"
)

func TestUTF16Length(t *testing.T) {
	if got := UTF16Length("abc"); got != 3 {
		t.Errorf("UTF16Length(abc) = %d, want 3", got)
	}
	// Test surrogate pair
	if got := UTF16Length("𝌆"); got != 2 {
		t.Errorf("UTF16Length(𝌆) = %d, want 2", got)
	}
}
