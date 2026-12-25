package legacy

// BuiltinAgents maps a former built-in handle to the entry agent.
func BuiltinAgents() map[string]string {
	return map[string]string{"humagen-builder": "humagen"}
}

// IsBuiltinAgent reports whether name is a former built-in handle.
func IsBuiltinAgent(name string) bool { _, ok := BuiltinAgents()[name]; return ok }

// RenamedAgents maps each built-in agent's former, branded handle to its name
// now. Unlike BuiltinAgents, the former handle is not another spelling
// everywhere: a workspace keeps its agent, and all it set for it, under the
// former handle until `humagenctl migrate builtin-names` moves them, so which
// of the two names the agent is the platform's to say, for each workspace.
func RenamedAgents() map[string]string {
	return map[string]string{
		"humagen-writer":  "writer",
		"humagen-analyst": "analyst",
		"humagen-coder":   "coder",
	}
}

// IsRenamedAgent reports whether name is a built-in agent's former handle.
func IsRenamedAgent(name string) bool { _, ok := RenamedAgents()[name]; return ok }

// FormerAgent returns the former handle of a built-in agent, or "".
func FormerAgent(name string) string {
	for former, current := range RenamedAgents() {
		if current == name {
			return former
		}
	}
	return ""
}

// BuiltinAgent returns the current spelling, leaving other names unchanged.
func BuiltinAgent(name string) string {
	if current, ok := BuiltinAgents()[name]; ok {
		return current
	}
	return name
}
