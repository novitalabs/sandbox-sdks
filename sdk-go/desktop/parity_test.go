package desktop

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/novitalabs/sandbox-sdks/sdk-go/core"
)

func TestWindowQueriesReturnTransportErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "offline", 503) }))
	defer server.Close()
	config, err := core.NewConnectionConfig(&core.SandboxOpts{SandboxURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	inner, err := core.NewSandboxFromConfig(config, &core.SandboxInfo{SandboxID: "test", EnvdVersion: "0.5.7"})
	if err != nil {
		t.Fatal(err)
	}
	s := &Sandbox{Sandbox: inner}
	for name, call := range map[string]func() (string, error){
		"focus": func() (string, error) { return s.CurrentWindowID(context.Background()) },
		"title": func() (string, error) { return s.WindowTitle(context.Background(), "123") },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("query panicked instead of returning error: %v", p)
				}
			}()
			value, err := call()
			if err == nil || value != "" {
				t.Fatalf("got %q, %v", value, err)
			}
		})
	}
}

func TestVNCDefaultAutoConnect(t *testing.T) {
	config, err := core.NewConnectionConfig(&core.SandboxOpts{Domain: "example.test"})
	if err != nil {
		t.Fatal(err)
	}
	inner, err := core.NewSandboxFromConfig(config, &core.SandboxInfo{SandboxID: "test", EnvdVersion: "0.5.7"})
	if err != nil {
		t.Fatal(err)
	}
	v := newVNCServer(&Sandbox{Sandbox: inner})
	v.running = true
	value, err := v.URL(VNCURLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	if target.Query().Get("autoconnect") != "true" {
		t.Fatalf("default URL does not autoconnect: %s", value)
	}
}

func TestVNCExplicitDisableAutoConnect(t *testing.T) {
	config, _ := core.NewConnectionConfig(&core.SandboxOpts{Domain: "example.test"})
	inner, _ := core.NewSandboxFromConfig(config, &core.SandboxInfo{SandboxID: "test", EnvdVersion: "0.5.7"})
	v := newVNCServer(&Sandbox{Sandbox: inner})
	v.running = true
	disabled := false
	value, err := v.URL(VNCURLOptions{AutoConnectOverride: &disabled})
	if err != nil {
		t.Fatal(err)
	}
	target, _ := url.Parse(value)
	if target.Query().Get("autoconnect") != "false" {
		t.Fatalf("explicit disable ignored: %s", value)
	}
}

func TestWriteDelayDefaultsAndExplicitZero(t *testing.T) {
	zero := time.Duration(0)
	for _, tc := range []struct {
		name string
		opts WriteOptions
		want string
	}{
		{"default", WriteOptions{}, "--delay 75"},
		{"zero", WriteOptions{DelayOverride: &zero}, "--delay 0"},
		{"legacy", WriteOptions{Delay: 20 * time.Millisecond}, "--delay 20"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var command string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				var body struct {
					Process struct {
						Args []string `json:"args"`
					} `json:"process"`
				}
				if len(raw) > 5 {
					json.Unmarshal(raw[5:], &body)
					if len(body.Process.Args) == 3 {
						command = body.Process.Args[2]
					}
				}
				http.Error(w, "offline", 503)
			}))
			defer server.Close()
			cfg, _ := core.NewConnectionConfig(&core.SandboxOpts{SandboxURL: server.URL})
			inner, _ := core.NewSandboxFromConfig(cfg, &core.SandboxInfo{SandboxID: "test", EnvdVersion: "0.5.7"})
			s := &Sandbox{Sandbox: inner}
			if err := s.Write(context.Background(), "text", tc.opts); err == nil {
				t.Fatal("expected transport error")
			}
			if !strings.Contains(command, tc.want) {
				t.Fatalf("typing command=%s want %s", command, tc.want)
			}
		})
	}
}
