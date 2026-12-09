package core

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// gitStreamServer replies to process.start with fixed stdout and a zero exit.
func gitStreamServer(t *testing.T, stdout string, capture *string) http.Handler {
	t.Helper()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/Start") {
			body := readStreamRequest(t, r)
			if capture != nil {
				if process, ok := body["process"].(map[string]interface{}); ok {
					if args, ok := process["args"].([]interface{}); ok && len(args) == 3 {
						*capture = args[2].(string)
					}
				}
			}

			writeStreamFrames(t, w,
				map[string]interface{}{
					"event": map[string]interface{}{"start": map[string]interface{}{"pid": 1}},
				},
				map[string]interface{}{
					"event": map[string]interface{}{
						"data": map[string]interface{}{"stdout": []byte(stdout)},
					},
				},
				map[string]interface{}{
					"event": map[string]interface{}{
						"end": map[string]interface{}{"exitCode": 0, "exited": true},
					},
				},
			)
			return
		}
		http.NotFound(w, r)
	})
}

func TestGitStatusParsesPorcelainOutput(t *testing.T) {
	output := "## main...origin/main\n" +
		" M internal/foo.go\n" +
		"A  internal/bar.go\n" +
		"?? internal/new.go\n"

	sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, output, nil))

	status, err := sandbox.Git.Status(context.Background(), nil)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}

	if status.Branch != "main" {
		t.Errorf("Branch = %q, want main", status.Branch)
	}
	if len(status.Files) != 3 {
		t.Fatalf("got %d files, want 3", len(status.Files))
	}
	if status.Files[0].Path != "internal/foo.go" || status.Files[0].Status != "M" {
		t.Errorf("file 0 = %+v", status.Files[0])
	}
	if status.Files[1].Path != "internal/bar.go" || status.Files[1].Status != "A" {
		t.Errorf("file 1 = %+v", status.Files[1])
	}
	if !status.HasUncommitted {
		t.Error("expected HasUncommitted to be true")
	}
}

func TestGitStatusCleanTree(t *testing.T) {
	sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, "## main...origin/main\n", nil))

	status, err := sandbox.Git.Status(context.Background(), nil)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if len(status.Files) != 0 {
		t.Errorf("got %d files, want 0", len(status.Files))
	}
	if status.HasUncommitted {
		t.Error("expected HasUncommitted to be false")
	}
}

func TestParseBranchHeader(t *testing.T) {
	cases := map[string]string{
		"main":                         "main",
		"main...origin/main":           "main",
		"main...origin/main [ahead 1]": "main",
		"feature/x...origin/feature/x [ahead 2, behind 3]": "feature/x",
		"No commits yet on main":                           "No",
	}

	for header, want := range cases {
		if got := parseBranchHeader(header); got != want {
			t.Errorf("parseBranchHeader(%q) = %q, want %q", header, got, want)
		}
	}
}

func TestGitBranches(t *testing.T) {
	output := "* main\n" +
		"  feature/login\n" +
		"  remotes/origin/main\n" +
		"  remotes/origin/develop\n" +
		"  remotes/origin/HEAD -> origin/main\n"

	sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, output, nil))

	branches, err := sandbox.Git.Branches(context.Background(), nil)
	if err != nil {
		t.Fatalf("Branches failed: %v", err)
	}

	if branches.Current != "main" {
		t.Errorf("Current = %q, want main", branches.Current)
	}
	if len(branches.Local) != 2 {
		t.Errorf("Local = %v, want 2 entries", branches.Local)
	}
	if len(branches.Remote) != 2 {
		t.Errorf("Remote = %v, want 2 entries (the symbolic HEAD must be skipped)", branches.Remote)
	}
}

func TestGitCloneBuildsCommand(t *testing.T) {
	var command string

	sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, "", &command))

	err := sandbox.Git.Clone(context.Background(), "https://github.com/org/repo.git", "/workspace/repo",
		&GitCloneOpts{Branch: "develop"})
	if err != nil {
		t.Fatalf("Clone failed: %v", err)
	}

	if !strings.HasPrefix(command, "git clone") {
		t.Errorf("command = %q, want it to start with 'git clone'", command)
	}
	if !strings.Contains(command, "--branch 'develop'") {
		t.Errorf("command = %q, want --branch develop", command)
	}
	if !strings.Contains(command, "https://github.com/org/repo.git") {
		t.Errorf("command = %q, want the repository URL", command)
	}
}

func TestGitCloneChecksOutCommit(t *testing.T) {
	var commands []string
	sandbox := newTestSandbox(t, "0.5.7", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/Start") {
			http.NotFound(w, r)
			return
		}
		body := readStreamRequest(t, r)
		process := body["process"].(map[string]interface{})
		args := process["args"].([]interface{})
		commands = append(commands, args[2].(string))
		writeStreamFrames(t, w,
			map[string]interface{}{"event": map[string]interface{}{"start": map[string]interface{}{"pid": 1}}},
			map[string]interface{}{"event": map[string]interface{}{"end": map[string]interface{}{"exitCode": 0, "exited": true}}},
		)
	}))
	if err := sandbox.Git.Clone(context.Background(), "https://example.com/repo.git", "/repo", &GitCloneOpts{Commit: "abc123"}); err != nil {
		t.Fatal(err)
	}
	if len(commands) != 2 || !strings.Contains(commands[1], "checkout 'abc123'") {
		t.Fatalf("commands = %#v", commands)
	}
}

func TestGitCommitWithAuthor(t *testing.T) {
	var command string

	sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, "", &command))

	err := sandbox.Git.Commit(context.Background(), "initial commit", &GitCommitOpts{
		Author: &GitAuthor{Name: "Ada", Email: "ada@example.com"},
	})
	if err != nil {
		t.Fatalf("Commit failed: %v", err)
	}

	if !strings.Contains(command, "commit -m 'initial commit'") {
		t.Errorf("command = %q, want the commit message", command)
	}
	if !strings.Contains(command, "-c user.name='Ada' -c user.email='ada@example.com'") || !strings.Contains(command, "--author 'Ada <ada@example.com>'") {
		t.Errorf("command = %q, want the author override", command)
	}
}

func TestGitPushOptions(t *testing.T) {
	var command string

	sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, "", &command))

	err := sandbox.Git.Push(context.Background(), &GitPushOpts{
		Branch:      "main",
		Force:       true,
		SetUpstream: true,
	})
	if err != nil {
		t.Fatalf("Push failed: %v", err)
	}

	for _, want := range []string{"git push", "--set-upstream", "--force", "origin", "main"} {
		if !strings.Contains(command, want) {
			t.Errorf("command = %q, want it to contain %q", command, want)
		}
	}
}

func TestGitDeleteBranchForce(t *testing.T) {
	var command string

	sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, "", &command))

	if err := sandbox.Git.DeleteBranch(context.Background(), "stale", &GitDeleteBranchOpts{Force: true}); err != nil {
		t.Fatalf("DeleteBranch failed: %v", err)
	}
	if !strings.Contains(command, "branch -D 'stale'") {
		t.Errorf("command = %q, want branch -D 'stale'", command)
	}
}

func TestShellQuoteEscapesSingleQuotes(t *testing.T) {
	cases := map[string]string{
		"simple":     "'simple'",
		"with space": "'with space'",
		"it's":       `'it'\''s'`,
		"$(whoami)":  "'$(whoami)'",
	}

	for in, want := range cases {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGitCommandFailureReturnsExitError(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeStreamFrames(t, w,
			map[string]interface{}{
				"event": map[string]interface{}{"start": map[string]interface{}{"pid": 1}},
			},
			map[string]interface{}{
				"event": map[string]interface{}{
					"data": map[string]interface{}{"stderr": []byte("fatal: not a git repository")},
				},
			},
			map[string]interface{}{
				"event": map[string]interface{}{
					"end": map[string]interface{}{"exitCode": 128, "exited": true},
				},
			},
		)
	})

	sandbox := newTestSandbox(t, "0.5.7", handler)

	err := sandbox.Git.Init(context.Background(), "/tmp/repo", nil)
	if err == nil {
		t.Fatal("expected an error for a failing git command")
	}

	exitErr, ok := err.(*CommandExitError)
	if !ok {
		t.Fatalf("error = %T, want *CommandExitError", err)
	}
	if exitErr.ExitCode != 128 {
		t.Errorf("ExitCode = %d, want 128", exitErr.ExitCode)
	}
}

func TestGitDangerouslyAuthenticateWritesCredentials(t *testing.T) {
	var command string

	sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, "", &command))

	if err := sandbox.Git.DangerouslyAuthenticate(context.Background(), "user", "token123", nil); err != nil {
		t.Fatalf("DangerouslyAuthenticate failed: %v", err)
	}

	if !strings.Contains(command, "credential.helper store") {
		t.Errorf("command = %q, want the credential helper to be configured", command)
	}
	home := t.TempDir()
	runGitCredentialCommand(t, home, command, "")
	out := runGitCredentialCommand(t, home, "git credential fill", "protocol=https\nhost=github.com\n\n")
	if !strings.Contains(out, "username=user\n") || !strings.Contains(out, "password=token123\n") {
		t.Fatalf("default credentials did not round trip: %q", out)
	}
}

// ensure json stays referenced by helpers in this file.
var _ = json.Marshal

// runGitCredentialCommand exercises emitted shell commands with an isolated home.
func runGitCredentialCommand(t *testing.T, home, command, input string) string {
	t.Helper()
	cmd := exec.Command("sh", "-c", command)
	cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+home+"/.gitconfig", "GIT_TERMINAL_PROMPT=0")
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("credential command failed: %v: %s", err, out)
	}
	return string(out)
}

func TestGitCloneCredentialsMatchRepositoryHost(t *testing.T) {
	for _, tc := range []struct{ repo, query string }{
		{"https://gitlab.com/group/repo.git", "protocol=https\nhost=gitlab.com\n\n"},
		{"http://git.example.test:8080/group/repo.git", "protocol=http\nhost=git.example.test:8080\n\n"},
	} {
		t.Run(tc.repo, func(t *testing.T) {
			home := t.TempDir()
			var commands []string
			sandbox := newTestSandbox(t, "0.5.7", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/Start") {
					http.NotFound(w, r)
					return
				}
				body := readStreamRequest(t, r)
				process := body["process"].(map[string]interface{})
				args := process["args"].([]interface{})
				commands = append(commands, args[2].(string))
				writeStreamFrames(t, w,
					map[string]interface{}{"event": map[string]interface{}{"start": map[string]interface{}{"pid": 1}}},
					map[string]interface{}{"event": map[string]interface{}{"end": map[string]interface{}{"exitCode": 0, "exited": true}}},
				)
			}))
			err := sandbox.Git.Clone(context.Background(), tc.repo, "/repo", &GitCloneOpts{DangerouslyStoreCredentials: true,
				Username: "test-user", Password: "test-password"})
			if err != nil {
				t.Fatal(err)
			}
			if len(commands) != 2 {
				t.Fatalf("got %d commands, want authentication and clone", len(commands))
			}
			runGitCredentialCommand(t, home, commands[0], "")
			out := runGitCredentialCommand(t, home, "git credential fill", tc.query)
			if !strings.Contains(out, "username=test-user\n") || !strings.Contains(out, "password=test-password\n") {
				t.Fatalf("credentials did not round trip: %q", out)
			}
			if !strings.Contains(commands[1], tc.repo) || strings.Contains(commands[1], "test-password") {
				t.Fatalf("clone should retain the original URL without credentials")
			}
		})
	}
}

func TestGitCredentialTargetsRoundTrip(t *testing.T) {
	home := t.TempDir()
	var command string
	sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, "", &command))
	for _, tc := range []struct {
		target                    GitCredentialOpts
		username, password, query string
	}{
		{GitCredentialOpts{}, "test-user", "test-password", "protocol=https\nhost=github.com\n\n"},
		{GitCredentialOpts{Host: "gitlab.com"}, "user@example.test", "synthetic:p@ss/'$word%", "protocol=https\nhost=gitlab.com\n\n"},
		{GitCredentialOpts{Host: "git.example.test:8080", Protocol: "http"}, "test-user", "test-password", "protocol=http\nhost=git.example.test:8080\n\n"},
	} {
		if err := sandbox.Git.DangerouslyAuthenticate(context.Background(), tc.username, tc.password, nil, tc.target); err != nil {
			t.Fatal(err)
		}
		runGitCredentialCommand(t, home, command, "")
		out := runGitCredentialCommand(t, home, "git credential fill", tc.query)
		if !strings.Contains(out, "username="+tc.username+"\n") || !strings.Contains(out, "password="+tc.password+"\n") {
			t.Fatal("credentials did not round trip")
		}
	}
	// Adding other hosts must not erase the default host's credentials.
	out := runGitCredentialCommand(t, home, "git credential fill", "protocol=https\nhost=github.com\n\n")
	if !strings.Contains(out, "password=test-password\n") {
		t.Fatal("existing credentials were lost")
	}
}

func TestGitCredentialRejectsFieldInjection(t *testing.T) {
	for _, tc := range []struct {
		target             GitCredentialOpts
		username, password string
	}{
		{GitCredentialOpts{Host: "gitlab.com\nusername=other"}, "test-user", "test-password"},
		{GitCredentialOpts{Protocol: "https\rhost=other"}, "test-user", "test-password"},
		{GitCredentialOpts{}, "test-user\npassword=other", "test-password"},
		{GitCredentialOpts{}, "test-user", "test-password\x00"},
	} {
		var command string
		sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, "", &command))
		err := sandbox.Git.DangerouslyAuthenticate(context.Background(), tc.username, tc.password, nil, tc.target)
		if _, ok := err.(*InvalidArgumentError); !ok {
			t.Fatalf("got %T, want InvalidArgumentError", err)
		}
		if command != "" {
			t.Fatal("invalid credentials must not execute commands")
		}
	}
}

func TestGitCloneAcceptsPublicTransports(t *testing.T) {
	for _, repo := range []string{"https://gitlab.com/group/public.git", "https://git.example.test/public.git", "ssh://git@git.example.test/public.git", "git@git.example.test:group/public.git", "/tmp/public.git"} {
		t.Run(repo, func(t *testing.T) {
			var command string
			sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, "", &command))
			if err := sandbox.Git.Clone(context.Background(), repo, "/repo", nil); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(command, "git clone ") || !strings.Contains(command, repo) {
				t.Fatalf("unexpected clone command: %q", command)
			}
		})
	}
}

func TestGitCloneDoesNotPersistCredentialsByDefault(t *testing.T) {
	commands := make(chan string, 8)
	sandbox := newTestSandbox(t, "0.5.7", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var command string
		gitStreamServer(t, "", &command).ServeHTTP(w, r)
		commands <- command
	}))
	if err := sandbox.Git.Clone(context.Background(), "https://example.test/org/repo.git", "/work/repo", &GitCloneOpts{Username: "synthetic-user", Password: "synthetic-password"}); err != nil {
		t.Fatal(err)
	}
	command := <-commands
	if strings.Contains(command, "credential.helper store") || strings.Contains(command, "credential approve") || !strings.Contains(command, " clone ") {
		t.Errorf("clone must authenticate in its own command without persisting credentials: %s", command)
	}
}

func TestGitCreateBranchChecksOut(t *testing.T) {
	var command string
	sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, "", &command))
	if err := sandbox.Git.CreateBranch(context.Background(), "feature", nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(command, "checkout -b 'feature'") {
		t.Fatalf("branch must be selected: %s", command)
	}
}

func TestGitRequestWorkingDirectoryAndEnvironment(t *testing.T) {
	var bodies []map[string]interface{}
	sandbox := newTestSandbox(t, "0.5.7", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := readStreamRequest(t, r)
		bodies = append(bodies, body)
		writeStreamFrames(t, w, map[string]interface{}{"event": map[string]interface{}{"start": map[string]interface{}{"pid": 1}}}, map[string]interface{}{"event": map[string]interface{}{"end": map[string]interface{}{"exitCode": 0, "exited": true}}})
	}))
	opts := &GitRequestOpts{Cwd: "/work/repo", Envs: map[string]string{"CUSTOM": "value"}}
	if err := sandbox.Git.Add(context.Background(), ".", opts); err != nil {
		t.Fatal(err)
	}
	if err := sandbox.Git.RemoteSetURL(context.Background(), "origin", "https://example.test/repo", "/explicit", opts); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"/work/repo", "/explicit"} {
		p := bodies[i]["process"].(map[string]interface{})
		if p["cwd"] != want {
			t.Errorf("cwd=%v want %s", p["cwd"], want)
		}
		if p["envs"].(map[string]interface{})["CUSTOM"] != "value" {
			t.Errorf("env not forwarded: %v", p)
		}
	}
}

func TestGitCloneCommitUsesResolvedDestination(t *testing.T) {
	var lastCwd string
	sandbox := newTestSandbox(t, "0.5.7", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := readStreamRequest(t, r)
		lastCwd = body["process"].(map[string]interface{})["cwd"].(string)
		writeStreamFrames(t, w, map[string]interface{}{"event": map[string]interface{}{"start": map[string]interface{}{"pid": 1}}}, map[string]interface{}{"event": map[string]interface{}{"end": map[string]interface{}{"exitCode": 0, "exited": true}}})
	}))
	err := sandbox.Git.Clone(context.Background(), "https://example.test/repo", "repo", &GitCloneOpts{GitRequestOpts: GitRequestOpts{Cwd: "/work"}, Commit: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	if lastCwd != "/work/repo" {
		t.Fatalf("checkout cwd=%s", lastCwd)
	}
}

func TestGitCloneEmbeddedCredentialsAreEphemeral(t *testing.T) {
	var command string
	sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, "", &command))
	if err := sandbox.Git.Clone(context.Background(), "https://fixture:synthetic-password@example.test/repo.git", "/repo", nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(command, "synthetic-password") || strings.Contains(command, "fixture@") {
		t.Fatal("embedded credentials remained in clone command")
	}
}

func TestGitExtendedInitAndRemote(t *testing.T) {
	var command string
	sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, "", &command))
	if err := sandbox.Git.InitWithOptions(context.Background(), "/repo", &GitInitOpts{Bare: true, InitialBranch: "trunk"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(command, "--bare") || !strings.Contains(command, "--initial-branch 'trunk'") {
		t.Fatalf("init=%s", command)
	}
	if err := sandbox.Git.RemoteAddWithOptions(context.Background(), "origin", "https://example.test/repo", &GitRemoteAddOpts{Fetch: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(command, "remote add -f") {
		t.Fatalf("remote=%s", command)
	}
}

func TestGitLocalConfigUsesCwd(t *testing.T) {
	sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, "Ada", nil))
	opts := &GitConfigOpts{GitRequestOpts: GitRequestOpts{Cwd: "/work/repo"}, Scope: "local"}
	if err := sandbox.Git.SetConfig(context.Background(), "user.name", "Ada", "", opts); err != nil {
		t.Fatal(err)
	}
	if value, ok, err := sandbox.Git.GetConfig(context.Background(), "user.name", "", opts); err != nil || !ok || value != "Ada" {
		t.Fatalf("value=%s ok=%t err=%v", value, ok, err)
	}
}

func TestGitCloneEphemeralHelperWorksWithGit(t *testing.T) {
	var command string
	sandbox := newTestSandbox(t, "0.5.7", gitStreamServer(t, "", &command))
	if err := sandbox.Git.Clone(context.Background(), "https://example.test/repo", "/repo", &GitCloneOpts{Username: "fixture-user", Password: "fixture-password"}); err != nil {
		t.Fatal(err)
	}
	index := strings.LastIndex(command, " clone ")
	if index < 0 {
		t.Fatalf("missing clone command")
	}
	cmd := exec.Command("/bin/sh", "-c", command[:index]+" credential fill")
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "SDK_GIT_USERNAME=fixture-user", "SDK_GIT_PASSWORD=fixture-password")
	cmd.Stdin = strings.NewReader("protocol=https\nhost=example.test\n\n")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "username=fixture-user\n") || !strings.Contains(string(out), "password=fixture-password\n") {
		t.Fatal("ephemeral helper did not supply credentials")
	}
}
