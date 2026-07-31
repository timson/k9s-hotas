package plugin

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

type Document struct {
	Plugins map[string]Definition `yaml:"plugins"`
}

type Definition struct {
	ShortCut    string   `yaml:"shortCut"`
	Confirm     bool     `yaml:"confirm"`
	Dangerous   bool     `yaml:"dangerous"`
	Description string   `yaml:"description"`
	Scopes      []string `yaml:"scopes"`
	Command     string   `yaml:"command"`
	Background  bool     `yaml:"background"`
	Args        []string `yaml:"args"`
}

func Render(command string) ([]byte, error) {
	if command == "" {
		return nil, fmt.Errorf("plugin command path is required")
	}
	document := Document{Plugins: map[string]Definition{
		"hotas-scale": {
			ShortCut:    "Ctrl-V",
			Dangerous:   true,
			Description: "HOTAS: open native k9s scale dialog",
			Scopes:      []string{"deployment", "deployments", "dp", "statefulset", "statefulsets", "sts", "replicaset", "replicasets", "rs", "replicationcontroller", "replicationcontrollers", "rc"},
			Command:     command,
			Background:  true,
			Args:        requestArgs("scale"),
		},
		"hotas-restart-pod": {
			ShortCut:    "Ctrl-Y",
			Dangerous:   true,
			Description: "HOTAS: open native k9s Pod delete dialog",
			Scopes:      []string{"pod", "pods", "po"},
			Command:     command,
			Background:  true,
			Args:        requestArgs("restart-pod"),
		},
		"hotas-restart-workload": {
			ShortCut:    "Ctrl-Y",
			Dangerous:   true,
			Description: "HOTAS: open native k9s restart dialog",
			Scopes:      []string{"deployment", "deployments", "dp", "statefulset", "statefulsets", "sts", "daemonset", "daemonsets", "ds"},
			Command:     command,
			Background:  true,
			Args:        requestArgs("restart-workload"),
		},
		"hotas-delete": {
			ShortCut:    "Ctrl-B",
			Dangerous:   true,
			Description: "HOTAS: open native k9s delete dialog",
			Scopes:      []string{"all"},
			Command:     command,
			Background:  true,
			Args:        requestArgs("delete"),
		},
	}}
	data, err := yaml.Marshal(document)
	if err != nil {
		return nil, fmt.Errorf("encode k9s plugins: %w", err)
	}
	return data, nil
}

func requestArgs(kind string) []string {
	if kind == "scale" {
		return []string{
			"request", kind,
			"--resource-group", "$RESOURCE_GROUP",
			"--resource-version", "$RESOURCE_VERSION",
			"--resource-name", "$RESOURCE_NAME",
			"--namespace", "$NAMESPACE",
			"--name", "$NAME",
			"--context", "$CONTEXT",
			"--kubeconfig", "$KUBECONFIG",
		}
	}
	return []string{"request", kind}
}
