package gash

import (
	"fmt"
	"strings"

	"github.com/mikefarah/yq/v4/pkg/yqlib"

	"goblin/pkg/notify"
)

// decodeServiceBody normaliza el bloque `service` a YAML y lo decodifica con
// yqlib. Acepta tanto una línea con comas como varias líneas.
func decodeServiceBody(name, body string) (notify.Service, error) {
	body = strings.ReplaceAll(body, "params{", "params:")
	body = strings.TrimSpace(body)
	body = strings.TrimSuffix(body, "}")

	tokens := strings.FieldsFunc(body, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' })
	inParams := false
	var yamlLines []string
	for _, tok := range tokens {
		tok = strings.TrimSpace(tok)
		if tok == "" || strings.HasPrefix(tok, "#") {
			continue
		}
		key, value, ok := strings.Cut(tok, ":")
		if !ok {
			return notify.Service{}, fmt.Errorf("service %s: token inválido %q", name, tok)
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if key == "params" {
			inParams = true
			yamlLines = append(yamlLines, "params:")
			if value != "" {
				if k, v, ok := strings.Cut(value, ":"); ok {
					yamlLines = append(yamlLines, "  "+strings.TrimSpace(k)+": "+strings.TrimSpace(v))
				}
			}
			continue
		}
		if value == "" {
			return notify.Service{}, fmt.Errorf("service %s: %s sin valor", name, key)
		}
		prefix := ""
		if inParams {
			prefix = "  "
		}
		yamlLines = append(yamlLines, prefix+key+": "+value)
	}

	dec := yqlib.NewYamlDecoder(yqlib.NewDefaultYamlPreferences())
	if err := dec.Init(strings.NewReader(strings.Join(yamlLines, "\n"))); err != nil {
		return notify.Service{}, fmt.Errorf("service %s: %w", name, err)
	}
	node, err := dec.Decode()
	if err != nil || node == nil {
		return notify.Service{}, fmt.Errorf("service %s: YAML inválido: %v", name, err)
	}

	svc := notify.Service{Name: name}
	for _, p := range mappingPairs(node) {
		switch p.key {
		case "bin":
			svc.Bin = p.value
		case "applet":
			svc.Applet = p.value
		case "params":
			for _, q := range mappingPairs(p.node) {
				svc.Params = append(svc.Params, notify.Param{Key: q.key, Value: q.value})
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

type yamlPair struct {
	key   string
	value string
	node  *yqlib.CandidateNode
}

func mappingPairs(node *yqlib.CandidateNode) []yamlPair {
	if node == nil || node.Kind != yqlib.MappingNode {
		return nil
	}
	var out []yamlPair
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if value.Kind == yqlib.MappingNode {
			out = append(out, yamlPair{key: key.Value, node: value})
			continue
		}
		out = append(out, yamlPair{key: key.Value, value: value.Value})
	}
	return out
}
