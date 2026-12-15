package lib

import "testing"

func TestCoalesceHandlesNonNilableValues(t *testing.T) {
	if got := Coalesce(0, 5, 7); got != 5 {
		t.Fatalf("Coalesce(ints) = %d, want 5", got)
	}
	if got := Coalesce("", "fallback"); got != "fallback" {
		t.Fatalf("Coalesce(strings) = %q, want fallback", got)
	}
	if got := Coalesce[int](); got != 0 {
		t.Fatalf("Coalesce() = %d, want 0", got)
	}
}

func TestCoalescePrefersFirstNonNilPointer(t *testing.T) {
	var a *int
	b := 3
	c := 4
	if got := Coalesce(a, &b, &c); got != &b {
		t.Fatalf("Coalesce(pointers) = %v, want %v", got, &b)
	}
}
