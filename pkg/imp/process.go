package imp

import (
	"github.com/naggie/dstask"
)

// ProcessTask imports a task into the local repository, merging it with a pre-existing task if necessary.
func ProcessTask(repo string, task dstask.Task) error {
	// note that locally, we may have the task in any status and format.
	// SaveToDisk replaces the local copy wherever it is.
	localTask, err := dstask.ReadTask(repo, task.UUID)
	if err != nil {
		return err
	}

	if localTask != nil {
		if localTask.Notes != "" {
			task.Notes = localTask.Notes
		}

		if task.Status == "pending" &&
			(localTask.Status == "active" || localTask.Status == "paused") {
			task.Status = localTask.Status
		}
	}

	return task.SaveToDisk(repo)
}
