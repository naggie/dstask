package dstask

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const codecTestUUID = "123e4567-e89b-42d3-a456-426614174000"

func TestParseTaskFilename(t *testing.T) {
	for name, want := range map[string]string{
		codecTestUUID + ".yml": ".yml",
		codecTestUUID + ".md":  ".md",
	} {
		uuid, ext, ok := parseTaskFilename(name)
		assert.True(t, ok, name)
		assert.Equal(t, codecTestUUID, uuid)
		assert.Equal(t, want, ext)
	}

	for _, name := range []string{
		codecTestUUID + ".txt",
		codecTestUUID,
		"{" + codecTestUUID + "}.md",
		"not-a-uuid.md",
		".md",
	} {
		_, _, ok := parseTaskFilename(name)
		assert.False(t, ok, name)
	}
}

func TestMarkdownRoundTripPreservesNotes(t *testing.T) {
	created := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)

	for _, notes := range []string{
		"",
		"no trailing newline",
		"# Heading\n\n- [ ] step\n",
		"\n\nleading blank lines\n",
		"---\nlooks like front matter\n---\n",
		"crlf\r\nlines\r\n---\r\n",
		"trailing spaces   \n\t\n",
		"summary: not metadata\n",
	} {
		task := Task{
			UUID:         codecTestUUID,
			Summary:      "Fix: the \"thing\"\n---",
			Notes:        notes,
			Tags:         []string{"a", "b"},
			Project:      "proj",
			Priority:     PRIORITY_HIGH,
			DelegatedTo:  "someone",
			Subtasks:     []SubTask{{Summary: "sub", Resolved: true}},
			Dependencies: []string{codecTestUUID},
			Created:      created,
			Resolved:     created.Add(time.Hour),
			Due:          created.Add(24 * time.Hour),
		}

		data, err := encodeTask(task, taskExtMarkdown)
		require.NoError(t, err)

		got := Task{UUID: codecTestUUID, Status: STATUS_PENDING}
		require.NoError(t, decodeTask(data, taskExtMarkdown, &got))

		task.Status = STATUS_PENDING
		assert.True(t, task.Equals(got), "notes %q:\n%s", notes, data)
		assert.Equal(t, notes, got.Notes)
	}
}

func TestDecodeMarkdownMinimalAndCRLF(t *testing.T) {
	data := "---\r\nsummary: s\r\npriority: P2\r\ncreated: 2026-01-02T10:00:00Z\r\n---\r\nbody\r\n"

	got := Task{UUID: codecTestUUID, Status: STATUS_ACTIVE, Due: time.Now()}
	require.NoError(t, decodeTask([]byte(data), taskExtMarkdown, &got))

	assert.Equal(t, "s", got.Summary)
	assert.Equal(t, "body\r\n", got.Notes)
	assert.Equal(t, STATUS_ACTIVE, got.Status)
	// absent keys are zero, not left over from the preseeded task
	assert.True(t, got.Due.IsZero())
	// not nil, which the JSON output would show as null
	assert.Equal(t, []string{}, got.Tags)
}

func TestDecodeNormalisesEmptyLists(t *testing.T) {
	data := "summary: s\ntags: []\nsubtasks: []\n"

	var got Task
	require.NoError(t, decodeTask([]byte(data), taskExtYAML, &got))

	assert.Equal(t, []string{}, got.Tags)
	assert.Nil(t, got.Subtasks)
}

// YAML tasks keep the decoding they always had: unknown keys are ignored.
func TestDecodeYAMLIgnoresUnknownKeys(t *testing.T) {
	var got Task
	require.NoError(t, decodeTask([]byte("summary: s\nid: 4\ncustom: x\n"), taskExtYAML, &got))
	assert.Equal(t, "s", got.Summary)
	assert.Equal(t, 0, got.ID)
}

// Older versions list these files, so they must stay visible.
func TestDecodeYAMLAcceptsEmptyAndMultipleDocuments(t *testing.T) {
	for data, summary := range map[string]string{
		"":                                  "",
		"summary: one\n---\nsummary: two\n": "one",
	} {
		var got Task
		require.NoError(t, decodeTask([]byte(data), taskExtYAML, &got), "%q", data)
		assert.Equal(t, summary, got.Summary)
	}
}

func TestDecodeRejectsInvalidDocuments(t *testing.T) {
	for _, c := range []struct{ ext, data string }{
		{taskExtYAML, ""},
		{taskExtYAML, "  \n"},
		{taskExtYAML, "null\n"},
		{taskExtYAML, "just a string\n"},
		{taskExtYAML, "summary: s\n---\nsummary: t\n"},
		{taskExtMarkdown, ""},
		{taskExtMarkdown, "summary: s\n"},
		{taskExtMarkdown, "---\nsummary: s\n"},
		{taskExtMarkdown, "---\n---\nbody"},
		{taskExtMarkdown, "---\nsummary: s\nnotes: lost\n---\nbody"},
		{taskExtMarkdown, "---\nsummary: s\nid: 3\n---\n"},
		{taskExtMarkdown, "---\nsummary: [\n---\n"},
		{".txt", "summary: s\n"},
	} {
		var got Task
		assert.Error(t, decodeTaskData([]byte(c.data), c.ext, &got, true), "%s %q", c.ext, c.data)
	}
}

func writeTaskFile(t *testing.T, repo, status, ext, data string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(repo, status), 0o700))
	require.NoError(
		t,
		os.WriteFile(filepath.Join(repo, status, codecTestUUID+ext), []byte(data), 0o600),
	)
}

func taskFileExists(repo, status, ext string) bool {
	_, err := os.Stat(filepath.Join(repo, status, codecTestUUID+ext))

	return err == nil
}

func TestSaveToDiskKeepsMarkdownInYAMLRepo(t *testing.T) {
	repo := t.TempDir()
	writeTaskFile(
		t,
		repo,
		STATUS_PENDING,
		taskExtMarkdown,
		"---\nsummary: s\npriority: P2\ncreated: 2026-01-02T10:00:00Z\n---\nnotes\n",
	)

	task, err := ReadTask(repo, codecTestUUID)
	require.NoError(t, err)
	require.NotNil(t, task)

	task.Status = STATUS_ACTIVE
	require.NoError(t, task.SaveToDisk(repo))

	assert.False(t, taskFileExists(repo, STATUS_PENDING, taskExtMarkdown))
	assert.True(t, taskFileExists(repo, STATUS_ACTIVE, taskExtMarkdown))
	assert.False(t, taskFileExists(repo, STATUS_ACTIVE, taskExtYAML))

	got, err := ReadTask(repo, codecTestUUID)
	require.NoError(t, err)
	assert.Equal(t, "notes\n", got.Notes)
	assert.Equal(t, STATUS_ACTIVE, got.Status)
}

func TestSaveToDiskKeepsExistingYAMLAfterOptIn(t *testing.T) {
	repo := t.TempDir()
	task := Task{
		UUID:     codecTestUUID,
		Status:   STATUS_PENDING,
		Summary:  "s",
		Priority: PRIORITY_NORMAL,
	}

	require.NoError(t, task.SaveToDisk(repo))
	assert.True(t, taskFileExists(repo, STATUS_PENDING, taskExtYAML))

	require.NoError(t, os.WriteFile(filepath.Join(repo, ".dstask-version"), []byte("2\n"), 0o600))
	task.Status = STATUS_ACTIVE
	task.Notes = "still YAML"
	require.NoError(t, task.SaveToDisk(repo))
	assert.False(t, taskFileExists(repo, STATUS_PENDING, taskExtYAML))
	assert.True(t, taskFileExists(repo, STATUS_ACTIVE, taskExtYAML))
	assert.False(t, taskFileExists(repo, STATUS_ACTIVE, taskExtMarkdown))
	got, err := ReadTask(repo, codecTestUUID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, task.Notes, got.Notes)
}

func TestSaveToDiskRefusesDuplicates(t *testing.T) {
	repo := t.TempDir()
	writeTaskFile(t, repo, STATUS_PENDING, taskExtYAML, "summary: pending\n")
	writeTaskFile(t, repo, STATUS_RESOLVED, taskExtMarkdown, "---\nsummary: resolved\n---\n")

	_, err := ReadTask(repo, codecTestUUID)
	assert.Error(t, err)

	task := Task{
		UUID:     codecTestUUID,
		Status:   STATUS_ACTIVE,
		Summary:  "s",
		Priority: PRIORITY_NORMAL,
	}
	assert.Error(t, task.SaveToDisk(repo))

	task.Deleted = true
	assert.Error(t, task.SaveToDisk(repo))

	assert.True(t, taskFileExists(repo, STATUS_PENDING, taskExtYAML))
	assert.True(t, taskFileExists(repo, STATUS_RESOLVED, taskExtMarkdown))
	assert.False(t, taskFileExists(repo, STATUS_ACTIVE, taskExtMarkdown))

	task.Deleted = false
	require.NoError(t, task.saveReplacingCopies(repo))

	assert.False(t, taskFileExists(repo, STATUS_PENDING, taskExtYAML))
	assert.False(t, taskFileExists(repo, STATUS_RESOLVED, taskExtMarkdown))
	assert.True(t, taskFileExists(repo, STATUS_ACTIVE, taskExtMarkdown))
}

func TestYAMLDuplicatesUseFirstCopy(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		repo := t.TempDir()
		writeTaskFile(t, repo, STATUS_PENDING, taskExtYAML, "summary: first\npriority: P2\n")
		writeTaskFile(t, repo, STATUS_PAUSED, taskExtYAML, "summary: second\npriority: P2\n")

		task, err := ReadTask(repo, codecTestUUID)
		require.NoError(t, err)
		assert.Equal(t, "first", task.Summary)

		task.Deleted = deleted
		require.NoError(t, task.SaveToDisk(repo))
		assert.Equal(t, !deleted, taskFileExists(repo, STATUS_PENDING, taskExtYAML))
		assert.False(t, taskFileExists(repo, STATUS_PAUSED, taskExtYAML))
	}
}

func TestSaveToDiskDeletes(t *testing.T) {
	repo := t.TempDir()
	writeTaskFile(t, repo, STATUS_PENDING, taskExtMarkdown, "---\nsummary: s\n---\n")

	task := Task{UUID: codecTestUUID, Status: STATUS_PENDING, Deleted: true}
	require.NoError(t, task.SaveToDisk(repo))
	assert.False(t, taskFileExists(repo, STATUS_PENDING, taskExtMarkdown))

	assert.Error(t, task.SaveToDisk(repo))

	got, err := ReadTask(repo, codecTestUUID)
	require.NoError(t, err)
	assert.Nil(t, got)
}
