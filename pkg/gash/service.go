package gash

import (
	"fmt"
	"strings"

	"github.com/mikefarah/yq/v4/pkg/yqlib"

	"goblin/pkg/notify"
)

// decodeServiceBody decodifica el bloque `service`. El cuerpo es YAML: yqlib
// hace el parsing real (valores con comas, #, : o comillas incluidas) y acá
// sólo se mapea el nodo al struct de notify.
func decodeServiceBody(name, body string) (notify.Service, error) {
	body = dedentYAML(body)
	if strings.TrimSpace(body) == "" {
		return notify.Service{}, fmt.Errorf("service %s: cuerpo vacío", name)
	}
	if legacyServiceBody(body) {
		return notify.Service{}, fmt.Errorf("service %s: sintaxis vieja; el cuerpo ahora es YAML, por ejemplo:\n"+
			"  bin: shoutrrr\n  params:\n    url: $MAIL_URL\n    to:\n      - yo@example.com", name)
	}

	dec := yqlib.NewYamlDecoder(yqlib.NewDefaultYamlPreferences())
	if err := dec.Init(strings.NewReader(body)); err != nil {
		return notify.Service{}, fmt.Errorf("service %s: YAML inválido: %w", name, err)
	}
	node, err := dec.Decode()
	if err != nil {
		return notify.Service{}, fmt.Errorf("service %s: YAML inválido: %w", name, err)
	}
	if node == nil {
		return notify.Service{}, fmt.Errorf("service %s: cuerpo vacío", name)
	}
	if node.Kind != yqlib.MappingNode {
		return notify.Service{}, fmt.Errorf("service %s: el cuerpo debe ser un mapping YAML (bin, applet, params)", name)
	}

	svc := notify.Service{Name: name}
	for _, p := range mappingPairs(node) {
		switch p.key {
		case "bin":
			v, err := scalar(p.node)
			if err != nil {
				return notify.Service{}, fmt.Errorf("service %s: bin: %w", name, err)
			}
			svc.Bin = v
		case "applet":
			v, err := scalar(p.node)
			if err != nil {
				return notify.Service{}, fmt.Errorf("service %s: applet: %w", name, err)
			}
			svc.Applet = v
		case "params":
			if p.node == nil || p.node.Kind != yqlib.MappingNode {
				return notify.Service{}, fmt.Errorf("service %s: params debe ser un mapping", name)
			}
			for _, q := range mappingPairs(p.node) {
				values, err := scalarValues(q.node)
				if err != nil {
					return notify.Service{}, fmt.Errorf("service %s: params.%s: %w", name, q.key, err)
				}
				for _, v := range values {
					svc.Params = append(svc.Params, notify.Param{Key: q.key, Value: v})
				}
			}
		default:
			return notify.Service{}, fmt.Errorf("service %s: campo desconocido %q", name, p.key)
		}
	}
	if svc.Bin == "" && svc.Applet == "" {
		return notify.Service{}, fmt.Errorf("service %s: falta bin o applet", name)
	}
	if svc.Applet == "" {
		svc.Applet = "default"
	}
	return svc, nil
}

// legacyServiceBody detecta la sintaxis anterior (`bin:shoutrrr,`,
// `params{...}`) para dar un error de migración en vez de aceptar un YAML
// accidentalmente válido con valores equivocados.
func legacyServiceBody(body string) bool {
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "- ") {
			continue
		}
		if strings.Contains(t, "params{") {
			return true
		}
		if i := strings.IndexByte(t, ':'); i >= 0 && i+1 < len(t) && t[i+1] != ' ' && t[i+1] != '\t' {
			return true
		}
	}
	return false
}

// dedentYAML quita la indentación común del bloque para que el mapping sea
// válido como documento YAML de nivel superior.
func dedentYAML(body string) string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(body, "\n")
	min := -1
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		n := len(line) - len(strings.TrimLeft(line, " "))
		if min < 0 || n < min {
			min = n
		}
	}
	if min <= 0 {
		return strings.Join(lines, "\n")
	}
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			lines[i] = ""
			continue
		}
		if len(line) >= min {
			lines[i] = line[min:]
		}
	}
	return strings.Join(lines, "\n")
}

type yamlPair struct {
	key  string
	node *yqlib.CandidateNode
}

func mappingPairs(node *yqlib.CandidateNode) []yamlPair {
	if node == nil || node.Kind != yqlib.MappingNode {
		return nil
	}
	var out []yamlPair
	for i := 0; i+1 < len(node.Content); i += 2 {
		out = append(out, yamlPair{key: node.Content[i].Value, node: node.Content[i+1]})
	}
	return out
}

func scalar(node *yqlib.CandidateNode) (string, error) {
	if node == nil || node.Tag == "!!null" {
		return "", nil
	}
	if node.Kind != yqlib.ScalarNode {
		return "", fmt.Errorf("se esperaba un valor escalar")
	}
	return node.Value, nil
}

func scalarValues(node *yqlib.CandidateNode) ([]string, error) {
	if node == nil || node.Tag == "!!null" {
		return nil, nil
	}
	if node.Kind == yqlib.ScalarNode {
		return []string{node.Value}, nil
	}
	if node.Kind != yqlib.SequenceNode {
		return nil, fmt.Errorf("se esperaba un escalar o una lista de escalares")
	}
	out := make([]string, 0, len(node.Content))
	for _, item := range node.Content {
		if item.Kind != yqlib.ScalarNode {
			return nil, fmt.Errorf("la lista sólo puede contener escalares")
		}
		if item.Tag == "!!null" {
			continue
		}
		out = append(out, item.Value)
	}
	return out, nil
}
