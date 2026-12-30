package browser

import (
	"fmt"

	"github.com/vyquocvu/goosie/internal/net"
)

func CSPBlockedError(subject string) error {
	return fmt.Errorf("goosie: %s blocked by Content-Security-Policy", subject)
}

func StylesheetRefusedError(href, refused string) error {
	return fmt.Errorf("goosie: %s is served as %q, not as a style sheet", net.RedactURL(href), refused)
}
