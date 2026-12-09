package core

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestCreateImageReusesTemplate(t *testing.T) {
	var alias string
	server := newIPv4Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/templates/aliases/") {
			alias = strings.TrimPrefix(r.URL.Path, "/templates/aliases/")
			w.WriteHeader(200)
			return
		}
		if r.URL.Path != "/sandboxes" {
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if alias == "" || body["templateID"] != alias {
			t.Errorf("image did not resolve template: %v", body)
		}
		if _, ok := body["image"]; ok {
			t.Error("image sent without client build workflow")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"sandboxID":"test","templateID":"built","envdVersion":"0.5.7"}`))
	}))
	c, err := NewClient(&SandboxOpts{APIKey: "fixture", APIURL: server.URL, Domain: "example.test"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.CreateSandbox(context.Background(), &SandboxOpts{Image: "alpine"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestImageCacheSeparatesInheritedDefaults(t *testing.T) {
	var aliases []string
	server := newIPv4Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aliases = append(aliases, r.URL.Path)
		w.WriteHeader(200)
	}))
	c, err := NewClient(&SandboxOpts{APIKey: "fixture", APIURL: server.URL, Domain: "example.test"})
	if err != nil {
		t.Fatal(err)
	}
	disabled := false
	for _, build := range []*SandboxImageBuildOptions{nil, {BuildOptions: BuildOptions{InheritImageConfig: &disabled}}} {
		if _, err = c.resolveSandboxImage(context.Background(), &SandboxOpts{Image: "alpine", Build: build}); err != nil {
			t.Fatal(err)
		}
	}
	if aliases[0] == aliases[1] {
		t.Fatal("inherited defaults and explicit offline configuration share cache identity")
	}
}

func TestInvalidLifecycleDoesNotResolveImage(t *testing.T) {
	calls := 0
	server := newIPv4Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(500) }))
	c, err := NewClient(&SandboxOpts{APIKey: "fixture", APIURL: server.URL, Domain: "example.test"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.CreateSandbox(context.Background(), &SandboxOpts{Image: "alpine", Timeout: -1})
	if err == nil {
		t.Fatal("invalid timeout accepted")
	}
	if calls != 0 {
		t.Fatalf("invalid request made %d image requests", calls)
	}
}

func TestCreateImageBuildsBeforeSandbox(t *testing.T) {
	var trigger map[string]any
	var alias string
	server := newIPv4Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/templates/aliases/"):
			alias = strings.TrimPrefix(r.URL.Path, "/templates/aliases/")
			w.WriteHeader(404)
		case r.URL.Path == "/v3/templates":
			json.NewEncoder(w).Encode(map[string]any{"templateID": "built-template", "buildID": "build-id"})
		case r.URL.Path == "/v2/templates/built-template/builds/build-id":
			json.NewDecoder(r.Body).Decode(&trigger)
			w.WriteHeader(204)
		case r.URL.Path == "/templates/built-template/builds/build-id/status":
			json.NewEncoder(w).Encode(map[string]any{"templateID": "built-template", "buildID": "build-id", "status": "ready"})
		case r.URL.Path == "/sandboxes":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if trigger == nil || body["templateID"] != "built-template" {
				t.Errorf("sandbox preceded template build: %v", body)
			}
			json.NewEncoder(w).Encode(map[string]any{"sandboxID": "test", "templateID": "built-template", "envdVersion": "0.5.7"})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	c, err := NewClient(&SandboxOpts{APIKey: "fixture", APIURL: server.URL, Domain: "example.test"})
	if err != nil {
		t.Fatal(err)
	}
	disabled := false
	opts := &SandboxOpts{Image: "alpine", Build: &SandboxImageBuildOptions{Cmd: "python app.py", PatchCmd: "echo patch", BuildOptions: BuildOptions{InheritImageConfig: &disabled}}}
	if _, err = c.CreateSandbox(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if trigger["startCmd"] != "python app.py" || trigger["readyCmd"] != "true" || trigger["preBootScript"] != "echo patch" {
		t.Fatalf("trigger=%v", trigger)
	}
	if alias == "" || opts.Image != "alpine" || opts.Template != "" {
		t.Fatal("missing alias or options mutated")
	}
}
