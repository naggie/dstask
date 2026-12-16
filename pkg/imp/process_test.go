package imp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/naggie/dstask"
	"github.com/stretchr/testify/require"
)

func TestImportPreservesLocalMarkdown(t *testing.T) {
	repo := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(repo, ".dstask-version"), []byte("2\n"), 0o600))
	local := dstask.Task{
		UUID: "4c995012-4396-452a-9095-921794bc0684", Status: dstask.STATUS_PAUSED,
		Summary: "original", Notes: "# Manual\n---\n- [ ] work\n",
	}
	require.NoError(t, local.SaveToDisk(repo))
	incoming := dstask.Task{
		UUID: local.UUID, Status: dstask.STATUS_PENDING, Summary: "updated", Notes: "remote",
	}
	require.NoError(t, ProcessTask(repo, incoming))
	updated, err := dstask.ReadTask(repo, local.UUID)
	require.NoError(t, err)
	require.NotNil(t, updated)
	require.Equal(t, incoming.Summary, updated.Summary)
	require.Equal(t, local.Notes, updated.Notes)
	require.Equal(t, local.Status, updated.Status)
	require.FileExists(t, filepath.Join(repo, local.Status, local.UUID+".md"))
}
