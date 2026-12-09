package core

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"testing"
	"time"
)

func TestResourceCreateAndResizeWire(t *testing.T) {
	c := reportClient(false, func(r *http.Request) (*http.Response, error) {
		var b map[string]any
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Fatal(err)
		}
		if r.URL.Path == "/sandboxes/custom" {
			b = b["resources"].(map[string]any)
			d, ok := r.Context().Deadline()
			if !ok || time.Until(d) < 359*time.Second || time.Until(d) > 360*time.Second {
				t.Errorf("custom create deadline = %v", d)
			}
		} else if r.URL.Path != "/sandboxes/test/resize" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if b["vcpu"] != float64(4) || b["memory_mb"] != float64(1536) || b["disk_size_mb"] != float64(20480) {
			t.Errorf("resources = %v", b)
		}
		if r.URL.Path == "/sandboxes/custom" {
			return reportResponse(200, `{"sandboxID":"test"}`), nil
		}
		return reportResponse(207, `{"cpu":{"status":"applied","requested":4,"previous":2,"current":4,"code":200},"memory":{"status":"unknown","requested":1536,"previous":1024,"current":1536,"code":202},"disk":{"status":"failed","requested":20480,"previous":10240,"current":10240,"code":400,"reason":"decrease_not_supported","message":"synthetic failure"}}`), nil
	})
	targets := SandboxResourceTargets{CPU: Int(4), MemoryGiB: Float64(1.5), DiskGiB: Float64(20)}
	if _, err := c.CreateSandbox(context.Background(), &SandboxOpts{Template: "base", Resources: &targets}); err != nil {
		t.Fatal(err)
	}
	result, err := c.ResizeSandbox(context.Background(), "test", targets)
	if err != nil {
		t.Fatal(err)
	}
	if result.CPU.Unit != "cores" || result.CPU.Current != 4 || result.Memory.Current != 1.5 || result.Memory.Unit != "GiB" || result.Memory.Status != "unknown" || result.Disk.Current != 10 || result.Disk.Reason != "decrease_not_supported" {
		t.Errorf("result = %+v %+v %+v", result.CPU, result.Memory, result.Disk)
	}
}

func TestResourceValidationBeforeHTTP(t *testing.T) {
	for _, targets := range []SandboxResourceTargets{{}, {CPU: Int(0)}, {CPU: Int(-1)}, {MemoryGiB: Float64(0)}, {MemoryGiB: Float64(0.1)}, {DiskGiB: Float64(math.NaN())}, {DiskGiB: Float64(math.Inf(1))}} {
		c := reportClient(false, func(r *http.Request) (*http.Response, error) {
			t.Error("invalid request reached server")
			return reportResponse(200, `{}`), nil
		})
		if _, err := c.ResizeSandbox(context.Background(), "test", targets); err == nil {
			t.Errorf("accepted %+v", targets)
		}
		if _, err := c.CreateSandbox(context.Background(), &SandboxOpts{Template: "base", Resources: &targets}); err == nil {
			t.Errorf("accepted create %+v", targets)
		}
	}
}

func TestTemplateBuildDiskSize(t *testing.T) {
	for _, size := range []*int{nil, Int(2048), Int(1025), Int(0), Int(1023)} {
		calls := 0
		c := reportClient(false, func(r *http.Request) (*http.Response, error) {
			calls++
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			if size == nil {
				if _, ok := b["diskSizeMB"]; ok {
					t.Error("disk default sent")
				}
			} else if b["diskSizeMB"] != float64(*size) {
				t.Errorf("disk size = %v", b)
			}
			return reportResponse(200, `{"templateID":"test","buildID":"build"}`), nil
		})
		_, err := c.Templates().requestBuild(context.Background(), "test", BuildOptions{DiskSizeMB: size})
		invalid := size != nil && *size < 1024
		if (err != nil) != invalid || (invalid && calls != 0) {
			t.Errorf("size %v err %v calls %d", size, err, calls)
		}
	}
}

func TestResourceRequestTimeoutOverrides(t *testing.T) {
	for _, clientTimeout := range []*int{nil, Int(2000)} {
		for _, callTimeout := range []*int{nil, Int(1000)} {
			c := reportClient(false, func(r *http.Request) (*http.Response, error) {
				want := 360 * time.Second
				if clientTimeout != nil {
					want = 2 * time.Second
				}
				if callTimeout != nil {
					want = time.Second
				}
				d, ok := r.Context().Deadline()
				left := time.Until(d)
				if !ok || left > want || left < want-500*time.Millisecond {
					t.Errorf("deadline %v want %v", left, want)
				}
				return reportResponse(200, `{"sandboxID":"test"}`), nil
			})
			c.opts = &SandboxOpts{RequestTimeoutMs: clientTimeout}
			for _, inherit := range []bool{false, true} {
				opts := &SandboxOpts{Template: "base", Resources: &SandboxResourceTargets{CPU: Int(2)}, RequestTimeoutMs: callTimeout}
				if inherit {
					opts = c.inheritOptions(opts)
				}
				if _, err := c.CreateSandbox(context.Background(), opts); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestResourceResizeErrors(t *testing.T) {
	for _, status := range []int{400, 401, 404, 409, 412} {
		c := reportClient(false, func(r *http.Request) (*http.Response, error) {
			return reportResponse(status, `{"message":"synthetic rejection"}`), nil
		})
		_, err := c.ResizeSandbox(context.Background(), "test", SandboxResourceTargets{CPU: Int(2)})
		switch status {
		case 400:
			if _, ok := err.(*InvalidArgumentError); !ok {
				t.Errorf("400 = %T", err)
			}
		case 401:
			if _, ok := err.(*AuthenticationError); !ok {
				t.Errorf("401 = %T", err)
			}
		case 404:
			if _, ok := err.(*SandboxNotFoundError); !ok {
				t.Errorf("404 = %T", err)
			}
		default:
			e, ok := err.(*SandboxError)
			if !ok || e.StatusCode != status {
				t.Errorf("%d = %v", status, err)
			}
		}
	}
	c := reportClient(true, func(r *http.Request) (*http.Response, error) {
		t.Error("legacy resource request")
		return reportResponse(200, `{}`), nil
	})
	if _, err := c.CreateSandbox(context.Background(), &SandboxOpts{Template: "base", Resources: &SandboxResourceTargets{CPU: Int(2)}}); err == nil {
		t.Error("legacy custom create accepted")
	}
}

func TestInvalidTemplateDiskDoesNotReadRegistry(t *testing.T) {
	calls := 0
	c := reportClient(false, func(r *http.Request) (*http.Response, error) {
		t.Error("invalid disk reached control plane")
		return reportResponse(200, `{}`), nil
	})
	_, err := c.Templates().BuildTemplateInBackground(context.Background(), "test", NewTemplateBuilder().FromImage("example/image:latest"), BuildOptions{DiskSizeMB: Int(0), ImageConfigResolver: func(context.Context, string, *RegistryConfig) (*ImageConfig, error) {
		calls++
		return &ImageConfig{}, nil
	}})
	if err == nil {
		t.Error("accepted invalid disk size")
	}
	if calls != 0 {
		t.Error("invalid disk caused registry access")
	}
}
