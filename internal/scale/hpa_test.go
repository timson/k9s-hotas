package scale

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/timson/k9s-hotas/internal/runstate"
)

func TestHPAResolverFindsSelectedWorkloadBounds(t *testing.T) {
	resolver, err := NewHPAResolver("kubectl", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var capturedArgs []string
	var capturedKubeconfig string
	resolver.run = func(_ context.Context, _ string, args []string, kubeconfig string) ([]byte, error) {
		capturedArgs = append([]string(nil), args...)
		capturedKubeconfig = kubeconfig
		return []byte(`{
  "items": [
    {"metadata":{"name":"other"},"spec":{"minReplicas":2,"maxReplicas":99,"scaleTargetRef":{"apiVersion":"apps/v1","kind":"Deployment","name":"other"}}},
    {"metadata":{"name":"api-hpa"},"spec":{"minReplicas":3,"maxReplicas":40,"scaleTargetRef":{"apiVersion":"apps/v1","kind":"Deployment","name":"api"}}}
  ]
}`), nil
	}
	target := runstate.ResourceTarget{
		Group: "apps", Version: "v1", Resource: "deployments",
		Namespace: "production", Name: "api", Context: "prod", Kubeconfig: "/tmp/kubeconfig",
	}
	bounds, found, err := resolver.Resolve(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	if !found || bounds.Min != 3 || bounds.Max != 40 || bounds.Source != SourceHPA {
		t.Fatalf("bounds = %#v, found = %v", bounds, found)
	}
	if !strings.Contains(strings.Join(capturedArgs, " "), "--context prod") {
		t.Fatalf("kubectl args = %v", capturedArgs)
	}
	if capturedKubeconfig != target.Kubeconfig {
		t.Fatalf("kubeconfig = %q", capturedKubeconfig)
	}
}

func TestHPAResolverDefaultsMinimumToOne(t *testing.T) {
	resolver, _ := NewHPAResolver("kubectl", time.Second)
	resolver.run = func(context.Context, string, []string, string) ([]byte, error) {
		return []byte(`{"items":[{"metadata":{"name":"api-hpa"},"spec":{"maxReplicas":10,"scaleTargetRef":{"apiVersion":"apps/v1","kind":"Deployment","name":"api"}}}]}`), nil
	}
	bounds, found, err := resolver.Resolve(context.Background(), runstate.ResourceTarget{
		Group: "apps", Resource: "deployments", Namespace: "default", Name: "api",
	})
	if err != nil || !found || bounds.Min != 1 {
		t.Fatalf("bounds = %#v, found = %v, error = %v", bounds, found, err)
	}
}

func TestHPAResolverFallsBackWhenNoHPAExists(t *testing.T) {
	resolver, _ := NewHPAResolver("kubectl", time.Second)
	resolver.run = func(context.Context, string, []string, string) ([]byte, error) {
		return []byte(`{"items":[]}`), nil
	}
	_, found, err := resolver.Resolve(context.Background(), runstate.ResourceTarget{
		Group: "apps", Resource: "deployments", Namespace: "default", Name: "api",
	})
	if err != nil || found {
		t.Fatalf("found = %v, error = %v", found, err)
	}
}

func TestEnvironmentWithKubeconfigReplacesExistingValue(t *testing.T) {
	environment := environmentWithKubeconfig([]string{"PATH=/bin", "KUBECONFIG=old"}, "new")
	if strings.Join(environment, "|") != "PATH=/bin|KUBECONFIG=new" {
		t.Fatalf("environment = %v", environment)
	}
}
