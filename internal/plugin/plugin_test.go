package plugin

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestRenderProducesDangerousScopedPlugins(t *testing.T) {
	data, err := Render("/opt/bin/k9s-hotas")
	if err != nil {
		t.Fatal(err)
	}
	var document Document
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	if len(document.Plugins) != 4 {
		t.Fatalf("plugin count = %d", len(document.Plugins))
	}
	for name, definition := range document.Plugins {
		if !definition.Dangerous {
			t.Fatalf("%s is not marked dangerous", name)
		}
		if definition.Confirm {
			t.Fatalf("%s has a redundant k9s confirmation", name)
		}
		if definition.Command != "/opt/bin/k9s-hotas" {
			t.Fatalf("%s command = %q", name, definition.Command)
		}
		if len(definition.Args) < 2 || definition.Args[0] != "request" {
			t.Fatalf("%s args = %v", name, definition.Args)
		}
		if !definition.Background {
			t.Fatalf("%s must signal the wrapper without suspending k9s", name)
		}
	}
	if document.Plugins["hotas-delete"].ShortCut != "Ctrl-B" {
		t.Fatalf("delete shortcut = %q", document.Plugins["hotas-delete"].ShortCut)
	}
	if document.Plugins["hotas-scale"].ShortCut != "Ctrl-V" {
		t.Fatalf("scale shortcut = %q", document.Plugins["hotas-scale"].ShortCut)
	}
	scaleArgs := strings.Join(document.Plugins["hotas-scale"].Args, " ")
	for _, variable := range []string{"$RESOURCE_GROUP", "$RESOURCE_VERSION", "$RESOURCE_NAME", "$NAMESPACE", "$NAME", "$CONTEXT", "$KUBECONFIG"} {
		if !strings.Contains(scaleArgs, variable) {
			t.Fatalf("scale args do not contain %s: %s", variable, scaleArgs)
		}
	}
}
