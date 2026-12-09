package core

import (
	"encoding/json"
	"strconv"
)

type resolvedLifecycle struct {
	timeout     *int32
	longRunning bool
	idleTimeout *int32
	onTimeout   SandboxOnTimeout
	autoResume  bool
}

// Int32 returns a pointer for optional second counts.
func Int32(v int32) *int32 { return &v }

func lifecycleError(reason string) error {
	return &InvalidArgumentError{Argument: "lifecycle", Reason: reason}
}

func metadataSeconds(value string) (*int32, error) {
	if value == "" {
		return nil, lifecycleError("idle_timeout must be a non-negative int32 number of seconds")
	}
	for _, c := range value {
		if c < '0' || c > '9' {
			return nil, lifecycleError("idle_timeout must contain decimal digits")
		}
	}
	n, err := strconv.ParseInt(value, 10, 32)
	if err != nil {
		return nil, lifecycleError("idle_timeout must be a non-negative int32 number of seconds")
	}
	return Int32(int32(n)), nil
}

func normalizeLifecycle(o *SandboxOpts) (*resolvedLifecycle, error) {
	e := o.Lifecycle
	if e == nil {
		e = &SandboxLifecycleConfig{}
	}
	r := &resolvedLifecycle{longRunning: o.Timeout == 0}
	if v, ok := o.Metadata["long_running"]; ok {
		r.longRunning = v == "true"
	}
	if e.Timeout != nil {
		r.longRunning = false
	}
	if e.LongRunning != nil {
		r.longRunning = *e.LongRunning
	}
	if !r.longRunning && o.Timeout != 0 {
		r.timeout = Int32(o.Timeout)
	}
	if e.Timeout != nil {
		if r.timeout != nil && *r.timeout != *e.Timeout {
			return nil, lifecycleError("lifecycle timeout conflicts with Timeout")
		}
		r.timeout = e.Timeout
	}
	if r.timeout != nil && *r.timeout <= 0 {
		return nil, lifecycleError("timeout must be positive")
	}
	if r.longRunning && r.timeout != nil {
		return nil, lifecycleError("timeout and longRunning are mutually exclusive")
	}
	if !r.longRunning && r.timeout == nil {
		return nil, lifecycleError("timeout is required when longRunning is false")
	}
	if v, ok := o.Metadata["idle_timeout"]; ok {
		n, err := metadataSeconds(v)
		if err != nil {
			return nil, err
		}
		r.idleTimeout = n
	}
	if e.IdleTimeout != nil {
		if *e.IdleTimeout < 0 {
			return nil, lifecycleError("idleTimeout must be non-negative")
		}
		if r.idleTimeout != nil && *r.idleTimeout != *e.IdleTimeout {
			return nil, lifecycleError("idleTimeout conflicts with metadata.idle_timeout")
		}
		r.idleTimeout = e.IdleTimeout
	}
	idle := r.idleTimeout != nil && *r.idleTimeout > 0
	r.onTimeout = OnTimeoutKill
	if idle || o.AutoPause {
		r.onTimeout = OnTimeoutPause
	}
	if o.AutoPauseOption != nil {
		if *o.AutoPauseOption {
			r.onTimeout = OnTimeoutPause
		} else {
			r.onTimeout = OnTimeoutKill
		}
	}
	if e.OnTimeout != "" {
		r.onTimeout = e.OnTimeout
	}
	if r.onTimeout != OnTimeoutKill && r.onTimeout != OnTimeoutPause {
		return nil, lifecycleError("onTimeout must be pause or kill")
	}
	explicit := e.AutoResumeOption
	if explicit == nil && e.AutoResume {
		explicit = Bool(true)
	}
	if explicit == nil && o.AutoResume != nil {
		explicit = Bool(o.AutoResume.Enabled)
	}
	old, hasOld := o.Metadata["auto_resume"]
	if explicit != nil && hasOld {
		return nil, lifecycleError("autoResume conflicts with metadata.auto_resume")
	}
	r.autoResume = idle && r.onTimeout == OnTimeoutPause
	if hasOld {
		r.autoResume = old == "true"
	}
	if explicit != nil {
		r.autoResume = *explicit
	}
	if r.autoResume && r.onTimeout != OnTimeoutPause {
		return nil, lifecycleError("autoResume requires onTimeout pause")
	}
	return r, nil
}

func lifecycleMetadata(metadata map[string]string, r *resolvedLifecycle, legacy bool) map[string]string {
	m := make(map[string]string, len(metadata)+3)
	for k, v := range metadata {
		if legacy || (k != "long_running" && k != "idle_timeout" && k != "auto_resume") {
			m[k] = v
		}
	}
	if legacy {
		if _, ok := metadata["long_running"]; ok || r.longRunning {
			m["long_running"] = strconv.FormatBool(r.longRunning)
		}
		if r.idleTimeout != nil {
			m["idle_timeout"] = strconv.Itoa(int(*r.idleTimeout))
		}
		if r.autoResume {
			m["auto_resume"] = "true"
		}
	}
	return m
}

func parseLifecycle(l *SandboxLifecycle, m map[string]string) *SandboxLifecycle {
	out := SandboxLifecycle{}
	if l != nil {
		out = *l
	}
	if out.LongRunning == nil {
		if v := m["long_running"]; v == "true" || v == "false" {
			out.LongRunning = Bool(v == "true")
		}
	}
	if out.IdleTimeout == nil {
		if v, ok := m["idle_timeout"]; ok {
			out.IdleTimeout, _ = metadataSeconds(v)
		}
	}
	if out.AutoResumeOption == nil && !out.AutoResume {
		if v := m["auto_resume"]; v == "true" || v == "false" {
			out.AutoResumeOption = Bool(v == "true")
			out.AutoResume = v == "true"
		}
	}
	if l == nil && out.LongRunning == nil && out.IdleTimeout == nil && out.AutoResumeOption == nil {
		return nil
	}
	return &out
}

func (l *SandboxLifecycle) UnmarshalJSON(data []byte) error {
	type plain SandboxLifecycle
	var out struct {
		plain
		AutoResume *bool `json:"autoResume"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	*l = SandboxLifecycle(out.plain)
	l.AutoResumeOption = out.AutoResume
	l.AutoResume = out.AutoResume != nil && *out.AutoResume
	return nil
}

func (l SandboxLifecycle) MarshalJSON() ([]byte, error) {
	type plain SandboxLifecycle
	auto := l.AutoResumeOption
	if auto == nil && l.AutoResume {
		auto = Bool(true)
	}
	return json.Marshal(struct {
		plain
		AutoResume *bool `json:"autoResume,omitempty"`
	}{plain(l), auto})
}

func timeoutToSeconds(ms int64) int64 {
	seconds := ms / 1000
	if ms > 0 && ms%1000 != 0 {
		seconds++
	}
	return seconds
}
