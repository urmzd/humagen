package platform

// CoordinatorTools are the tools every coordinator starts with: the
// platform's own (entrySpec), and one a workspace makes from the Project
// Coordinator template. They are what coordinating takes whatever the
// workspace is for: recurring work, the public web, the files of the
// conversation and the outcome of the work. An agent may be granted each of
// them by the builder (grantable), so the pack opens nothing to a workspace's
// own coordinator that a person could not already grant it.
//
// Two more sets come with the turn, so no definition names them: background
// work, for a turn that acts for a person (withBackgroundTools), and
// load_skill, where there is a skill to load (withLoadSkill).
//
// A tool still does only what it could before: a schedule waits for the
// person's approval, and a workspace's run ceilings and action policy still
// take a tool away or hold it.
func CoordinatorTools() []string {
	return append(append(ScheduleTools(), WebTools()...), ToolFileList, ToolFileRead, ToolOutcome)
}
