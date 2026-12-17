package views

import "testing"

func TestPadWidth(t *testing.T) {
	var unset padWidth

	if got := unset.format(10); got != "10" {
		t.Errorf("unpadded format(10) = %q", got)
	}

	var p padWidth

	p.set(100)

	if got := p.format(7); got != "007" {
		t.Errorf("format(7) under 100 = %q, want 007", got)
	}

	p.set(9)

	if got := p.format(9); got != "9" || p.padded() {
		t.Errorf("format(9) under 9 = %q, padded = %v; want 9, false", got, p.padded())
	}
}
