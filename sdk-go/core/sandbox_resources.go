package core

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
)

// SandboxResourceTargets specifies absolute totals, not increments. Memory and
// disk use GiB and must convert to exact MiB. Server limits still apply.
type SandboxResourceTargets struct {
	CPU       *int
	MemoryGiB *float64
	DiskGiB   *float64
}

// SandboxResizeItem describes a resource outcome, including partial failures.
// Status is applied, skipped, failed, or unknown (not confirmed by the node).
type SandboxResizeItem struct {
	Status    string  `json:"status"`
	Requested float64 `json:"requested"`
	Previous  float64 `json:"previous"`
	Current   float64 `json:"current"`
	Unit      string  `json:"unit"`
	Code      int     `json:"code"`
	Reason    string  `json:"reason,omitempty"`
	Message   string  `json:"message,omitempty"`
}

type SandboxResizeResult struct {
	CPU    *SandboxResizeItem `json:"cpu,omitempty"`
	Memory *SandboxResizeItem `json:"memory,omitempty"`
	Disk   *SandboxResizeItem `json:"disk,omitempty"`
}

// Int and Float64 construct optional numeric values.
func Int(v int) *int             { return &v }
func Float64(v float64) *float64 { return &v }

const CustomCreateRequestTimeoutMS = 360000
const maxSafeResourceInteger = 9007199254740991

func toAPIResourceTargets(t SandboxResourceTargets) (map[string]int64, error) {
	body := map[string]int64{}
	invalid := func(reason string) (map[string]int64, error) {
		return nil, &InvalidArgumentError{Argument: "resources", Reason: reason}
	}
	if t.CPU != nil {
		if *t.CPU <= 0 || int64(*t.CPU) > maxSafeResourceInteger {
			return invalid("cpu must be a positive safe integer")
		}
		body["vcpu"] = int64(*t.CPU)
	}
	for _, field := range []struct {
		name  string
		value *float64
	}{{"memory_mb", t.MemoryGiB}, {"disk_size_mb", t.DiskGiB}} {
		if field.value == nil {
			continue
		}
		n := *field.value * 1024
		if math.IsNaN(n) || math.IsInf(n, 0) || n <= 0 || n > maxSafeResourceInteger || math.Trunc(n) != n {
			return invalid("memory and disk must be positive exact MiB values expressed in GiB")
		}
		body[field.name] = int64(n)
	}
	if len(body) == 0 {
		return invalid("at least one resource target is required")
	}
	return body, nil
}

// ResizeSandbox changes absolute resource totals. HTTP 207 is a successful
// response with per-resource failures; inspect each returned item's status.
func (c *Client) ResizeSandbox(ctx context.Context, id string, targets SandboxResourceTargets) (*SandboxResizeResult, error) {
	body, err := toAPIResourceTargets(targets)
	if err != nil {
		return nil, err
	}
	if c.connection.IsLegacyDomain {
		return nil, &UnsupportedError{Operation: "Sandbox.Resize", Reason: "requires a modern domain"}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	res, err := c.do(ctx, http.MethodPost, "/sandboxes/"+url.PathEscape(id)+"/resize", "", bytesReader(raw))
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if err = c.checkResponse(res); err != nil {
		return nil, err
	}
	var result SandboxResizeResult
	if err = json.NewDecoder(res.Body).Decode(&result); err != nil {
		return nil, err
	}
	if result.CPU != nil {
		result.CPU.Unit = "cores"
	}
	for _, item := range []*SandboxResizeItem{result.Memory, result.Disk} {
		if item != nil {
			item.Requested /= 1024
			item.Previous /= 1024
			item.Current /= 1024
			item.Unit = "GiB"
		}
	}
	return &result, nil
}

func (s *Sandbox) Resize(ctx context.Context, targets SandboxResourceTargets) (*SandboxResizeResult, error) {
	return s.client.ResizeSandbox(ctx, s.sandboxID, targets)
}
func (s *Sandbox) SetTimeout(ctx context.Context, timeoutMs int64) error {
	return s.client.SetSandboxTimeout(ctx, s.sandboxID, timeoutMs)
}
