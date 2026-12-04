package configs

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// webType is the optimizer the four web optimizers merged into.
const webType = "web"

// webKeys maps each retired optimizer type to the key of webType its settings
// moved under.
var webKeys = map[string]string{"html": "html", "http": "http", "aria": "aria", "websearch": "search"}

// webID is the id that replaced a retired optimizer id (type or type/name),
// and the key its settings moved to.
func webID(id string) (newID, key string, retired bool) {
	typ, name, named := strings.Cut(id, "/")
	key, retired = webKeys[typ]
	if !retired {
		return id, "", false
	}
	if named {
		return webType + "/" + name, key, true
	}
	return webType, key, true
}

func isWeb(id string) bool {
	typ, _, _ := strings.Cut(id, "/")
	return typ == webType
}

// Migrate moves the retired optimizer ids of one config layer, given as its
// top-level mapping, to the web optimizer: their settings and every chain
// that lists them. It reports each change; a current config has none.
func Migrate(root *yaml.Node) (renamed []string, err error) {
	renamed, err = migrateSettings(child(root, "optimizers"))
	if err != nil {
		return nil, err
	}
	for _, chain := range chains(root) {
		change, err := migrateChain(chain)
		if err != nil {
			return nil, err
		}
		if change != "" {
			renamed = append(renamed, change)
		}
	}
	return renamed, nil
}

// child is the value of key when node is a mapping that has it, else nil.
func child(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	if i := KeyIndex(node, key); i >= 0 {
		return node.Content[i+1]
	}
	return nil
}

// migrateSettings moves optimizers.<retired>[/name] to
// optimizers.web[/name].<key>; empty entries set nothing and are dropped.
func migrateSettings(optimizers *yaml.Node) (renamed []string, err error) {
	if optimizers == nil || optimizers.Kind != yaml.MappingNode {
		return nil, nil
	}
	var kept, retired []*yaml.Node
	for i := 0; i+1 < len(optimizers.Content); i += 2 {
		pair := optimizers.Content[i : i+2]
		if _, _, ok := webID(pair[0].Value); ok {
			retired = append(retired, pair...)
			continue
		}
		kept = append(kept, pair...)
	}
	optimizers.Content = kept
	for i := 0; i+1 < len(retired); i += 2 {
		old, settings := retired[i].Value, retired[i+1]
		id, key, _ := webID(old)
		if settings.Tag == "!!null" {
			renamed = append(renamed, fmt.Sprintf("optimizers.%s removed: it set nothing", old))
			continue
		}
		if err := put(entry(optimizers, id), key, settings); err != nil {
			return nil, fmt.Errorf("optimizers.%s: optimizers.%s.%s: %w; keep one of them", old, id, key, err)
		}
		renamed = append(renamed, fmt.Sprintf("optimizers.%s to optimizers.%s.%s", old, id, key))
	}
	return renamed, nil
}

// entry is the value of key in mapping node, added as an empty one if missing.
func entry(node *yaml.Node, key string) *yaml.Node {
	if value := child(node, key); value != nil {
		return value
	}
	value := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	node.Content = append(node.Content, scalar(key), value)
	return value
}

// put sets key of node, a mapping or empty, unless it is set already.
func put(node *yaml.Node, key string, value *yaml.Node) error {
	if node.Tag == "!!null" {
		*node = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	}
	if node.Kind != yaml.MappingNode {
		return errors.New("cannot be added to a value that is not a mapping")
	}
	i := KeyIndex(node, key)
	switch {
	case i < 0:
		node.Content = append(node.Content, scalar(key), value)
	case node.Content[i+1].Tag == "!!null":
		node.Content[i+1] = value
	default:
		return errors.New("is set too")
	}
	return nil
}

func scalar(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

// idList is one list of optimizer ids in a config and its dotted path.
type idList struct {
	path string
	node *yaml.Node
}

// chains are the places a config lists optimizer ids.
func chains(root *yaml.Node) []idList {
	out := routerChains("router", child(root, "router"))
	pipelines := child(root, "pipelines")
	if pipelines == nil || pipelines.Kind != yaml.MappingNode {
		return out
	}
	for i := 0; i+1 < len(pipelines.Content); i += 2 {
		path, pipeline := "pipelines."+pipelines.Content[i].Value, pipelines.Content[i+1]
		out = append(out, idList{path + ".optimizers", child(pipeline, "optimizers")})
		out = append(out, routerChains(path+".router", child(pipeline, "router"))...)
	}
	return out
}

func routerChains(path string, router *yaml.Node) []idList {
	out := []idList{{path + ".default", child(router, "default")}}
	routes := child(router, "routes")
	if routes == nil || routes.Kind != yaml.SequenceNode {
		return out
	}
	for i, route := range routes.Content {
		out = append(out, idList{fmt.Sprintf("%s.routes[%d].optimizers", path, i), child(route, "optimizers")})
	}
	return out
}

// migrateChain renames the retired ids of one list; the web optimizer then
// stands once, where the first of them was. A list that names no retired id
// is left as written.
func migrateChain(list idList) (renamed string, err error) {
	if list.node == nil || list.node.Kind != yaml.SequenceNode ||
		!slices.ContainsFunc(list.node.Content, func(item *yaml.Node) bool { _, _, ok := webID(item.Value); return ok }) {
		return "", nil
	}
	var kept []*yaml.Node
	var old []string
	web := ""
	for _, item := range list.node.Content {
		id, _, retired := webID(item.Value)
		if retired {
			old = append(old, item.Value)
			item.Value = id
		}
		switch {
		case !isWeb(id):
		case web == "":
			web = id
		case web == id:
			continue
		default:
			return "", fmt.Errorf("%s: its web optimizers become both %s and %s; define one optimizers.web/<name> with the settings and list only that", list.path, web, id)
		}
		kept = append(kept, item)
	}
	list.node.Content = kept
	return fmt.Sprintf("%s: %s to %s", list.path, strings.Join(old, ", "), web), nil
}

// MigrateOverrides renames retired optimizer ids in the per-run overrides:
// the paths of set assignments and the ids of only and disable.
func MigrateOverrides(set, only, disable []string) (newSet, newOnly, newDisable []string) {
	return migrateSets(set), migrateIDs(only), migrateIDs(disable)
}

func migrateSets(sets []string) []string {
	out := slices.Clone(sets)
	for i, assignment := range out {
		path, value, assigns := strings.Cut(assignment, "=")
		rest, optimizer := strings.CutPrefix(path, "optimizers.")
		if !assigns || !optimizer {
			continue
		}
		old, field, nested := strings.Cut(rest, ".")
		id, key, retired := webID(old)
		if !retired {
			continue
		}
		path = "optimizers." + id + "." + key
		if nested {
			path += "." + field
		}
		out[i] = path + "=" + value
	}
	return out
}

// migrateIDs renames retired ids; each web optimizer is listed once.
func migrateIDs(ids []string) []string {
	var out []string
	for _, old := range ids {
		id, _, _ := webID(old)
		if isWeb(id) && slices.Contains(out, id) {
			continue
		}
		out = append(out, id)
	}
	return out
}
