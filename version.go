package main

import goutils "github.com/jkaninda/go-utils"

// version is the build version. Set it at build time with:
//
//	go build -ldflags "-X main.version=1.0.0"
//
// It is overridable at runtime with APP_VERSION — handy for the canary demo,
// where you run two otherwise-identical builds (e.g. 1.0.0 and 2.0.0) and watch
// which one serves each request.
var version = "dev"

// A pipeline build step gets no build args, so its image is "dev" and the version policy's MIABI_VERSION names it.
func resolveVersion(m MiabiEnv) string {
	if v := goutils.Env("APP_VERSION", ""); v != "" {
		return v
	}
	if version == "dev" && m["MIABI_VERSION"] != "" {
		return m["MIABI_VERSION"]
	}
	return version
}
