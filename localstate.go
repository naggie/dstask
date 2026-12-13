package dstask

// this file represents the interface to the state specific to the PC dstask is
// on is stored. This is very minimal at the moment -- just the current
// context. It will probably remain that way.

import (
	"encoding/gob"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// State models our local context for serialisation and deserialisation from
// our state file.
type State struct {
	// Context is an implicit command line that changes the behavior or display
	// of some commands.
	Context Query
}

// Persistent DB of UUID -> ID to ensure that tasks have a persistent ID
// local to this machine for their lifetime. This is important to ensure
// the correct task is targeted between operations. Historically, each task
// stored its preferred ID but this resulted in merge conflicts when 2
// machines were using dstask concurrently on the same repository.
type IdsMap map[string]int

// Save serialises State to disk as gob binary data.
func (state State) Save(stateFilePath string) error {
	if err := os.MkdirAll(filepath.Dir(stateFilePath), os.ModePerm); err != nil {
		return fmt.Errorf("failed to create directories for %s: %w", stateFilePath, err)
	}

	return writeGob(stateFilePath, &state)
}

// LoadState reads the state file, if it exists. Otherwise a default State is returned.
func LoadState(stateFilePath string) (State, error) {
	if _, err := os.Stat(stateFilePath); os.IsNotExist(err) {
		return State{}, nil
	} else if err != nil {
		return State{}, err
	}

	state := State{}
	if err := readGob(stateFilePath, &state); err != nil {
		return State{}, err
	}

	return state, nil
}

// SetContext sets a context on State, with some validation.
func (state *State) SetContext(context Query) error {
	if len(context.IDs) != 0 {
		return errors.New("context cannot contain IDs")
	}

	if context.Text != "" {
		return errors.New("context cannot contain text")
	}

	state.Context = context

	return nil
}

func writeGob(filePath string, object any) error {
	file, err := os.Create(filePath)
	if err != nil {
		return fmt.Errorf("failed to open %s for writing: %w", filePath, err)
	}

	defer func() {
		if err := file.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to close file: %v\n", err)
		}
	}()

	encoder := gob.NewEncoder(file)

	err = encoder.Encode(object)
	if err != nil {
		return fmt.Errorf("failed to encode state gob: %s, %w", filePath, err)
	}

	return nil
}

func readGob(filePath string, object any) error {
	file, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("failed to open %s for reading: %w", filePath, err)
	}

	defer func() {
		if err := file.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to close file: %v\n", err)
		}
	}()

	decoder := gob.NewDecoder(file)

	err = decoder.Decode(object)
	if err != nil {
		return fmt.Errorf("failed to parse state gob: %s, %w", filePath, err)
	}

	return nil
}

func (ids *IdsMap) Save(idsFilePath string) error {
	if err := os.MkdirAll(filepath.Dir(idsFilePath), os.ModePerm); err != nil {
		return fmt.Errorf("failed to create directories for %s: %w", idsFilePath, err)
	}

	return writeGob(idsFilePath, &ids)
}

func LoadIds(idsFilePath string) (IdsMap, error) {
	if _, err := os.Stat(idsFilePath); os.IsNotExist(err) {
		return make(IdsMap), nil
	} else if err != nil {
		return nil, err
	}

	ids := make(IdsMap, 1000)
	if err := readGob(idsFilePath, &ids); err != nil {
		return nil, err
	}

	return ids, nil
}
