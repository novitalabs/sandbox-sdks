package core

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestLatestAlphaCreateLifecycle(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		for _, tc := range []struct {
			name      string
			metadata  map[string]string
			timeout   int32
			wantLong  bool
			wantPause bool
		}{
			{"default", nil, 0, true, false},
			{"finite", nil, 300, false, false},
			{"idle", map[string]string{"idle_timeout": "60", "label": "keep"}, 0, true, true},
		} {
			t.Run(tc.name+map[bool]string{true: "/legacy", false: "/modern"}[legacy], func(t *testing.T) {
				c := reportClient(legacy, func(r *http.Request) (*http.Response, error) {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					if body["secure"] != true {
						t.Errorf("secure = %v", body["secure"])
					}
					if body["autoPause"] != tc.wantPause {
						t.Errorf("autoPause = %v", body["autoPause"])
					}
					if legacy {
						if tc.wantLong {
							m, _ := body["metadata"].(map[string]any)
							if m["long_running"] != "true" {
								t.Errorf("metadata = %v", m)
							}
						}
					} else {
						if body["longRunning"] != tc.wantLong {
							t.Errorf("longRunning = %v", body["longRunning"])
						}
						if tc.wantPause {
							if body["idleTimeout"] != float64(60) {
								t.Errorf("idleTimeout = %v", body["idleTimeout"])
							}
							a, _ := body["autoResume"].(map[string]any)
							if a["enabled"] != true {
								t.Errorf("autoResume = %v", a)
							}
						}
					}
					return reportResponse(200, `{"sandboxID":"test","envdVersion":"0.5.7"}`), nil
				})
				_, err := c.CreateSandbox(context.Background(), &SandboxOpts{Template: "base", Timeout: tc.timeout, Metadata: tc.metadata})
				if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestLatestAlphaNetworkOmission(t *testing.T) {
	raw, err := json.Marshal(SandboxNetworkConfig{AllowOut: []string{"example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	json.Unmarshal(raw, &body)
	if _, ok := body["allowPublicTraffic"]; ok {
		t.Errorf("implicit ingress policy: %s", raw)
	}
}

func TestLatestAlphaLongRunningTimeoutRejected(t *testing.T) {
	posts := 0
	c := reportClient(false, func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost {
			posts++
			return reportResponse(204, ``), nil
		}
		return reportResponse(200, `{"sandboxID":"test","metadata":{"long_running":"true"}}`), nil
	})
	if err := c.SetSandboxTimeout(context.Background(), "test", 1001); err == nil {
		t.Error("expected long-running rejection")
	}
	if posts != 0 {
		t.Errorf("posted timeout %d times", posts)
	}
}

func TestLatestAlphaTemplateResources(t *testing.T) {
	c := reportClient(false, func(r *http.Request) (*http.Response, error) {
		return reportResponse(200, `{"templateID":"test","builds":[{"buildID":"latest","cpuCount":4,"memoryMB":8192,"diskSizeMB":20480,"envdVersion":"0.5.7"}]}`), nil
	})
	info, err := c.Templates().Get(context.Background(), "test")
	if err != nil {
		t.Fatal(err)
	}
	if info.CPUCount != 4 || info.MemoryMB != 8192 || info.DiskSizeMB != 20480 || info.EnvdVersion != "0.5.7" {
		t.Errorf("resources = %+v", info)
	}
}

func TestLatestAlphaResetAdoptsEnvdToken(t *testing.T) {
	c := reportClient(false, func(r *http.Request) (*http.Response, error) {
		return reportResponse(200, `{"envdAccessToken":"synthetic-envd-token"}`), nil
	})
	s, err := newSandboxFromInfo(c, &SandboxInfo{SandboxID: "test", EnvdVersion: "0.5.7"}, &SandboxOpts{})
	if err != nil {
		t.Fatal(err)
	}
	ok, err := s.Reset(context.Background(), ResetOptions{})
	if err != nil || !ok {
		t.Fatalf("reset = %v %v", ok, err)
	}
	if s.AccessToken() != "synthetic-envd-token" {
		t.Errorf("envd token not adopted")
	}
	if s.Headers()["X-Access-Token"] != "synthetic-envd-token" {
		t.Error("envd headers not updated")
	}
}

func TestLatestAlphaInstanceConnectTokens(t *testing.T) {
	for _, body := range []string{`{"envdAccessToken":"synthetic-new","trafficAccessToken":""}`, `{"envdAccessToken":"","trafficAccessToken":null}`, `{}`} {
		c := reportClient(false, func(r *http.Request) (*http.Response, error) { return reportResponse(200, body), nil })
		s, err := newSandboxFromInfo(c, &SandboxInfo{SandboxID: "test", EnvdAccessToken: "synthetic-old", TrafficAccessToken: "synthetic-traffic"}, &SandboxOpts{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.Connect(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if body == `{"envdAccessToken":"synthetic-new","trafficAccessToken":""}` {
			if s.AccessToken() != "synthetic-new" || s.TrafficAccessToken() != "" {
				t.Error("connect did not adopt token update and clear public traffic token")
			}
		} else if s.AccessToken() != "synthetic-old" || s.TrafficAccessToken() != "synthetic-traffic" {
			t.Error("omitted tokens should be preserved")
		}
	}
}

func TestLatestAlphaTokenUsedByExistingClients(t *testing.T) {
	c := reportClient(false, func(r *http.Request) (*http.Response, error) {
		return reportResponse(200, `{"envdAccessToken":"synthetic-updated"}`), nil
	})
	s, err := newSandboxFromInfo(c, &SandboxInfo{SandboxID: "test", EnvdVersion: "0.5.7", EnvdAccessToken: "synthetic-original"}, &SandboxOpts{})
	if err != nil {
		t.Fatal(err)
	}
	// Construct a service caller before reset to detect stale captured credentials.
	caller := newServiceCaller(s, filesystemService, s.Files.headersFor(Username{}))
	transport := reportTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("X-Access-Token") != "synthetic-updated" {
			t.Error("stale credential on envd request")
		}
		return reportResponse(200, `{}`), nil
	})
	s.rpc.http.Transport = transport
	s.rest.http.Transport = transport
	if _, err = s.Reset(context.Background(), ResetOptions{}); err != nil {
		t.Fatal(err)
	}
	if err = caller.call(context.Background(), "Stat", map[string]string{"path": "/tmp"}, nil); err != nil {
		t.Fatal(err)
	}
	response, err := s.rest.do(context.Background(), http.MethodGet, "/health", nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if _, err = s.Files.Read(context.Background(), "/tmp/test", nil); err != nil {
		t.Fatal(err)
	}
	for _, headers := range []map[string]string{s.Commands.headersFor(""), (&PtyHandle{sandbox: s}).headersFor(""), s.Headers()} {
		if headers["X-Access-Token"] != "synthetic-updated" {
			t.Error("stale derived headers")
		}
	}
}

func TestLatestAlphaConnectRequestTimeout(t *testing.T) {
	c := reportClient(false, func(r *http.Request) (*http.Response, error) {
		d, ok := r.Context().Deadline()
		left := time.Until(d)
		if !ok || left > time.Second || left < 500*time.Millisecond {
			t.Errorf("connect deadline = %v", left)
		}
		return reportResponse(200, `{}`), nil
	})
	if _, err := c.ConnectSandbox(context.Background(), "test", &SandboxOpts{RequestTimeoutMs: Int(1000)}); err != nil {
		t.Fatal(err)
	}
}
