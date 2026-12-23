package diskspace

import (
	"path/filepath"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/config"
)

func TestFloor(t *testing.T) {
	for _, tc := range []struct {
		minGB       float64
		total, want int64
	}{
		{0, 1000 << 30, 10 << 30},
		{0, 100 << 30, 5 << 30},
		{2, 1000 << 30, 2 << 30},
	} {
		if got := Floor(config.StorageConfig{MinFreeGB: tc.minGB}, tc.total); got != tc.want {
			t.Errorf("Floor(%v, %d) = %d, want %d", tc.minGB, tc.total, got, tc.want)
		}
	}
}

func TestFreeOfAMissingFolderAndRoom(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not", "made", "yet")
	free, total, ok := Free(dir)
	if !ok || free <= 0 || total < free {
		t.Fatalf("Free = %d %d %v", free, total, ok)
	}
	if !Room(config.StorageConfig{MinFreeGB: 0.000001}, dir, 1) {
		t.Error("a byte should fit")
	}
	if Room(config.StorageConfig{MinFreeGB: 1 << 30}, dir, 1) {
		t.Error("an impossible floor should leave no room")
	}
}
