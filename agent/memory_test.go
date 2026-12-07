package agent

import "testing"

// MemoryBytes counts each note as the line the model reads, with its
// newline: what the runtime checks against its budget.
// R-MEM-01.
func TestMemoryBytes(t *testing.T) {
	notes := []Note{{ID: "m1", Text: "Wants a table."}, {ID: "m2", Text: "Gọi kho bắc là HN."}}
	want := len("- [m1] Wants a table.\n") + len("- [m2] Gọi kho bắc là HN.\n")
	if got := MemoryBytes(notes); got != want {
		t.Fatalf("%d bytes, want %d", got, want)
	}
}
