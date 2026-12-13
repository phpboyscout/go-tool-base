package setup

import (
	"strings"

	"github.com/spf13/cobra"
)

// skippedCommandsAnnotation carries, on the root, why each discovered command
// was left off, for doctor.
const skippedCommandsAnnotation = "gtb.skipped-commands"

// NoteSkippedCommand records on root that a command was left off and why.
func NoteSkippedCommand(root *cobra.Command, note string) {
	if root.Annotations == nil {
		root.Annotations = map[string]string{}
	}

	note = strings.ReplaceAll(note, "\n", " ")
	if prior := root.Annotations[skippedCommandsAnnotation]; prior != "" {
		note = prior + "\n" + note
	}

	root.Annotations[skippedCommandsAnnotation] = note
}

// SkippedCommands is every note NoteSkippedCommand recorded on root.
func SkippedCommands(root *cobra.Command) []string {
	notes := root.Annotations[skippedCommandsAnnotation]
	if notes == "" {
		return nil
	}

	return strings.Split(notes, "\n")
}
