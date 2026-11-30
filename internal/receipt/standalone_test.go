package receipt

import (
	"os/exec"
	"strings"
	"testing"
)

// Central copies this package (and internal/money) to draw the Receipt
// Designer's live receipt with the same code (make receipt-renderer), so it
// may only depend on the standard library, golang.org/x/image, x/text and
// kashi-pos/internal/money: never the database or the app.
func TestReceiptRendererBuildsAlone(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go toolchain")
	}
	out, err := exec.Command(goBin, "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for _, dep := range strings.Fields(string(out)) {
		switch {
		case dep == "kashi-pos/internal/receipt", dep == "kashi-pos/internal/money":
		case strings.HasPrefix(dep, "golang.org/x/image/"), strings.HasPrefix(dep, "golang.org/x/text/"):
		default:
			t.Errorf("the receipt renderer depends on %s; central can't build that", dep)
		}
	}
}
