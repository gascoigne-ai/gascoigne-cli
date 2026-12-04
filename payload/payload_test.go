package payload

import "testing"

func TestKey(t *testing.T) {
	tests := []struct {
		attrs map[string]string
		want  string
	}{
		{nil, ""},
		{map[string]string{AttrCmd: "  git   status "}, "cmd:git status"},
		{map[string]string{AttrCmd: "cat x", AttrFile: "/a/x"}, "file:/a/x"},
		{map[string]string{AttrTool: "Read"}, "tool:Read"},
		{map[string]string{AttrURL: "https://x.io/a", AttrTool: "fetch"}, "url:https://x.io/a"},
	}
	for _, tt := range tests {
		p := &Payload{Attrs: tt.attrs}
		if got := p.Key(); got != tt.want {
			t.Errorf("Key(%v) = %q, want %q", tt.attrs, got, tt.want)
		}
	}
}

func TestCloneIsDeep(t *testing.T) {
	p := New(CmdOutput, "a")
	p.Set("k", "v")
	c := p.Clone()
	c.Blocks[0].Text = "b"
	c.Set("k", "w")
	if p.Text() != "a" || p.Attrs["k"] != "v" {
		t.Fatalf("clone mutated original: %+v", p)
	}
	if p.SameContent(c) {
		t.Fatal("SameContent = true after change")
	}
}

func TestText(t *testing.T) {
	p := &Payload{Blocks: []Block{{Kind: Message, Text: "a"}, {Kind: Message, Text: "b"}}}
	if got := p.Text(); got != "a\nb" {
		t.Fatalf("Text = %q", got)
	}
}

func TestRewrite(t *testing.T) {
	p := &Payload{Blocks: []Block{{Text: "a", Type: "x"}, {Text: "b", Type: "y"}, {Text: "c"}}}
	err := p.Rewrite(func(block Block) (string, error) { return block.Text + "!", nil }, "x", "z")
	if err != nil || p.Blocks[0].Text != "a!" || p.Blocks[1].Text != "b" || p.Blocks[2].Text != "c" {
		t.Fatalf("Rewrite = %+v, %v", p.Blocks, err)
	}
}

func TestFamily(t *testing.T) {
	tests := []struct{ typ, want string }{
		{"test/jest", "test"},
		{"pkg", "pkg"},
		{"", ""},
		{"a/b/c", "a"},
	}
	for _, tt := range tests {
		if got := Family(tt.typ); got != tt.want {
			t.Errorf("Family(%q) = %q, want %q", tt.typ, got, tt.want)
		}
	}
}

func TestRewriteFamily(t *testing.T) {
	p := &Payload{Blocks: []Block{{Text: "a", Type: "pkg/npm"}, {Text: "b", Type: "pkg"}, {Text: "c", Type: "pkgx/y"}, {Text: "d"}}}
	err := p.RewriteFamily(func(block Block) (string, error) { return block.Text + "!", nil }, "pkg")
	if err != nil || p.Blocks[0].Text != "a!" || p.Blocks[1].Text != "b!" || p.Blocks[2].Text != "c" || p.Blocks[3].Text != "d" {
		t.Fatalf("RewriteFamily = %+v, %v", p.Blocks, err)
	}
}
