package core

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

func TestNormalizeLifecycleMatrix(t *testing.T) {
	for _, tc := range []struct {
		name    string
		o       SandboxOpts
		want    string
		invalid bool
	}{
		{"default", SandboxOpts{}, `{"long":true,"action":"kill","resume":false}`, false},
		{"finite", SandboxOpts{Timeout: 300}, `{"long":false,"timeout":300,"action":"kill","resume":false}`, false},
		{"explicit", SandboxOpts{Lifecycle: &SandboxLifecycleConfig{Timeout: Int32(600)}}, `{"long":false,"timeout":600,"action":"kill","resume":false}`, false},
		{"match", SandboxOpts{Timeout: 600, Lifecycle: &SandboxLifecycleConfig{Timeout: Int32(600)}}, `{"long":false,"timeout":600,"action":"kill","resume":false}`, false},
		{"conflict", SandboxOpts{Timeout: 300, Lifecycle: &SandboxLifecycleConfig{Timeout: Int32(600)}}, ``, true},
		{"ignore legacy timeout", SandboxOpts{Timeout: 300, Lifecycle: &SandboxLifecycleConfig{LongRunning: Bool(true)}}, `{"long":true,"action":"kill","resume":false}`, false},
		{"exclusive", SandboxOpts{Lifecycle: &SandboxLifecycleConfig{LongRunning: Bool(true), Timeout: Int32(300)}}, ``, true},
		{"missing timeout", SandboxOpts{Lifecycle: &SandboxLifecycleConfig{LongRunning: Bool(false)}}, ``, true},
		{"negative timeout", SandboxOpts{Timeout: -1}, ``, true},
		{"zero explicit timeout", SandboxOpts{Lifecycle: &SandboxLifecycleConfig{Timeout: Int32(0)}}, ``, true},
		{"ordinary idle", SandboxOpts{Timeout: 300, Lifecycle: &SandboxLifecycleConfig{IdleTimeout: Int32(60)}}, `{"long":false,"timeout":300,"idle":60,"action":"pause","resume":true}`, false},
		{"zero idle", SandboxOpts{Lifecycle: &SandboxLifecycleConfig{IdleTimeout: Int32(0)}}, `{"long":true,"idle":0,"action":"kill","resume":false}`, false},
		{"negative idle", SandboxOpts{Lifecycle: &SandboxLifecycleConfig{IdleTimeout: Int32(-1)}}, ``, true},
		{"idle kill", SandboxOpts{Lifecycle: &SandboxLifecycleConfig{IdleTimeout: Int32(60), OnTimeout: OnTimeoutKill}}, `{"long":true,"idle":60,"action":"kill","resume":false}`, false},
		{"idle no resume", SandboxOpts{Lifecycle: &SandboxLifecycleConfig{IdleTimeout: Int32(60), AutoResumeOption: Bool(false)}}, `{"long":true,"idle":60,"action":"pause","resume":false}`, false},
		{"idle no pause", SandboxOpts{AutoPauseOption: Bool(false), Lifecycle: &SandboxLifecycleConfig{IdleTimeout: Int32(60)}}, `{"long":true,"idle":60,"action":"kill","resume":false}`, false},
		{"action override", SandboxOpts{AutoPauseOption: Bool(false), Lifecycle: &SandboxLifecycleConfig{OnTimeout: OnTimeoutPause, IdleTimeout: Int32(60)}}, `{"long":true,"idle":60,"action":"pause","resume":true}`, false},
		{"resume without pause", SandboxOpts{Lifecycle: &SandboxLifecycleConfig{AutoResume: true}}, ``, true},
		{"invalid action", SandboxOpts{Lifecycle: &SandboxLifecycleConfig{OnTimeout: "stop"}}, ``, true},
		{"metadata idle", SandboxOpts{Metadata: map[string]string{"idle_timeout": "60"}}, `{"long":true,"idle":60,"action":"pause","resume":true}`, false},
		{"metadata conflict", SandboxOpts{Metadata: map[string]string{"idle_timeout": "30"}, Lifecycle: &SandboxLifecycleConfig{IdleTimeout: Int32(60)}}, ``, true},
		{"metadata overflow", SandboxOpts{Metadata: map[string]string{"idle_timeout": "2147483648"}}, ``, true},
		{"metadata invalid", SandboxOpts{Metadata: map[string]string{"idle_timeout": " 30"}}, ``, true},
		{"metadata auto conflict", SandboxOpts{Metadata: map[string]string{"auto_resume": "false"}, Lifecycle: &SandboxLifecycleConfig{AutoResumeOption: Bool(false)}}, ``, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := normalizeLifecycle(&tc.o)
			if tc.invalid {
				if err == nil {
					t.Fatal("accepted invalid lifecycle")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]any{"long": r.longRunning, "action": string(r.onTimeout), "resume": r.autoResume}
			if r.timeout != nil {
				got["timeout"] = float64(*r.timeout)
			}
			if r.idleTimeout != nil {
				got["idle"] = float64(*r.idleTimeout)
			}
			var want map[string]any
			json.Unmarshal([]byte(tc.want), &want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %v want %v", got, want)
			}
		})
	}
}

func TestLifecycleResponsePresence(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{}`, `null`},
		{`{"metadata":{"long_running":"true","idle_timeout":"60","auto_resume":"true"}}`, `{"longRunning":true,"idleTimeout":60,"autoResume":true}`},
		{`{"lifecycle":{"longRunning":false,"idleTimeout":0,"autoResume":false},"metadata":{"long_running":"true","idle_timeout":"60","auto_resume":"true"}}`, `{"longRunning":false,"idleTimeout":0,"autoResume":false}`},
		{`{"metadata":{"long_running":"TRUE","idle_timeout":"-1","auto_resume":"bad"}}`, `null`},
	} {
		c := reportClient(false, func(r *http.Request) (*http.Response, error) { return reportResponse(200, tc.body), nil })
		info, err := c.GetSandboxInfo(context.Background(), "test")
		if err != nil {
			t.Fatal(err)
		}
		got, _ := json.Marshal(info.Lifecycle)
		var g, w any
		json.Unmarshal(got, &g)
		json.Unmarshal([]byte(tc.want), &w)
		if !reflect.DeepEqual(g, w) {
			t.Errorf("got %s want %s", got, tc.want)
		}
	}
}

func TestFiniteTimeoutRoundsUp(t *testing.T) {
	calls := 0
	c := reportClient(false, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method == http.MethodGet {
			return reportResponse(200, `{"lifecycle":{"longRunning":false}}`), nil
		}
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		if b["timeout"] != float64(2) {
			t.Errorf("timeout = %v", b)
		}
		return reportResponse(204, ``), nil
	})
	if err := c.SetSandboxTimeout(context.Background(), "test", 1001); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("requests = %d", calls)
	}
}
