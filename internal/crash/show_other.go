//go:build !windows

package crash

import (
	"fmt"
	"os"
)

func show(title, text string) {
	fmt.Fprintf(os.Stderr, "%s\n%s\n", title, text)
}
