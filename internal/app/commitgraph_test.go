package app

import (
	"testing"

	"github.com/marukolibro/Perch/internal/review"
)

func TestBuildCommitGraph(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		layout := buildCommitGraph(nil)
		if len(layout.rows) != 0 || layout.maxLanes != 1 {
			t.Fatalf("empty layout = %+v, want 0 rows and maxLanes 1", layout)
		}
	})

	t.Run("linear chain keeps single lane", func(t *testing.T) {
		commits := []review.Commit{
			{Hash: "c3", Parents: []string{"c2"}, Refs: []string{"HEAD", "main"}},
			{Hash: "c2", Parents: []string{"c1"}},
			{Hash: "c1", Parents: nil},
		}
		layout := buildCommitGraph(commits)
		if layout.maxLanes != 1 {
			t.Fatalf("maxLanes = %d, want 1", layout.maxLanes)
		}
		for i, row := range layout.rows {
			if row.col != 0 || row.colorIdx != 0 {
				t.Errorf("row %d placed at col=%d color=%d, want 0/0", i, row.col, row.colorIdx)
			}
		}
		if !layout.rows[0].isHead || layout.rows[0].isMerge {
			t.Errorf("row 0 flags = %+v", layout.rows[0])
		}
	})

	t.Run("fork and merge allocates second lane then compacts", func(t *testing.T) {
		// m merges c2 (main) and f1 (feature); both descend from root c1.
		commits := []review.Commit{
			{Hash: "m", Parents: []string{"c2", "f1"}, Refs: []string{"HEAD", "main"}},
			{Hash: "f1", Parents: []string{"c1"}, Refs: []string{"feat"}},
			{Hash: "c2", Parents: []string{"c1"}},
			{Hash: "c1", Parents: nil},
		}
		layout := buildCommitGraph(commits)
		if layout.maxLanes != 2 {
			t.Fatalf("maxLanes = %d, want 2", layout.maxLanes)
		}
		if !layout.rows[0].isMerge {
			t.Fatalf("row 0 should be merge: %+v", layout.rows[0])
		}
		if layout.rows[0].col != 0 || layout.rows[1].col != 1 {
			t.Fatalf("expected merge on lane 0 and feature on lane 1, got rows[0]=%d rows[1]=%d", layout.rows[0].col, layout.rows[1].col)
		}
		// f1 (lane 1) points straight down to c1 on lane 1; c2 (lane 0) merges
		// into lane 1, leaving root c1 cleanly connected on lane 1.
		if layout.rows[3].col != 1 {
			t.Errorf("root c1 col = %d, want 1", layout.rows[3].col)
		}
		foundMergeBack := false
		for _, e := range layout.rows[2].edges {
			if e.kind == edgeFromNode && e.fromCol == 0 && e.toCol == 1 {
				foundMergeBack = true
			}
		}
		if !foundMergeBack {
			t.Errorf("expected c2 to curve from lane 0 to lane 1: %+v", layout.rows[2].edges)
		}
	})

	t.Run("independent branch tips occupy distinct lanes", func(t *testing.T) {
		commits := []review.Commit{
			{Hash: "b1", Parents: []string{"r"}, Refs: []string{"branch-b"}},
			{Hash: "a1", Parents: []string{"r"}, Refs: []string{"HEAD", "main"}},
			{Hash: "r", Parents: nil},
		}
		layout := buildCommitGraph(commits)
		if layout.maxLanes != 2 {
			t.Fatalf("maxLanes = %d, want 2", layout.maxLanes)
		}
		if layout.rows[0].col == layout.rows[1].col {
			t.Fatalf("independent tips should not share lane: %+v", layout.rows)
		}
		if !layout.rows[1].isHead {
			t.Errorf("expected row 1 to be marked isHead")
		}
	})
}
