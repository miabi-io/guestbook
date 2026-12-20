package main

import (
	"math"
	"runtime/debug"
	"testing"
)

func TestLoadMiabiEnvKeepsOnlyKnownNonEmptyVariables(t *testing.T) {
	t.Setenv("MIABI_RELEASE", "7")
	t.Setenv("MIABI_NODE", "")
	t.Setenv("MIABI_SECRET_TOKEN", "x")

	m := loadMiabiEnv()
	if m["MIABI_RELEASE"] != "7" {
		t.Fatalf("MIABI_RELEASE = %q, want 7", m["MIABI_RELEASE"])
	}
	if _, ok := m["MIABI_NODE"]; ok {
		t.Fatal("an empty variable was kept")
	}
	if _, ok := m["MIABI_SECRET_TOKEN"]; ok {
		t.Fatal("a variable outside the allow-list leaked")
	}
}

func TestPlacementFallsBackToTheSwarmNodeID(t *testing.T) {
	p := MiabiEnv{"MIABI_RELEASE": "3", "MIABI_NODE_ID": "abcdefghijklmnopqrstuvwxy", "MIABI_REPLICA": "2"}.Placement()
	if p != (Placement{Release: "3", Node: "abcdefghijkl", Slot: "2"}) {
		t.Fatalf("placement = %+v", p)
	}
	if got := (MiabiEnv{"MIABI_NODE": "manager", "MIABI_NODE_ID": "abc"}).Placement().Node; got != "manager" {
		t.Fatalf("node = %q, want the node name over its ID", got)
	}
}

func TestResolveVersionPrecedence(t *testing.T) {
	m := MiabiEnv{"MIABI_VERSION": "1.4.2"}
	t.Cleanup(func() { version = "dev" })

	version = "dev"
	if got := resolveVersion(m); got != "1.4.2" {
		t.Fatalf("unbaked build: %q, want MIABI_VERSION", got)
	}
	version = "3.3.0"
	if got := resolveVersion(m); got != "3.3.0" {
		t.Fatalf("baked build: %q, want the baked version", got)
	}
	t.Setenv("APP_VERSION", "9.9.9")
	if got := resolveVersion(m); got != "9.9.9" {
		t.Fatalf("APP_VERSION set: %q, want it to win", got)
	}
}

func TestPortFallsBackToMiabiPort(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("MIABI_PORT", "3000")
	t.Setenv("METRICS_ENABLED", "false")
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 3000 {
		t.Fatalf("port = %d, want MIABI_PORT", cfg.Port)
	}
	t.Setenv("PORT", "8081")
	if cfg, _ := LoadConfig(); cfg.Port != 8081 {
		t.Fatalf("port = %d, want PORT to win", cfg.Port)
	}
}

func TestApplyMemoryLimitLeavesHeadroomUnderTheContainerLimit(t *testing.T) {
	t.Cleanup(func() { debug.SetMemoryLimit(math.MaxInt64) })

	if got := applyMemoryLimit(Config{Miabi: MiabiEnv{"MIABI_MEMORY_LIMIT_MB": "256"}}); got != 256<<20*9/10 {
		t.Fatalf("limit = %d, want 90%% of 256 MiB", got)
	}
	debug.SetMemoryLimit(math.MaxInt64)
	if got := applyMemoryLimit(Config{Miabi: MiabiEnv{"MIABI_MEMORY_LIMIT_MB": "256"}, GoMemLimitSet: true}); got != 0 {
		t.Fatalf("limit = %d, want GOMEMLIMIT's (unset here) to be kept", got)
	}
	if got := applyMemoryLimit(Config{Miabi: MiabiEnv{}}); got != 0 {
		t.Fatalf("limit = %d, want none without a container limit", got)
	}
}
