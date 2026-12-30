package app

import (
	"slices"
	"testing"
)

func TestComputeInlineDiffHunks(t *testing.T) {
	if got := computeInlineDiffHunks("a\nb\n", "a\nb\n"); len(got) != 0 {
		t.Fatalf("identical texts produced %+v", got)
	}

	// Insertion
	ins := computeInlineDiffHunks("a\nc\n", "a\nb\nc\n")
	if len(ins) != 1 || ins[0].anchorLine != 1 || !ins[0].above || len(ins[0].removed) != 0 || ins[0].addedCount != 1 {
		t.Fatalf("insertion = %+v", ins)
	}

	// Replacement
	rep := computeInlineDiffHunks("a\nold\nc\n", "a\nnew1\nnew2\nc\n")
	if len(rep) != 1 || rep[0].anchorLine != 1 || !rep[0].above || !slices.Equal(rep[0].removed, []string{"old"}) || rep[0].addedCount != 2 {
		t.Fatalf("replacement = %+v", rep)
	}

	// EOF deletion attaches below the last surviving line.
	delEOF := computeInlineDiffHunks("a\nb\nc\n", "a\nb\n")
	if len(delEOF) != 1 || delEOF[0].anchorLine != 1 || delEOF[0].above || !slices.Equal(delEOF[0].removed, []string{"c"}) || delEOF[0].addedCount != 0 {
		t.Fatalf("EOF deletion = %+v", delEOF)
	}

	// Multiple separate hunks.
	multi := computeInlineDiffHunks("1\noldA\n3\n4\noldB\n6\n", "1\nnewA\n3\n4\nnewB\n6\n")
	if len(multi) != 2 {
		t.Fatalf("expected 2 hunks, got %+v", multi)
	}
	if multi[0].anchorLine != 1 || !slices.Equal(multi[0].removed, []string{"oldA"}) {
		t.Fatalf("hunk 0 = %+v", multi[0])
	}
	if multi[1].anchorLine != 4 || !slices.Equal(multi[1].removed, []string{"oldB"}) {
		t.Fatalf("hunk 1 = %+v", multi[1])
	}
}
