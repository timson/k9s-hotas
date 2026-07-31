package scale

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/timson/k9s-hotas/internal/runstate"
)

type kubectlRunner func(context.Context, string, []string, string) ([]byte, error)

type HPAResolver struct {
	binary  string
	timeout time.Duration
	run     kubectlRunner
}

func NewHPAResolver(binary string, timeout time.Duration) (*HPAResolver, error) {
	if binary == "" {
		return nil, fmt.Errorf("kubectl binary is required")
	}
	if timeout <= 0 {
		return nil, fmt.Errorf("HPA lookup timeout must be greater than zero")
	}
	return &HPAResolver{binary: binary, timeout: timeout, run: runKubectl}, nil
}

func (r *HPAResolver) Resolve(parent context.Context, target runstate.ResourceTarget) (Bounds, bool, error) {
	if !usablePluginValue(target.Namespace) || !usablePluginValue(target.Name) {
		return Bounds{}, false, nil
	}
	ctx, cancel := context.WithTimeout(parent, r.timeout)
	defer cancel()
	args := []string{
		"get", "horizontalpodautoscalers.autoscaling",
		"--namespace", target.Namespace,
		"--output", "json",
		"--request-timeout", r.timeout.String(),
	}
	if usablePluginValue(target.Context) {
		args = append(args, "--context", target.Context)
	}
	data, err := r.run(ctx, r.binary, args, target.Kubeconfig)
	if err != nil {
		return Bounds{}, false, fmt.Errorf("discover HPA bounds: %w", err)
	}

	var list horizontalPodAutoscalerList
	if err := json.Unmarshal(data, &list); err != nil {
		return Bounds{}, false, fmt.Errorf("decode HPA list: %w", err)
	}
	resourceKind := kindForResource(target.Resource)
	matches := make([]horizontalPodAutoscaler, 0, 1)
	for _, item := range list.Items {
		ref := item.Spec.ScaleTargetRef
		if ref.Name != target.Name || apiGroup(ref.APIVersion) != target.Group {
			continue
		}
		if resourceKind != "" && !strings.EqualFold(ref.Kind, resourceKind) {
			continue
		}
		matches = append(matches, item)
	}
	if len(matches) == 0 {
		return Bounds{}, false, nil
	}
	if len(matches) > 1 {
		return Bounds{}, false, fmt.Errorf("multiple HPAs target %s/%s", target.Namespace, target.Name)
	}
	match := matches[0]
	minimum := 1
	if match.Spec.MinReplicas != nil {
		minimum = *match.Spec.MinReplicas
	}
	bounds := Bounds{Min: minimum, Max: match.Spec.MaxReplicas, Source: SourceHPA}
	if err := validateBounds(bounds); err != nil {
		return Bounds{}, false, fmt.Errorf("HPA %s has invalid bounds: %w", match.Metadata.Name, err)
	}
	return bounds, true, nil
}

type horizontalPodAutoscalerList struct {
	Items []horizontalPodAutoscaler `json:"items"`
}

type horizontalPodAutoscaler struct {
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
	Spec struct {
		MinReplicas    *int `json:"minReplicas"`
		MaxReplicas    int  `json:"maxReplicas"`
		ScaleTargetRef struct {
			APIVersion string `json:"apiVersion"`
			Kind       string `json:"kind"`
			Name       string `json:"name"`
		} `json:"scaleTargetRef"`
	} `json:"spec"`
}

func runKubectl(ctx context.Context, binary string, args []string, kubeconfig string) ([]byte, error) {
	command := exec.CommandContext(ctx, binary, args...)
	if kubeconfig != "" {
		command.Env = environmentWithKubeconfig(os.Environ(), kubeconfig)
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	data, err := command.Output()
	if err != nil {
		message := strings.TrimSpace(stderr.String())
		if message != "" {
			return nil, fmt.Errorf("%w: %s", err, message)
		}
		return nil, err
	}
	return data, nil
}

func environmentWithKubeconfig(environment []string, kubeconfig string) []string {
	result := make([]string, 0, len(environment)+1)
	for _, entry := range environment {
		if strings.HasPrefix(entry, "KUBECONFIG=") {
			continue
		}
		result = append(result, entry)
	}
	return append(result, "KUBECONFIG="+kubeconfig)
}

func apiGroup(apiVersion string) string {
	group, _, found := strings.Cut(apiVersion, "/")
	if !found {
		return ""
	}
	return group
}

func kindForResource(resource string) string {
	switch strings.ToLower(resource) {
	case "deployment", "deployments", "deploy", "dp":
		return "Deployment"
	case "statefulset", "statefulsets", "sts":
		return "StatefulSet"
	case "replicaset", "replicasets", "rs":
		return "ReplicaSet"
	case "replicationcontroller", "replicationcontrollers", "rc":
		return "ReplicationController"
	default:
		return ""
	}
}

func usablePluginValue(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "-", "n/a", "<none>":
		return false
	default:
		return true
	}
}
