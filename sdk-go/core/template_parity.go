package core

import (
	"context"
	"encoding/json"
	"fmt"
)

// BetaDevContainerPrebuild builds the workspace with the devcontainer template.
func (b *TemplateBuilder) BetaDevContainerPrebuild(directory string) *TemplateBuilder {
	if b.spec["templateID"] != "devcontainer" {
		b.setError(fmt.Errorf("devcontainers require the devcontainer template"))
		return b
	}
	return b.RunAs("devcontainer build --workspace-folder "+shellQuote(directory), "root")
}

// BetaSetDevContainerStart configures startup and readiness for a devcontainer.
func (b *TemplateBuilder) BetaSetDevContainerStart(directory string) *TemplateBuilder {
	if b.spec["templateID"] != "devcontainer" {
		b.setError(fmt.Errorf("devcontainers require the devcontainer template"))
		return b
	}
	path := shellQuote(directory)
	return b.StartCommand("sudo devcontainer up --workspace-folder "+path+" && sudo /prepare-exec.sh "+path+" | sudo tee /devcontainer.sh > /dev/null && sudo chmod +x /devcontainer.sh && sudo touch /devcontainer.up", WaitForFile("/devcontainer.up"))
}

// JSONWithOptions resolves inherited image defaults without starting a build.
// JSON remains available for synchronous offline serialization.
func (b *TemplateBuilder) JSONWithOptions(ctx context.Context, opts BuildOptions) ([]byte, error) {
	if b.err != nil {
		return nil, b.err
	}
	spec, err := prepareImageSpec(ctx, b.Spec(), opts)
	if err != nil {
		return nil, err
	}
	return json.Marshal(serializeTemplateSpec(spec))
}

// JSONWithDiagnostic returns resolved serialization and nonfatal image diagnostics.
func (b *TemplateBuilder) JSONWithDiagnostic(ctx context.Context, opts BuildOptions) ([]byte, *ImageConfigDiagnostic, error) {
	if b.err != nil {
		return nil, nil, b.err
	}
	diagnostic := &ImageConfigDiagnostic{}
	spec, err := prepareImageSpecWithDiagnostic(ctx, b.Spec(), opts, nil, diagnostic)
	if err != nil {
		return nil, diagnostic, err
	}
	raw, err := json.Marshal(serializeTemplateSpec(spec))
	return raw, diagnostic, err
}
