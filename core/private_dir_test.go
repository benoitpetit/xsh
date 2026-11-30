package core

import "testing"

func TestPrivateDirSDDL(t *testing.T) {
	got := privateDirSDDL("S-1-5-21-1-2-3-1000")
	want := "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;S-1-5-21-1-2-3-1000)"
	if got != want {
		t.Fatalf("privateDirSDDL() = %q, want %q", got, want)
	}
}
