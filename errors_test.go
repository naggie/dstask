package dstask

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Library code must report these conditions as errors rather than exiting
// the process, so the package can be embedded (e.g. in a web interface).

func TestParseQueryReturnsError(t *testing.T) {
	for _, args := range [][]string{
		{"next", "due:not-a-date"},
		{"next", "due.bogus:2025-07-01"},
		{"next", "due:this-week", "due:next-week"},
		{"next", "due:2025-07-01", "due:2025-07-02"},
		{"next", "due.after:2025-07-31", "due.before:2025-07-01"},
		{"add", "template:abc", "My", "Task"},
		{"add", "template:0", "My", "Task"},
		{"add", "template:-1", "My", "Task"},
		{"add", "template:", "My", "Task"},
	} {
		query, err := ParseQuery(args...)
		require.Error(t, err, args)
		assert.Equal(t, Query{}, query, args)
	}
}

func TestMergeReturnsError(t *testing.T) {
	projectA := Query{Project: "a"}
	_, err := projectA.Merge(Query{Project: "b"})
	assert.Error(t, err)

	critical := Query{Priority: PRIORITY_CRITICAL}
	_, err = critical.Merge(Query{Priority: PRIORITY_HIGH})
	assert.Error(t, err)

	after := Query{DateFilter: "after", Due: time.Date(2025, 7, 1, 0, 0, 0, 0, time.Local)}
	_, err = after.Merge(Query{DateFilter: "on", Due: time.Date(2025, 7, 2, 0, 0, 0, 0, time.Local)})
	assert.Error(t, err)
}

func TestParseStrToDateReturnsError(t *testing.T) {
	_, err := ParseStrToDate("not-a-date")
	assert.Error(t, err)

	due, err := ParseStrToDate("2025-07-01")
	require.NoError(t, err)
	assert.Equal(t, time.Date(2025, 7, 1, 0, 0, 0, 0, time.Local), due)
}

func TestLoadStateReturnsError(t *testing.T) {
	dir := t.TempDir()
	// not a gob file
	require.NoError(t, os.WriteFile(filepath.Join(dir, "state.bin"), []byte("junk"), 0o600))

	_, err := LoadState(filepath.Join(dir, "state.bin"))
	assert.Error(t, err)

	_, err = LoadIds(filepath.Join(dir, "state.bin"))
	assert.Error(t, err)
}

func TestStateSaveReturnsError(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "afile")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))

	// parent path component is a regular file, so MkdirAll must fail
	err := State{}.Save(filepath.Join(file, "state.bin"))
	assert.Error(t, err)

	ids := make(IdsMap)
	err = ids.Save(filepath.Join(file, "ids.bin"))
	assert.Error(t, err)
}

func TestSaveToDiskReturnsError(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "afile")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))

	task := Task{UUID: "123e4567-e89b-12d3-a456-426614174000", Status: STATUS_PENDING, Summary: "x"}
	assert.Error(t, task.SaveToDisk(file))
}

func TestGetUUID4String(t *testing.T) {
	uuid, err := GetUUID4String()
	require.NoError(t, err)
	assert.True(t, IsValidUUID4String(uuid))
}
