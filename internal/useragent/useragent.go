// Package useragent is the one User-Agent nodespot sends on every outbound
// HTTP request (the ASL registration, which mimics Asterisk on purpose, is
// the only exception): "nodespot/<version> (+https://w1jar.github.io/nodespot)",
// so a server's operator can see who is calling and where to read about us.
package useragent

import "sync/atomic"

// URL is the project page named in the User-Agent.
const URL = "https://w1jar.github.io/nodespot"

var version atomic.Value // string

// For is the User-Agent of the given version ("dev" when empty).
func For(version string) string {
	if version == "" {
		version = "dev"
	}
	return "nodespot/" + version + " (+" + URL + ")"
}

// SetVersion records the running version for String; call it early in main.
func SetVersion(v string) { version.Store(v) }

// String is the User-Agent of the version set with SetVersion.
func String() string {
	v, _ := version.Load().(string)
	return For(v)
}
