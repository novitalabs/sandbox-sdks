package core

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestTemplateDevcontainerHelpers(t *testing.T) {
	b := NewTemplateBuilder().FromTemplate("devcontainer").BetaDevContainerPrebuild("/work/my app").BetaSetDevContainerStart("/work/my app")
	raw, err := b.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var spec map[string]any
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(spec["startCmd"].(string), "--workspace-folder '/work/my app'") {
		t.Fatalf("start command=%v", spec["startCmd"])
	}
	if NewTemplateBuilder().FromImage("alpine").BetaDevContainerPrebuild("/work").Err() == nil {
		t.Fatal("accepted non-devcontainer base")
	}
}

func TestTemplateJSONWithImageConfig(t *testing.T) {
	b := NewTemplateBuilder().FromImage("example.test/image")
	raw, err := b.JSONWithOptions(context.Background(), BuildOptions{ImageConfigResolver: func(context.Context, string, *RegistryConfig) (*ImageConfig, error) {
		return &ImageConfig{Workdir: "/workspace", Entrypoint: []string{"/entry"}}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	var spec map[string]any
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(spec["startCmd"].(string), "/entry") {
		t.Fatalf("inherited start=%v", spec)
	}
	if _, ok := b.Spec()["startCmd"]; ok {
		t.Fatal("serialization mutated builder")
	}
}

func TestImageConfigUnusableDiagnostic(t *testing.T) {
	var diagnostic ImageConfigDiagnostic
	_, err := prepareImageSpecWithDiagnostic(context.Background(), NewTemplateBuilder().FromImage("arm-only").Spec(), BuildOptions{
		ImageConfigOptions: &ImageConfigOptions{OnConfigFailure: ImageConfigIgnore},
		ImageConfigResolver: func(context.Context, string, *RegistryConfig) (*ImageConfig, error) {
			return nil, &UnusableImageError{Reason: "image has no linux/amd64 variant"}
		},
	}, nil, &diagnostic)
	if err != nil {
		t.Fatal(err)
	}
	if diagnostic.Unusable == "" || diagnostic.Error == "" {
		t.Fatalf("missing classification: %+v", diagnostic)
	}
}
