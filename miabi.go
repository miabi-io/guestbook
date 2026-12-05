package main

import (
	"math"
	"os"
	"runtime/debug"
	"strconv"
)

// An allow-list, not a MIABI_ prefix match: users may name their own variables MIABI_*.
var miabiVars = []string{
	"MIABI_APP_NAME", "MIABI_WORKSPACE_NAME", "MIABI_STACK", "MIABI_DEPLOYMENT_ID",
	"MIABI_RELEASE", "MIABI_VERSION", "MIABI_IMAGE_TAG", "MIABI_COMMIT", "MIABI_BRANCH",
	"MIABI_LOCATION", "MIABI_NODE", "MIABI_NODE_ID", "MIABI_REPLICA",
	"MIABI_PUBLIC_URL", "MIABI_INTERNAL_URL", "MIABI_CPU_LIMIT", "MIABI_MEMORY_LIMIT_MB",
}

// MiabiEnv holds the MIABI_* variables Miabi sets at each deploy; it is empty outside Miabi.
type MiabiEnv map[string]string

func loadMiabiEnv() MiabiEnv {
	m := MiabiEnv{}
	for _, k := range miabiVars {
		if v := os.Getenv(k); v != "" {
			m[k] = v
		}
	}
	return m
}

// Placement is where Miabi put this replica.
type Placement struct {
	Release string `json:"release,omitempty"`
	Node    string `json:"node,omitempty"`
	Slot    string `json:"slot,omitempty"`
}

func (m MiabiEnv) Placement() Placement {
	return Placement{Release: m["MIABI_RELEASE"], Node: m.node(), Slot: m["MIABI_REPLICA"]}
}

// An unpinned Swarm service gets only the node ID, not the node name.
func (m MiabiEnv) node() string {
	if n := m["MIABI_NODE"]; n != "" {
		return n
	}
	id := m["MIABI_NODE_ID"]
	if len(id) > 12 {
		id = id[:12]
	}
	return id
}

// Go sizes itself to CPU quotas but not memory, so the GC needs this to collect before the OOM killer; 0 means no limit.
func applyMemoryLimit(cfg Config) int64 {
	mb, err := strconv.Atoi(cfg.Miabi["MIABI_MEMORY_LIMIT_MB"])
	if !cfg.GoMemLimitSet && err == nil && mb > 0 {
		debug.SetMemoryLimit(int64(mb) << 20 * 9 / 10)
	}
	if limit := debug.SetMemoryLimit(-1); limit != math.MaxInt64 {
		return limit
	}
	return 0
}
