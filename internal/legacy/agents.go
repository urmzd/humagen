package legacy

// BuiltinAgents maps a former built-in handle to the entry agent.
func BuiltinAgents() map[string]string {
	return map[string]string{"humagen-builder": "humagen"}
}

// IsBuiltinAgent reports whether name is a former built-in handle.
func IsBuiltinAgent(name string) bool { _, ok := BuiltinAgents()[name]; return ok }

// BuiltinAgent returns the current spelling, leaving other names unchanged.
func BuiltinAgent(name string) string {
	if current, ok := BuiltinAgents()[name]; ok {
		return current
	}
	return name
}
