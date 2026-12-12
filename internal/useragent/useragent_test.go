package useragent

import "testing"

func TestUserAgent(t *testing.T) {
	if got, want := For("1.2.3"), "nodespot/1.2.3 (+https://w1jar.github.io/nodespot)"; got != want {
		t.Errorf("For = %q, want %q", got, want)
	}
	if got := For(""); got != "nodespot/dev (+https://w1jar.github.io/nodespot)" {
		t.Errorf("For(\"\") = %q", got)
	}
	if got := String(); got != For("") {
		t.Errorf("String before SetVersion = %q", got)
	}
	SetVersion("4.5.6")
	if got := String(); got != For("4.5.6") {
		t.Errorf("String = %q", got)
	}
}
