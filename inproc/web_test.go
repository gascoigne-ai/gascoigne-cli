package inproc

import (
	"strings"
	"testing"
)

// Hosts built before the web optimizers merged still pass their old ids.
func TestOldWebOptions(t *testing.T) {
	options := opts(t)
	options.Config += "optimizers:\n  websearch: { max_links: 3 }\n"
	options.Set = []string{"optimizers.html.links=false"}
	options.Disable = []string{"aria"}
	data, err := ConfigYAML(options)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "max_links: 3") {
		t.Errorf("old key not merged:\n%s", data)
	}
	engine, err := New(t.Context(), options)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	options.Disable, options.Only = nil, []string{"http", "html"}
	if _, _, err := resolve(options); err != nil {
		t.Fatal(err)
	}
}
