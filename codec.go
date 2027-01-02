package dstask

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	yaml "gopkg.in/yaml.v2"
)

const (
	taskExtMarkdown = ".md"
	taskExtYAML     = ".yml"

	frontMatterDelimiter = "---"
)

var taskExtensions = []string{taskExtMarkdown, taskExtYAML}

// Exclude notes so a conflicting front matter key is rejected.
type frontMatter struct {
	Status       string    `yaml:",omitempty"`
	Summary      string    `yaml:"summary"`
	Tags         []string  `yaml:",omitempty"`
	Project      string    `yaml:",omitempty"`
	Priority     string    `yaml:"priority"`
	DelegatedTo  string    `yaml:",omitempty"`
	Subtasks     []SubTask `yaml:",omitempty"`
	Dependencies []string  `yaml:",omitempty"`
	Created      time.Time `yaml:"created"`
	Resolved     time.Time `yaml:",omitempty"`
	Due          time.Time `yaml:",omitempty"`
}

// yamlDocument records whether the document had a non-null root, as yaml.v2
// decodes empty and null documents into the zero value without error.
type yamlDocument struct {
	v    interface{}
	seen bool
}

func (d *yamlDocument) UnmarshalYAML(unmarshal func(interface{}) error) error {
	d.seen = true

	return unmarshal(d.v)
}

func parseTaskFilename(name string) (uuid, ext string, ok bool) {
	ext = filepath.Ext(name)
	if ext != taskExtMarkdown && ext != taskExtYAML {
		return "", "", false
	}

	uuid = name[:len(name)-len(ext)]
	if len(uuid) != 36 || !IsValidUUID4String(uuid) {
		return "", "", false
	}

	return uuid, ext, true
}

// Listings can ignore unsupported front matter keys. Rewrites must not
// discard them.
func loadTask(path, uuid, status, ext string) (Task, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Task{}, err
	}

	t := Task{UUID: uuid, Status: status}
	if err := decodeTask(data, ext, &t); err != nil {
		var schemaErr *yaml.TypeError
		if !errors.As(err, &schemaErr) || decodeTaskData(data, ext, &t, false) != nil {
			return Task{}, fmt.Errorf("failed to decode %s: %w", path, err)
		}
		t.writeErr = fmt.Errorf("cannot safely rewrite %s: %w", path, err)
	}
	t.Status = status
	return t, nil
}

// decodeTask rejects unknown Markdown front matter keys. YAML tasks ignore
// unknown keys, as they always have.
func decodeTask(data []byte, ext string, t *Task) error {
	return decodeTaskData(data, ext, t, ext == taskExtMarkdown)
}

func decodeTaskData(data []byte, ext string, t *Task, strict bool) error {
	switch ext {
	case taskExtYAML:
		doc := *t
		if strict {
			// Historic dstask versions persisted the local display ID.
			legacy := struct {
				Task     `yaml:",inline"`
				LegacyID int `yaml:"id"`
			}{Task: doc}
			if err := decodeMetadata(data, &legacy, true); err != nil {
				return err
			}
			doc = legacy.Task
		} else if err := yaml.Unmarshal(data, &doc); err != nil {
			return err
		}
		*t = doc
	case taskExtMarkdown:
		meta, body, err := splitFrontMatter(data)
		if err != nil {
			return err
		}

		var fm frontMatter
		if err := decodeMetadata(meta, &fm, strict); err != nil {
			return fmt.Errorf("invalid front matter: %w", err)
		}

		if fm.Status != "" {
			t.Status = fm.Status
		}

		t.Summary = fm.Summary
		t.Notes = string(body)
		t.Tags = fm.Tags
		t.Project = fm.Project
		t.Priority = fm.Priority
		t.DelegatedTo = fm.DelegatedTo
		t.Subtasks = fm.Subtasks
		t.Dependencies = fm.Dependencies
		t.Created = fm.Created
		t.Resolved = fm.Resolved
		t.Due = fm.Due
	default:
		return fmt.Errorf("unknown task file extension %q", ext)
	}

	// Front matter omits empty lists. Keep the JSON output as [], not null.
	if t.Tags == nil {
		t.Tags = []string{}
	}

	// merge3 would treat empty and absent lists as different values.
	if len(t.Subtasks) == 0 {
		t.Subtasks = nil
	}

	return nil
}

// decodeMetadata rejects empty and multiple documents, which yaml.Unmarshal
// accepts. Converting or rewriting those could lose data.
func decodeMetadata(data []byte, v interface{}, strict bool) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.SetStrict(strict)

	doc := yamlDocument{v: v}

	err := dec.Decode(&doc)
	if errors.Is(err, io.EOF) || err == nil && !doc.seen {
		return errors.New("empty document")
	}

	if err != nil {
		return err
	}

	var extra interface{}
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("multiple documents")
	}

	return nil
}

// splitFrontMatter returns the front matter and the verbatim body of a
// Markdown task. Delimiter lines may end in CRLF.
func splitFrontMatter(data []byte) (meta, body []byte, err error) {
	line, rest, found := cutLine(data)
	if !found || line != frontMatterDelimiter {
		return nil, nil, errors.New("missing front matter")
	}

	meta = rest

	for len(rest) > 0 {
		var next []byte

		line, next, _ = cutLine(rest)
		if line == frontMatterDelimiter {
			return meta[:len(meta)-len(rest)], next, nil
		}

		rest = next
	}

	return nil, nil, errors.New("unterminated front matter")
}

func cutLine(data []byte) (line string, rest []byte, found bool) {
	l, rest, found := bytes.Cut(data, []byte("\n"))

	return string(bytes.TrimSuffix(l, []byte("\r"))), rest, found
}

// encodeTask serialises t in the format of the given extension. Status is
// written if set; SaveToDisk clears it as the directory records it.
func encodeTask(t Task, ext string) ([]byte, error) {
	switch ext {
	case taskExtYAML:
		return yaml.Marshal(&t)
	case taskExtMarkdown:
		meta, err := yaml.Marshal(&frontMatter{
			Status:       t.Status,
			Summary:      t.Summary,
			Tags:         t.Tags,
			Project:      t.Project,
			Priority:     t.Priority,
			DelegatedTo:  t.DelegatedTo,
			Subtasks:     t.Subtasks,
			Dependencies: t.Dependencies,
			Created:      t.Created,
			Resolved:     t.Resolved,
			Due:          t.Due,
		})
		if err != nil {
			return nil, err
		}

		var b bytes.Buffer

		b.Grow(2*len(frontMatterDelimiter) + 2 + len(meta) + len(t.Notes))
		b.WriteString(frontMatterDelimiter + "\n")
		b.Write(meta)
		b.WriteString(frontMatterDelimiter + "\n")
		b.WriteString(t.Notes)

		return b.Bytes(), nil
	default:
		return nil, fmt.Errorf("unknown task file extension %q", ext)
	}
}

// ReadTask loads the task with the given UUID from whichever status
// directory and format holds it, or returns nil if there is none. A task
// with several copies is an error, unless all are YAML: then the first is used.
func ReadTask(repoPath, uuid string) (*Task, error) {
	files, err := taskFiles(repoPath, uuid)
	if err != nil || len(files) == 0 {
		return nil, err
	}

	f := files[0]
	if len(files) > 1 && hasMarkdown(files) {
		return nil, fmt.Errorf("task %s is stored twice: %s/*%s and %s/*%s",
			uuid, f.status, f.ext, files[1].status, files[1].ext)
	}

	t, err := loadTask(filepath.Join(repoPath, f.status, uuid+f.ext), uuid, f.status, f.ext)
	if err != nil {
		return nil, err
	}

	if t.writeErr != nil {
		return nil, t.writeErr
	}

	return &t, nil
}

type taskFile struct {
	status, ext string
}

func taskFiles(repoPath, uuid string) ([]taskFile, error) {
	var files []taskFile

	for _, status := range ALL_STATUSES {
		for _, ext := range taskExtensions {
			_, err := os.Stat(filepath.Join(repoPath, status, uuid+ext))
			if os.IsNotExist(err) {
				continue
			}

			if err != nil {
				return nil, err
			}

			files = append(files, taskFile{status, ext})
		}
	}

	return files, nil
}

func hasMarkdown(files []taskFile) bool {
	return slices.ContainsFunc(files, func(f taskFile) bool { return f.ext == taskExtMarkdown })
}

// The repository format applies to new tasks. Edits and status moves keep
// the stored format. A merge across an explicit migration keeps Markdown.
func writeFormat(repoPath string, files []taskFile) (string, error) {
	ext, err := repoFormat(repoPath)
	if err != nil || len(files) == 0 {
		return ext, err
	}

	if hasMarkdown(files) {
		return taskExtMarkdown, nil
	}

	return taskExtYAML, nil
}

func taskFormat(repoPath, uuid string) (string, error) {
	files, err := taskFiles(repoPath, uuid)
	if err != nil {
		return "", err
	}

	return writeFormat(repoPath, files)
}
