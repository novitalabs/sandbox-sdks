package core

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// SandboxImageBuildOptions controls conversion of an OCI image into a reusable template.
// Registry credentials and local transport configuration are excluded from its cache key.
type SandboxImageBuildOptions struct {
	BuildOptions
	Registry *RegistryConfig
	Cmd      string
	ReadyCmd string
	PatchCmd string
}

func (c *Client) resolveSandboxImage(ctx context.Context, opts *SandboxOpts) (*SandboxOpts, error) {
	image := strings.TrimSpace(opts.Image)
	if image == "" || strings.ContainsFunc(image, unicode.IsSpace) || strings.HasPrefix(image, "/") || strings.HasPrefix(image, ":") {
		return nil, &InvalidArgumentError{Argument: "Image", Reason: "invalid OCI image reference"}
	}
	if !strings.Contains(image, "@") && strings.LastIndex(image, ":") <= strings.LastIndex(image, "/") {
		image += ":latest"
	}
	build := SandboxImageBuildOptions{}
	if opts.Build != nil {
		build = *opts.Build
	}
	if build.Registry != nil && ((build.Registry.Username == "") != (build.Registry.Password == "")) {
		return nil, &InvalidArgumentError{Argument: "Registry", Reason: "username and password must be provided together"}
	}
	inherit := build.InheritImageConfig == nil || *build.InheritImageConfig
	identity := map[string]any{"image": image, "schema_version": 1, "build": map[string]any{
		"inheritImageConfig": inherit, "cmd": build.Cmd, "readyCmd": build.ReadyCmd, "patchCmd": build.PatchCmd, "cpuCount": build.CPUCount, "memoryMB": build.MemoryMB, "diskSizeMB": build.DiskSizeMB, "skipCache": build.SkipCache, "tags": build.Tags,
	}}
	raw, err := json.Marshal(identity)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(raw)
	slug := strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(image), "-"), "-")
	if len(slug) > 48 {
		slug = slug[:48]
	}
	name := fmt.Sprintf("novita-oci-%s-%x", slug, digest[:6])
	templates := c.Templates()
	exists, err := templates.Exists(ctx, name)
	if err != nil {
		return nil, err
	}
	template := name
	if !exists {
		builder := NewTemplateBuilder().FromImage(image)
		if build.Registry != nil {
			builder.FromOCIRegistry(image, *build.Registry)
		}
		if build.Cmd != "" {
			ready := build.ReadyCmd
			if ready == "" {
				ready = "true"
			}
			builder.StartCommand(build.Cmd, ReadyCommand(ready))
		} else if build.ReadyCmd != "" {
			builder.ReadyCommand(build.ReadyCmd)
		}
		if build.PatchCmd != "" {
			builder.PatchCommand(build.PatchCmd)
		}
		info, err := templates.BuildTemplate(ctx, name, builder, build.BuildOptions)
		if err != nil {
			return nil, err
		}
		template = info.TemplateID
	}
	copied := *opts
	copied.Template, copied.Image, copied.Build = template, "", nil
	return &copied, nil
}
