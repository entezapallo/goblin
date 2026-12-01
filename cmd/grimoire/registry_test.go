package main

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"goblin/pkg/pathscope"
)

// TestRegistryMatchesCatalog evita que el catálogo de pathscope se
// desactualice cuando se agrega o quita un applet del dispatcher.
func TestRegistryMatchesCatalog(t *testing.T) {
	got := make([]string, 0, len(registry))
	for name := range registry {
		got = append(got, name)
	}
	sort.Strings(got)
	want := pathscope.AppletNames()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("registry y catálogo difieren:\nregistry: %v\ncatálogo: %v", got, want)
	}
}

func TestHelpAndList(t *testing.T) {
	help := helpText()
	for _, want := range []string{"grimoire <applet>", "--list", "ash", "goblinlist"} {
		if !strings.Contains(help, want) {
			t.Errorf("la ayuda no menciona %q:\n%s", want, help)
		}
	}

	list := listText()
	lines := strings.Split(strings.TrimSpace(list), "\n")
	if len(lines) != len(registry) {
		t.Fatalf("--list mostró %d applets, registry tiene %d", len(lines), len(registry))
	}
	if !sort.StringsAreSorted(lines) {
		t.Errorf("--list no está ordenado: %v", lines)
	}
	for _, name := range pathscope.AppletNames() {
		if !strings.Contains(list, name+"\n") {
			t.Errorf("--list no incluye %q", name)
		}
	}
}
