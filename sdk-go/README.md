# Novita Sandbox Go SDK

Go SDK for [Novita Agent Sandbox](https://novita.ai/sandbox) — isolated cloud sandboxes for
running untrusted or AI-generated code, executing notebooks, and driving desktop environments.

## Cluster compatibility

The SDK automatically uses legacy behavior for `sandbox.novita.ai` and
`us-ga-1.sandbox.novita.ai`.
Every other domain uses modern behavior by default. No additional cluster
domains are built into the SDK.

Set `NOVITA_IS_LEGACY=true` to force legacy behavior, or
`NOVITA_IS_LEGACY=false` to force modern behavior. The override applies to SDK
connections in the process; set it before starting the application. Values are
case-insensitive and surrounding whitespace is ignored. Unset, empty, or other
values use automatic domain detection.

This flag changes compatibility behavior and default request timeouts; it does
not change the connection address or an explicitly configured request timeout.
Set `NOVITA_DOMAIN` (or the domain option) separately, for example:

```sh
export NOVITA_DOMAIN=custom.example.invalid
export NOVITA_IS_LEGACY=true
```

## Installation

Use a Go toolchain that satisfies the requirement in [go.mod](go.mod).

The SDK lives in the `sdk-go` directory of the
[sandbox-sdks](https://github.com/novitalabs/sandbox-sdks) repository. Install it with:

```bash
go get github.com/novitalabs/sandbox-sdks/sdk-go
```

## Quick start

Get an API key from [key management](https://novita.ai/settings/key-management) and export it as
`NOVITA_API_KEY`. An access token through `AccessToken` or `NOVITA_ACCESS_TOKEN` is also supported.

Use the root `novita` facade as the default entrypoint. Configure credentials and
service addresses on the client; set the template and lifetime on each sandbox
creation call. Public options and callback types are imported from `core`,
`code_interpreter` or `desktop` as needed.

```go
package main

import (
	"context"
	"fmt"
	"log"

	novita "github.com/novitalabs/sandbox-sdks/sdk-go"
	"github.com/novitalabs/sandbox-sdks/sdk-go/core"
)

func main() {
	ctx := context.Background()

	client, err := novita.New(&core.SandboxOpts{})
	if err != nil {
		log.Fatal(err)
	}

	sandbox, err := client.Sandbox.Create(ctx, &core.SandboxOpts{
		Template: "base",
		Timeout:  300, // seconds
	})
	if err != nil {
		log.Fatal(err)
	}
	defer sandbox.Kill(ctx)

	// Filesystem
	if _, err := sandbox.Files.WriteText(ctx, "/tmp/hello.txt", "Hello, World!", nil); err != nil {
		log.Fatal(err)
	}

	data, err := sandbox.Files.ReadText(ctx, "/tmp/hello.txt", nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(data)

	// Commands
	result, err := sandbox.Commands.Run(ctx, "ls -la /tmp", nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(result.Stdout)
}
```

Code Interpreter uses the same client configuration and returns a sandbox with
`RunCode`. For example, with the imports shown above:

```go
func runCode(ctx context.Context, client *novita.Novita) error {
	sandbox, err := client.CodeInterpreter.Create(ctx, &core.SandboxOpts{
		Template: "code-interpreter-v1",
		Timeout:  300,
	})
	if err != nil {
		return err
	}
	defer sandbox.Kill(context.Background())

	execution, err := sandbox.RunCode(ctx, "print('Hello, World!')\n6 * 7", nil)
	if err != nil {
		return err
	}
	if execution.Error != nil {
		return execution.Error
	}
	fmt.Println(execution.Logs.Stdout)
	for _, result := range execution.Results {
		fmt.Println(result.Text)
	}
	return nil
}
```

Use `client.CodeInterpreter.Connect` to reconnect with `RunCode` support.
For streaming output, pass `code_interpreter.RunCodeOpts` with `OnStdout` and
`OnStderr` callbacks to `RunCode`. The `code_interpreter` import supplies these
types; sandbox creation and connection still go through the facade.

Desktop creation can configure its display without exposing untyped maps
(import `github.com/novitalabs/sandbox-sdks/sdk-go/desktop`):

```go
desktopSandbox, err := client.Desktop.CreateWithOptions(ctx, desktop.CreateOptions{
	Resolution: desktop.ScreenSize{Width: 1440, Height: 900},
	DPI:        96,
	Display:    ":0",
})

err = desktopSandbox.VNC.Start(ctx, desktop.VNCStartOptions{RequireAuth: true})
authKey, err := desktopSandbox.VNC.AuthKey()
streamURL, err := desktopSandbox.VNC.URL(desktop.VNCURLOptions{
	AutoConnect: true,
	Resize:      "scale",
	AuthKey:     authKey,
})
```

Templates use a typed, chainable builder. `BuildTemplate` waits for completion;
`BuildTemplateInBackground` returns after file upload and build trigger:

```go
builder := core.NewTemplateBuilder().
	FromPythonImage("slim").
	Workdir("/app").
	Copy("main.py", "/app/main.py", core.CopyOptions{Mode: 0o755}).
	PipInstall([]string{"requests"}, true).
	StartCommand("python /app/main.py", core.WaitForPort(8080))

build, err := client.Template.BuildTemplate(ctx, "python-app", builder, core.BuildOptions{
	ContextPath: ".",
	OnLog: func(entry core.BuildLog) {
		log.Printf("%s", entry.Message)
	},
})
```

## Connecting to an existing sandbox

```go
sandbox, err := client.Sandbox.Connect(ctx, "sandbox-id", &core.SandboxOpts{Timeout: 300})
codeSandbox, err := client.CodeInterpreter.Connect(ctx, "code-sandbox-id", &core.SandboxOpts{Timeout: 300})
desktopSandbox, err := client.Desktop.Connect(ctx, "desktop-sandbox-id", &core.SandboxOpts{Timeout: 300})
```


## Reset and private traffic tokens

Resetting an existing handle refreshes its traffic token when the server returns
one. Use that token for subsequent requests to private sandbox URLs:

```go
ok, err := sandbox.Reset(ctx, core.ResetOptions{
	AllowPublicTraffic: core.Bool(false),
})
if err != nil {
	return err
}
if ok {
	token := sandbox.TrafficAccessToken()
	_ = token // Supply this token when accessing private sandbox URLs.
}
```

For an operation by ID, `client.Sandbox.ResetWithResult(ctx, id, opts)` returns
`ResetResult` with `Success` and an optional `TrafficAccessToken`. It does not
update previously created handles. The existing namespace `Reset` and
`ResetWithOptions` methods still return `(bool, error)`. A missing response token
leaves the handle's current token unchanged; an explicitly empty token clears it.
Envd access credentials are separate and are not changed by a traffic token.
Concurrent resets on the same handle are serialized to keep the latest token.

## Legacy lifecycle and template operations

Legacy domains support `CloneWithOptions`, `Template.List` and `Template.Delete`.
Sandbox pagination uses `/v2/sandboxes` on both domain types and follows the
returned continuation token. Legacy create, connect, info, list and clone results
use complete sandbox IDs, including the client suffix exactly once.

Creation without a timeout now defaults to a long-running sandbox. Legacy
`long_running`, `idle_timeout` and `auto_resume` metadata are normalized into the
lifecycle policy. Modern requests send lifecycle fields at the top level and
remove those keys from metadata; legacy requests retain normalized metadata.
The caller's metadata map is not modified. Connect still defaults to 300 seconds.

Template file paths are resolved against `BuildOptions.ContextPath`, defaulting
to the working directory at build time. Set an absolute context path if the
working directory can change between constructing and building a template.

## Streaming files and process lifecycle

Use `ReadStream` for downloads and `WriteStream` for uploads that should not be
buffered in memory. Close a returned download reader; an upload reader remains
caller-owned, so close it separately if needed. Cancellation and the resolved
request timeout cover the entire transfer. A source reader must return from
`Read` when its own input is closed or cancelled.

```go
reader, err := sandbox.Files.ReadStream(ctx, "/tmp/archive.tar", nil)
if err != nil {
    return err
}
defer reader.Close()
_, err = io.Copy(destination, reader)

// source is an io.Reader, such as an *os.File.
info, err := sandbox.Files.WriteStream(ctx, "/tmp/archive.tar", source,
    &core.FilesystemWriteOpts{UseOctetStream: true})
```

Octet-stream uploads are used when the runtime supports them; older runtimes use
a streamed multipart upload. `Gzip` compresses octet uploads. `ReadStream`
decodes gzip responses. See [runtime compatibility](docs/runtime-compatibility.md)
for capability thresholds.

`Commands.Start` returns when the process starts and preserves its PID and output.
`Commands.Run` waits for exit. The compatibility `Background` field no longer
rewrites the command or redirects output. Keep the handle to inspect `Stdout()`
and `Stderr()`, call `Wait` for the final result, or detach with `Disconnect()`:

```go
handle, err := sandbox.Commands.Start(ctx, "python server.py", nil)
if err != nil {
    return err
}
pid := handle.PID()
handle.Disconnect() // closes the local stream; the remote process keeps running
handle, err = sandbox.Commands.Connect(ctx, pid, nil)
```

`PtyHandle.Disconnect()` has the same lifecycle. Waiting on a disconnected handle
returns `context.Canceled` unless the final process result was already received.
Transport failure, deadline expiry and a stream ending before a terminal result
are errors. Code-interpreter cancellation also stops dispatching buffered output
callbacks. Both successful output streams and HTTP error bodies remain bounded
by the applicable execution/request deadlines. `WatchDir` waits for server registration before returning; call `Stop`
to cancel and `Wait` to observe completion. `Stop` is safe inside an event callback.

## Explicit boolean options

Creation defaults to secure communication on both modern and legacy domains.
Connect and reset omit `secure` unless explicitly supplied, preserving the backend
policy. An unspecified network ingress policy is also omitted.

The original bool fields remain source compatible, but a Go zero bool cannot
express the difference between omitted and explicitly false. Migrate an explicit
false to the pointer override:

```go
opts := &core.SandboxOpts{
    SecureOption: core.Bool(false),
    Network: &core.SandboxNetworkConfig{
        AllowPublicTrafficOption: core.Bool(false),
    },
}
```

`Secure: true` still enables secure mode. `Secure: false` uses the operation's
default unless `SecureOption` is supplied. A network config omits public traffic
unless `AllowPublicTraffic: true` or `AllowPublicTrafficOption` is provided.
Legacy domains accept public-traffic configuration but do not support egress lists
or request-host masking.

## Lifecycle and resource totals

Omitting `Timeout` creates a long-running sandbox. To request a finite lifetime,
set `Timeout` in seconds or use `Lifecycle.Timeout`. Explicit conflicting values
are rejected. `Lifecycle.LongRunning: core.Bool(true)` overrides the older
`Timeout` option, but cannot be combined with `Lifecycle.Timeout`.

```go
sandbox, err := client.Sandbox.Create(ctx, &core.SandboxOpts{
    Template: "base",
    Lifecycle: &core.SandboxLifecycleConfig{
        LongRunning: core.Bool(true),
        IdleTimeout: core.Int32(60),
    },
    Resources: &core.SandboxResourceTargets{
        CPU:       core.Int(4),
        MemoryGiB: core.Float64(8),
        DiskGiB:   core.Float64(20),
    },
})
```

A positive idle timeout defaults to pause with automatic resume, for both finite
and long-running sandboxes. Set `OnTimeout: core.OnTimeoutKill` to terminate
instead, or `AutoResumeOption: core.Bool(false)` to pause without auto-resume.
Zero idle timeout is allowed and does not enable these defaults. Auto-resume
requires the pause action. `AutoPauseOption` preserves an explicit false for the
older auto-pause option. Returned `SandboxInfo.Lifecycle` and `LastActiveAt`
report the backend policy and last activity when available.

`SetTimeout` takes milliseconds, rounds positive values up to seconds, and rejects
long-running sandboxes. Connect retains its five-minute default lifetime.

Resource values are absolute totals. CPU is a positive integer; memory and disk
are GiB values that must convert exactly to MiB. The server enforces supported
CPU sizes, increments and quotas. Resource creation uses `/sandboxes/custom`
with a six-minute default request timeout; an explicit `RequestTimeoutMs` wins.
Resource creation and resizing require a modern domain.

```go
result, err := sandbox.Resize(ctx, core.SandboxResourceTargets{
    MemoryGiB: core.Float64(16),
})
if err != nil {
    return err
}
if result.Memory != nil {
    fmt.Println(result.Memory.Status, result.Memory.Current, result.Memory.Unit)
}
```

`client.Sandbox.Resize(ctx, id, targets)` offers the same operation by ID. Inspect
each returned CPU, memory or disk item: `applied` and `skipped` reached the target,
`failed` includes its code/reason/message, and `unknown` means the node did not
confirm the outcome. HTTP 207 returns these results without a top-level error.
Memory/disk results use GiB; CPU results use cores.

**Alpha migration:** `Resize(ctx, id, memoryMiB) error` is replaced by
`Resize(ctx, id, SandboxResourceTargets) (*SandboxResizeResult, error)`. Replace
old MiB arguments with `MemoryGiB` totals and handle both the returned result and
error. The obsolete `/hotplug-memory` endpoint is no longer used.

Instance `sandbox.Connect(ctx, opts)` and `sandbox.Reset(ctx, opts)` adopt nonempty
envd access tokens reported by the backend, including for existing file, command
and PTY clients and signed file URLs. Missing or empty envd tokens preserve the
current credential. Traffic tokens remain separate: an explicitly empty traffic
token clears the old one; omitted or null traffic tokens preserve it.

Template builds accept `BuildOptions.DiskSizeMB: core.Int(2048)` in MiB (minimum
1024; the server enforces multiples of 1024). Nil leaves the server default.
`Template.Get` backfills missing CPU, memory, disk and envd-version fields from
the latest build while preserving explicit top-level values.

## Image defaults and build logs

`Build`, `BuildInBackground`, `BuildTemplate` and `BuildTemplateInBackground`
restore an image's declared environment, working directory, entrypoint and CMD by
default. Caller-provided values win. Machine-specific variables such as `HOME`
and `HOSTNAME` are excluded. The inherited start command uses shell-safe argument
quoting and a default `sleep 20` readiness check; supply your own readiness check
for a service health check.

The default resolver reads Registry V2 manifests and config blobs for linux/amd64.
It supports Docker Hub names, custom registries, multi-architecture manifests,
Basic/Bearer authentication, and bounded retries for transient responses. It only
uses credentials supplied for the image. Selecting a different base image clears
credentials associated with the previous image. Basic credentials are restricted to the
registry's origin or Docker Hub's known token service, and HTTPS redirects cannot
downgrade to HTTP. Cloud-specific credential exchanges can
be provided through `BuildOptions.ImageConfigResolver`; GCP service-account JSON
and ordinary `RegistryCredentials` work directly. Reads have a 15-second total
limit, shortened by the build context. Each build reads fresh image defaults, so
reusing a builder with a mutable tag sees registry updates.

`BuildOptions.ImageConfigOptions` accepts `OnConfigFailure`:

- `core.ImageConfigWarn` (default): log a warning and continue without inherited
  defaults. The warning also reaches `OnLog` when supplied.
- `core.ImageConfigRaise`: stop the build with an `ImageConfigError`.
- `core.ImageConfigIgnore`: continue quietly.

`BuildInfo.ImageConfigFailure` retains nonfatal lookup diagnostics in both warn
and ignore modes. Set `ImageConfigOptions.Transport` to a caller-owned
`http.RoundTripper` for a private CA or registry proxy; it also applies to registry
token exchange. Cancelling the build context stops the build.

Template `Env` and `SetEnvs` now default to build-only scope, matching the JS and
Python builders. Pass `true` to also persist a value into the sandbox runtime:

```go
builder := core.NewTemplateBuilder().FromImage("python:slim").
    Env("BUILD_MODE", "release").
    Run("echo $BUILD_MODE").
    SetEnvs(map[string]string{"APP_MODE": "production", "PATH": "/opt/app/bin:$PATH"}, true)
```

Declarations take effect in order. All values in one `SetEnvs` call expand against
the preceding environment; separate calls can refer to earlier declarations.
Dockerfile `ARG` is build-only and `ENV` persists at runtime. Named references
`$NAME` and `${NAME}` expand in builder declarations; other dollar expressions
stay literal. Image-provided ENV values are always literal. Runtime persistence
preserves inherited environment files, empty values and quoted values; declarations
scoped to a user stay scoped to that user. Inherited WORKDIR precedes caller steps,
and a later explicit `Workdir` changes the directory from that point onward.

Disable registry reads for offline builds or when you set all defaults yourself:

```go
builder := core.NewTemplateBuilder().FromImage("python:slim").InheritImageConfig(false)
// Or override at call time with core.BuildOptions{InheritImageConfig: core.Bool(false)}.
```

`FetchImageConfig` and `FetchImageConfigWithOptions` are available for explicit inspection. `TemplateBuilder.JSON()`
serializes the locally configured builder without making registry requests.
`BuildStatusWithOptions(ctx, templateID, buildID, &core.BuildStatusOptions{LogsOffset: 100})`
reads logs after an offset; the existing `BuildStatus` call remains available.

## Migration jobs

`client.Job` migrates sandboxes and distributes templates between modern Novita
clusters. The client's `Domain` or `APIURL` selects the target cluster;
`SourceRegion` identifies the source. It shares the facade's credentials, headers
and request timeout. Lower-level entry points are `core.NewJob(opts)` and
`client.Client.Jobs()`.

```go
client, err := novita.New(&core.SandboxOpts{Domain: "us-phx-1.sandbox.novita.ai"})
if err != nil {
    return err
}
jobID, err := client.Job.MigrateSandboxes(ctx, []string{"sandbox-a", "sandbox-b"},
    core.JobCreateOptions{SourceRegion: "source-region-id"})
if err != nil {
    return err
}
budget := 15 * time.Minute
status, err := client.Job.Wait(ctx, jobID, core.JobWaitOptions{
    Timeout: &budget,
    PollInterval: 5 * time.Second,
    OnProgress: func(s core.MigrationStatus) { fmt.Println(s.Status, s.Completed, s.Total) },
})
if err != nil {
    return err
}
fmt.Println(status.Items)
```

`MigrateSandbox` accepts one ID. Sandbox aliases are optional; use `TemplateAlias`
or `AliasForResource` to supply them. `DistributeTemplate` requires a nonblank
alias, and `DistributeTemplates` requires `AliasForResource` for multiple distinct
templates. Duplicate resource IDs are submitted once. Aliases are preserved
verbatim; do not set both alias options.

`Get`, `Cancel` and `List` expose status, per-item outcomes and cursor pagination.
`JobListOptions` supports resource ID, job type/status, source/target region, limit
and cursor. `Cancel` starts cooperative rollback: `reverting` remains nonterminal.
`Wait` defaults to 30 minutes and a 10-second poll interval. Its budget covers
requests, synchronous progress callbacks and sleeps; an explicit zero timeout
performs no request. Context cancellation cancels active requests and polling.

A `completed` job can contain failed items: inspect `Failed`, `Cancelled` and
`Items`. Terminal `failed`/`cancelled` jobs return `JobFailedError` /
`JobCancelledError` carrying the final status. Use `errors.As` to handle typed
errors, including alias conflicts, resources already migrating, shared
dependencies, cancellation past its allowed point, unsupported migration and
rate limits. Unknown server statuses and conflict reasons are retained.

## Architecture

The SDK talks to two planes, mirroring the JS and Python SDKs:

- **Control plane** — the Novita Sandbox API (`https://api.{domain}`), authenticated with
  `X-API-Key` or `Authorization: Bearer`. Used for sandbox lifecycle: create, connect, kill, info.
- **Data plane** — `envd` inside the sandbox (`https://49983-{sandboxID}.{domain}`),
  authenticated with `X-Access-Token` plus Basic auth for the user. Used for filesystem,
  commands, PTY, and streaming operations.

Data-plane calls speak the Connect RPC protocol with JSON encoding and need no
generated protobuf code. Secret host normalization rejects malformed ACE labels
and uses `golang.org/x/net/idna` to convert internationalized domain names to
ASCII before validation.

## Modules

| Module | Status | Description |
|---|---|---|
| `core` | available | Sandbox/template/volume/secret control plane, filesystem watchers, commands, PTY, and Git |
| `code_interpreter` | available | Jupyter execution, code contexts, MIME results, and typed charts |
| `desktop` | available | Display, screen, mouse, keyboard, windows, applications, and VNC/noVNC |

## Runtime compatibility

The SDK negotiates capabilities with `envd`, matching the other SDKs. See the
[runtime compatibility guide](docs/runtime-compatibility.md) for feature thresholds.

Requests carry `X-Novita-SDK-Name` and `X-Novita-SDK-Version` headers so the service can
track SDK usage.

## Development

The test suite needs no cloud credentials or external network. Tests drive the SDK against
in-process `httptest` servers that emulate the control plane and `envd`.

```bash
make test        # go test ./...
make test-race   # race detector with coverage
make vet
```

The required Go toolchain is declared in [go.mod](go.mod).

## License

MIT — see [LICENSE](../LICENSE).

## Git authentication

Public repositories can be cloned from any Git host. For private HTTP(S)
repositories, `Clone` supplies credentials through a command-local helper.
Credentials are not written to the remote URL, credential store, or global Git
configuration, including when cloning fails. Set `DangerouslyStoreCredentials`
explicitly to opt into persistent authentication for the repository host.

To configure the helper directly for a custom host:

```go
err := sandbox.Git.DangerouslyAuthenticate(ctx, username, token, nil,
    core.GitCredentialOpts{Host: "gitlab.com", Protocol: "https"})
```

The final credential target is optional. Existing calls without it continue
using `github.com` and `https`. The helper stores credentials in plaintext
inside the sandbox; prefer short-lived tokens. Credentials for other hosts
are preserved when a new target is configured.

### Git execution and repository options

`GitRequestOpts.Cwd`, `Envs`, and `TimeoutMs` apply to Git commands. An explicit
repository path takes precedence over `Cwd`. `CreateBranch` creates and checks
out the new branch; `Commit` accepts `AllowEmpty` and configures both author and
committer defaults when `Author` is supplied. `GitCloneOpts.Depth` enables shallow
clones. Use `InitWithOptions` for bare repositories or an initial branch, and
`RemoteAddWithOptions` to fetch or overwrite an existing remote URL.

### OCI creation and template serialization

`SandboxOpts.Image` resolves a reusable template or builds one before creating
the sandbox. `SandboxOpts.Build` configures resources, registry credentials,
startup/readiness/patch commands, and the existing template build options. Cache
names are implementation-specific; use an explicit template name for reuse
across language SDKs.

`TemplateBuilder.JSON()` remains offline. `JSONWithOptions(ctx, opts)` resolves
image defaults using the same preparation as a build; `JSONWithDiagnostic`
also returns structured image lookup diagnostics. `BuildInfo.ImageConfigDiagnostic`
distinguishes unavailable image variants or missing images from authentication
and transient lookup errors. Devcontainer templates support
`BetaDevContainerPrebuild` and `BetaSetDevContainerStart`.

Desktop typing accepts `WriteOptions.DelayOverride` for an explicit zero delay.
VNC URLs auto-connect by default; set `VNCURLOptions.AutoConnectOverride` to a
pointer to false to disable it.
