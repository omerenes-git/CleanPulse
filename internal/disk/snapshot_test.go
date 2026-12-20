package disk

import (
	"testing"
)

func TestSnapshotsSaveListDiffAndTraversal(t *testing.T) {
	snapsDir := t.TempDir()

	res1 := &AnalysisResult{
		Root:      `C:\Test`,
		TotalSize: 100 * 1024 * 1024,
		FileCount: 50,
		Tree: &TreeNode{
			Name:  "Test",
			Path:  `C:\Test`,
			Size:  100 * 1024 * 1024,
			IsDir: true,
			Children: []*TreeNode{
				{Name: "A", Path: `C:\Test\A`, Size: 60 * 1024 * 1024, IsDir: true},
				{Name: "B", Path: `C:\Test\B`, Size: 40 * 1024 * 1024, IsDir: true},
			},
		},
	}
	m1, err := SaveSnapshot(snapsDir, res1)
	if err != nil {
		t.Fatal(err)
	}

	res2 := &AnalysisResult{
		Root:      `C:\Test`,
		TotalSize: 120 * 1024 * 1024,
		FileCount: 60,
		Tree: &TreeNode{
			Name:  "Test",
			Path:  `C:\Test`,
			Size:  120 * 1024 * 1024,
			IsDir: true,
			Children: []*TreeNode{
				{Name: "A", Path: `C:\Test\A`, Size: 95 * 1024 * 1024, IsDir: true},
				{Name: "B", Path: `C:\Test\B`, Size: 25 * 1024 * 1024, IsDir: true},
			},
		},
	}
	m2, err := SaveSnapshot(snapsDir, res2)
	if err != nil {
		t.Fatal(err)
	}

	diff, err := DiffSnapshots(snapsDir, m1.ID, m2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if diff.TotalDelta != 20*1024*1024 {
		t.Fatalf("unexpected total delta: %d", diff.TotalDelta)
	}
	if len(diff.Grown) < 1 || diff.Grown[0].Path != `C:\Test\A` {
		t.Fatalf("expected C:\\Test\\A to grow, got %+v", diff.Grown)
	}
	if len(diff.Shrunk) != 1 || diff.Shrunk[0].Path != `C:\Test\B` {
		t.Fatalf("expected C:\\Test\\B to shrink, got %+v", diff.Shrunk)
	}

	if err := DeleteSnapshot(snapsDir, `..\..\evil`); err == nil {
		t.Errorf("expected path traversal rejection")
	}
}
