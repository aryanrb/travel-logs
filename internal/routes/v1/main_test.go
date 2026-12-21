package v1

import (
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

// Every allowlist key must match a route registered by Load, using the
// template echo reports from c.Path().
func TestSuspendedWritesMatchRoutes(t *testing.T) {
	e := echo.New()
	Load(e.Group(Prefix))
	have := map[string]bool{}
	for _, r := range e.Routes() {
		have[r.Method+" "+r.Path] = true
	}
	for k := range suspendedWrites {
		if k == "POST "+Prefix+"/me/appeal" {
			continue // added by the appeals task
		}
		if !have[k] {
			t.Errorf("allowlist key %q matches no route", k)
		}
	}
	if !strings.HasPrefix(Prefix, "/") {
		t.Fatal("bad prefix")
	}
}
