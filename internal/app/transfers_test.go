package app

import (
	"context"
	"testing"

	"github.com/rclone/rclone/fs/accounting"
	"github.com/rclone/rclone/fstest/mockfs"

	"github.com/burnersen/cryptbridge-v2/internal/jobs"
)

// A job counts its uploads in a stats group of its own; the status (page,
// terminal, tray) must see them as well as the global ones.
func TestTransfersOfJobsAreCounted(t *testing.T) {
	ctx := context.Background()
	dst, err := mockfs.NewFs(ctx, "vaultjob", "root", nil)
	if err != nil {
		t.Fatal(err)
	}
	group := jobs.GroupPrefix + "transferstest"
	jobCtx := accounting.WithStatsGroup(ctx, group)
	tr := accounting.Stats(jobCtx).NewTransferRemoteSize("film.mp4", 1000, nil, dst)
	defer tr.Done(jobCtx, nil)
	glob := accounting.GlobalStats().NewTransferRemoteSize("other.mkv", 10, nil, dst)
	defer glob.Done(ctx, nil)

	ups, _ := transfersByFs()
	names := map[string]bool{}
	for _, x := range ups["vaultjob:root"] {
		names[x.Name] = true
	}
	if !names["film.mp4"] || !names["other.mkv"] {
		t.Fatalf("uploads into the vault = %v, want the job's and the global one", ups)
	}
}
