package desk

import "testing"

// Issue #267, design 5.1: which field an activity row's target goes in.
func TestActivityTarget(t *testing.T) {
	for _, tc := range []struct {
		action          Action
		target, project string
		want            string
	}{
		{ActionCreateProject, "desk:p", "desk:p", TargetProject},
		{ActionUpdateProject, "desk:p", "desk:p", TargetProject},
		{ActionDeleteProject, "desk:p", "desk:p", TargetProject},
		{ActionSendProject, "desk:p", "desk:p", TargetProject},
		{ActionCreateSection, "desk:s", "desk:p", TargetSection},
		{ActionRenameSection, "desk:s", "desk:p", TargetSection},
		{ActionMoveSection, "desk:s", "desk:p", TargetSection},
		{ActionDeleteSection, "desk:s", "desk:p", TargetSection},
		{ActionRestore, "desk:p", "desk:p", TargetProject},
		{ActionRestore, "desk:t", "desk:p", TargetTask},
		{ActionRestore, "1209", "", TargetTask},
		{ActionRestore, "", "", TargetTask},
		{ActionCreateTask, "desk:t", "desk:p", TargetTask},
		{ActionAddComment, "1209", "", TargetTask},
		{ActionSent, "desk:t", "desk:p", TargetTask},
		{ActionCopy, "desk:t", "desk:p", TargetTask},
		{Action("made_up_by_a_newer_version"), "desk:x", "desk:p", TargetTask},
	} {
		if got := ActivityTarget(tc.action, tc.target, tc.project); got != tc.want {
			t.Errorf("ActivityTarget(%s, %q, %q) = %q, want %q", tc.action, tc.target, tc.project, got, tc.want)
		}
	}
}
