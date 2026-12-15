package claude

import (
	"slices"
	"testing"
)

func TestArgsAllow(t *testing.T) {
	got := Options{MCP: "{}", Allow: []string{"a", "b"}}.args()
	if !slices.Contains(got, "--allowedTools=mcp__terminus,a,b") {
		t.Errorf("with MCP: %q", got)
	}
	got = Options{Allow: []string{"a"}}.args()
	if !slices.Contains(got, "--allowedTools=a") || slices.ContainsFunc(got, func(s string) bool { return s == "--mcp-config={}" }) {
		t.Errorf("without MCP: %q", got)
	}
	if got = (Options{}).args(); slices.ContainsFunc(got, func(s string) bool { return len(s) > 14 && s[:14] == "--allowedTools" }) {
		t.Errorf("none: %q", got)
	}
}
