package imp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/naggie/dstask"
	"github.com/stretchr/testify/require"
)

func TestProcessTaskKeepsLocalStatus(t *testing.T) {
	const uuid = "3d2f1c9a-6a53-4a0e-8d5b-0c6f1f0a7b11"

	tests := []struct {
		name     string
		local    string
		imported string
		want     string
	}{
		{"started task stays active", dstask.STATUS_ACTIVE, dstask.STATUS_PENDING, dstask.STATUS_ACTIVE},
		{"paused task stays paused", dstask.STATUS_PAUSED, dstask.STATUS_PENDING, dstask.STATUS_PAUSED},
		{"closed issue resolves", dstask.STATUS_ACTIVE, dstask.STATUS_RESOLVED, dstask.STATUS_RESOLVED},
		{"reopened issue is pending", dstask.STATUS_RESOLVED, dstask.STATUS_PENDING, dstask.STATUS_PENDING},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := t.TempDir()
			local := dstask.Task{UUID: uuid, Status: tt.local, Summary: "issue"}
			require.NoError(t, local.SaveToDisk(repo))

			imported := dstask.Task{UUID: uuid, Status: tt.imported, Summary: "issue"}
			require.NoError(t, ProcessTask(repo, imported))

			for _, status := range dstask.ALL_STATUSES {
				_, err := os.Stat(filepath.Join(repo, status, uuid+".yml"))
				require.Equal(t, status == tt.want, err == nil, status)
			}
		})
	}
}
