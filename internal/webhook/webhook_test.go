package webhook

import (
	"strings"
	"testing"
)

func TestLoggedAddressHasNoKey(t *testing.T) {
	if got := host("https://hooks.example.test/services/SECRET?k=SECRET"); got != "hooks.example.test" || strings.Contains(got, "SECRET") {
		t.Fatal(got)
	}
}
