package jsonx

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTableFlattensNestedObjects(t *testing.T) {
	var items []any
	for i := range 6 {
		// Subtrees differ per item in one leaf each: whole subtrees cannot
		// hoist, their equal leaves can once flattened.
		items = append(items, map[string]any{
			"name":  "svc-" + string(rune('a'+i)),
			"owner": map[string]any{"team": "platform", "oncall": "pager-" + string(rune('1'+i)), "region": "eu-west-1"},
			"spec":  map[string]any{"replicas": json.Number(string(rune('1' + i))), "image": "registry.example/app:1.4.2"},
		})
	}
	c := &crusher{cfg: Default()}
	tbl, ok := c.table(items)
	if !ok {
		t.Fatal("no table")
	}
	out, _ := json.Marshal(tbl)
	got := string(out)
	for _, want := range []string{`"owner.team":"platform"`, `"spec.image":"registry.example/app:1.4.2"`} {
		if !strings.Contains(got, want) {
			t.Errorf("nested leaves equal in every item should hoist into _same: want %s in\n%s", want, got)
		}
	}
	if strings.Contains(got, `{"oncall"`) {
		t.Errorf("nested objects repeated per row:\n%s", got)
	}
}

func TestTableKeepsNestedWhenFlatIsLarger(t *testing.T) {
	var items []any
	for i := range 4 {
		// Every nested value differs: flat columns only add long dotted names.
		items = append(items, map[string]any{"id": json.Number(string(rune('1' + i))), "meta": map[string]any{"x": string(rune('a' + i))}})
	}
	c := &crusher{cfg: Default()}
	plain, _ := c.plainTable(items)
	tbl, _ := c.table(items)
	if size(tbl) > size(plain) {
		t.Fatalf("picked the larger table: %d > %d", size(tbl), size(plain))
	}
}

func TestTableLeavesArrayItemsAlone(t *testing.T) {
	var items []any
	for i := range 40 {
		items = append(items, map[string]any{"id": json.Number(strings.Repeat("1", i%5+1)), "name": "item-" + strings.Repeat("x", 10) + string(rune('a'+i%26))})
	}
	items = append(items, []any{"a", "b"})
	c := &crusher{cfg: Default()}
	if tbl, ok := c.table(items); ok {
		t.Fatalf("an array item would read as a row: %v", tbl)
	}
}

func TestTableSparseColumnsLastAndTrailingNullsTrimmed(t *testing.T) {
	var items []any
	for i := range 6 {
		items = append(items, map[string]any{"id": json.Number(string(rune('1' + i))), "name": "n-" + string(rune('a'+i))})
	}
	items[3].(map[string]any)["err"] = "E1"
	items[3].(map[string]any)["val"] = json.Number("7")
	items[5].(map[string]any)["val"] = json.Number("9")
	c := &crusher{cfg: Default()}
	tbl, ok := c.table(items)
	if !ok {
		t.Fatal("no table")
	}
	out, _ := json.Marshal(tbl)
	want := `{"_cols":["id","name","val","err"],"_rows":[[1,"n-a"],[2,"n-b"],[3,"n-c"],[4,"n-d",7,"E1"],[5,"n-e"],[6,"n-f",9]]}`
	if string(out) != want {
		t.Errorf("sparse columns go last, rows end at their last value:\n got %s\nwant %s", out, want)
	}
}

func TestTabulateMapFlattensNested(t *testing.T) {
	object := map[string]any{}
	for i := range 6 {
		object["svc-"+string(rune('a'+i))] = map[string]any{
			"owner": map[string]any{"team": "platform", "oncall": "pager-" + string(rune('1'+i)), "region": "eu-west-1"},
			"spec":  map[string]any{"replicas": json.Number(string(rune('1' + i))), "image": "registry.example/app:1.4.2"},
		}
	}
	c := &crusher{cfg: Default()}
	out, _ := json.Marshal(c.tabulateMap(object))
	got := string(out)
	for _, want := range []string{`"owner.team":"platform"`, `"spec.image":"registry.example/app:1.4.2"`, `"_key"`} {
		if !strings.Contains(got, want) {
			t.Errorf("map values should flatten to dotted columns: want %s in\n%s", want, got)
		}
	}
	if strings.Contains(got, `{"oncall"`) {
		t.Errorf("nested objects repeated per row:\n%s", got)
	}
}

func TestTabulateMapKeepsObjectWhenTableIsLarger(t *testing.T) {
	object := map[string]any{
		"a": map[string]any{"x": json.Number("1")},
		"b": map[string]any{"x": json.Number("2")},
		"c": map[string]any{"x": json.Number("3")},
	}
	c := &crusher{cfg: Default()}
	out, _ := json.Marshal(c.tabulateMap(object))
	if got := string(out); strings.Contains(got, "_cols") {
		t.Errorf("table is larger than the object, keep the object:\n%s", got)
	}
}
