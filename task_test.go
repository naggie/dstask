package dstask

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestModifyChangesProperties(t *testing.T) {
	type testCase struct {
		task     Task
		query    Query
		expected Task
	}

	testCases := []testCase{
		{ // Add a note
			Task{},
			Query{
				Template: 1,
				Note:     "Test Note",
			},
			Task{
				Notes: "Test Note",
			},
		},
		{ // Append a note
			Task{
				Notes: "Start Note",
			},
			Query{
				Note: "Query Note",
			},
			Task{
				Notes: "Start Note\nQuery Note",
			},
		},
		{ // No note leaves existing notes untouched
			Task{
				Notes:    "Start Note",
				Priority: "P2",
			},
			Query{
				Priority: "P3",
			},
			Task{
				Notes:    "Start Note",
				Priority: "P3",
			},
		},
		{ // Priority when not set
			Task{},
			Query{
				Priority: "P1",
			},
			Task{
				Priority: "P1",
			},
		},
		{ // Priority Overridden
			Task{
				Priority: "P3",
			},
			Query{
				Priority: "P1",
			},
			Task{
				Priority: "P1",
			},
		},
		{ // Removing projects
			Task{
				Project: "myproject",
			},
			Query{
				AntiProjects: []string{"myproject"},
			},
			Task{},
		},
		{ // Removing adjacent tags
			Task{
				Tags: []string{"a", "b", "c"},
			},
			Query{
				AntiTags: []string{"a", "b"},
			},
			Task{
				Tags: []string{"c"},
			},
		},
		{ // Removing every tag
			Task{
				Tags: []string{"a", "b"},
			},
			Query{
				AntiTags: []string{"a", "b"},
			},
			Task{
				Tags: []string{},
			},
		},
	}

	for _, tc := range testCases {
		tc.task.Modify(tc.query)
		assert.Equal(t, tc.expected, tc.task)
	}
}
