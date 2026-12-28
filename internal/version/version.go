// Package version provides formatting helpers for slk's build-time
// version metadata. The build vars themselves live in package main
// (injected via -ldflags by GoReleaser); callers pass the version
// string in so this package stays free of build-time coupling.
package version

// Line returns the one-line build identity printed by `slk --version`,
// e.g. "slk v1.2.3 (commit abc1234, built 2026-01-02T03:04:05Z)".
func Line(version, commit, date string) string {
	return "slk " + version + " (commit " + commit + ", built " + date + ")"
}
