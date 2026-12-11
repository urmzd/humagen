package github

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	transport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
)

// A failed run as GitHub says it: what happened to the agent and why, in the
// words the console uses for the same failure (failureCause and failureLine
// in packages/adapter/src/run.ts, the copy in packages/components/src/copy.ts
// under runFailure). The runtime's own error chain stays in the session the
// arrow links to.

// statusFailed is the SDK's status for a run that ended on an error
// (orchestration/connectors/internal/render, StatusFailed).
const statusFailed = "failed"

// renderFailure is the comment for a failed run: "Humagen could not
// finish." and one plain line for why.
func renderFailure(v transport.View) string {
	return "**" + sentenceAgent(v.Agent) + " could not finish.** " + FailureLine(v.Error)
}

// sentenceAgent is the agent as the reader meets it, starting a sentence.
func sentenceAgent(agent string) string {
	agent = strings.TrimSpace(agent)
	if agent == "" || strings.EqualFold(agent, "humagen") {
		return "Humagen"
	}
	r, size := utf8.DecodeRuneInString(agent)
	return string(unicode.ToUpper(r)) + agent[size:]
}

var (
	exhausted        = regexp.MustCompile(`(?i)^durable: max attempts exhausted(?::\s*)?`)
	agentVersion     = regexp.MustCompile(`\bagent "[^"]*" version [^:\s]*:`)
	providerSegment  = regexp.MustCompile(`(?i)(?:^|:\s+|\n\s*)provider [^\s:()]+(?: \(model [^)]*\))?:`)
	beforeProvider   = regexp.MustCompile(`(?i)(?:^|:\s+|\n\s*)(?:tool\b[^:\n]*|mcp|connector):`)
	providerName     = regexp.MustCompile(`(?i)\bprovider "?([a-z][\w-]*)"?\s*[:(]`)
	refusedToolCall  = regexp.MustCompile(`(?i)(?:^|:\s+|\n\s*)tool "?([\w.-]+)"?:[^\n]*?\b(?:refused|not allowed)\b`)
	statusCode       = regexp.MustCompile(`(?i)\bstatus (\d{3})\b`)
	modelName        = regexp.MustCompile(`(?i)\(model ([^,)\s]+)`)
	notConnected     = regexp.MustCompile(`\b([A-Z][\w.-]*(?: [A-Z][\w.-]*)?) is not connected\b`)
	runtimeWrapper   = regexp.MustCompile(`(?i)^(?:runtime|native|turn|sandbox): (?:run|task) [\w-]+:\s*`)
	runtimeName      = regexp.MustCompile(`(?i)^(?:runtime|native):\s*`)
	agentWrapper     = regexp.MustCompile(`(?i)^agent "[^"]*"(?: version [^:\s]*)?:\s*`)
	runWrapper       = regexp.MustCompile(`(?i)^(?:run|task) [\w-]+:\s*`)
	addressUser      = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)[^\s/@]+@`)
	addressQuery     = regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.-]*://[^\s?#"'<>]+)\?[^\s"'<>)]*`)
	credentialRef    = regexp.MustCompile(`(?i)op://[^\s"']+`)
	trailingStop     = regexp.MustCompile(`[.\s]+$`)
	providerNames    = map[string]string{"anthropic": "Anthropic", "openai": "OpenAI", "google": "Google", "gemini": "Google", "vertex": "Google", "bedrock": "Amazon Bedrock", "azure": "Azure OpenAI", "mistral": "Mistral", "ollama": "Ollama"}
	toolWordSpelling = map[string]string{"github": "GitHub", "gitlab": "GitLab", "api": "API", "url": "URL", "pr": "PR", "id": "ID", "mcp": "MCP", "ci": "CI"}
)

// causeMatchers are the causes failureCause reads from an error's words,
// in its order. A model provider's refusal is said as the provider's only
// when the error names one in the runtime's form.
var causeMatchers = []struct {
	words            *regexp.Regexp
	cause, fromModel string
}{
	{regexp.MustCompile(`(?i)needs a model provider`), "no_model_provider", ""},
	{regexp.MustCompile(`(?i)\bdata guard:`), "data_guard", ""},
	{regexp.MustCompile(`(?i)undeliverable`), "undeliverable", ""},
	{regexp.MustCompile(`(?i)response truncated \(finish reason`), "output_limit", ""},
	{regexp.MustCompile(`(?i)budget|spend limit|insufficient (?:credit|fund)|(?:status|http)[: ]+402`), "budget", ""},
	{regexp.MustCompile(`(?i)credential|api[_ -]?key|secret reference|unauthorized|(?:status|http)[: ]+401`), "credential", "provider_credential"},
	{regexp.MustCompile(`(?i)rate.?limit|too many requests|(?:status|http)[: ]+429`), "rate_limited", "provider_rate_limited"},
	{regexp.MustCompile(`(?i)timed? ?out|deadline exceeded`), "timeout", "provider_timeout"},
	{regexp.MustCompile(`(?i)\bis not connected\b|\bnot connected for\b|needs (?:a|the person's own) connection`), "missing_connection", ""},
}

var laterCauses = []struct {
	words *regexp.Regexp
	cause string
}{
	{regexp.MustCompile(`(?i)permission denied|access denied|denied by (?:policy|grant)|egress: denied|forbidden|(?:status|http)[: ]+403`), "permission_denied"},
	{regexp.MustCompile(`(?i)unavailable|connection refused|(?:status|http)[: ]+50[234]`), "unavailable"},
	{regexp.MustCompile(`(?i)too many consecutive failed tool turns`), "failed_steps"},
	{regexp.MustCompile(`(?i)max(?:imum)? iterations`), "max_iterations"},
	{regexp.MustCompile(`(?i)\bcheckouts?:|could not check out|\bcheckout failed`), "checkout"},
	{regexp.MustCompile(`(?i)(?:^|:\s+|\n\s*)sandbox:`), "sandbox"},
}

// because is what each cause means, for the causes said in fixed words.
var because = map[string]string{
	"no_model_provider":     "Its model provider is not enabled. An admin can turn it on in Settings > Model providers.",
	"credential":            "A sign-in or key it uses was refused. An admin can check its connections.",
	"provider_credential":   "Its model provider's key could not be read. An admin can check it in Settings > Model providers.",
	"budget":                "It reached its spending limit. An admin can raise the limit, then you can try again.",
	"rate_limited":          "A service it uses got too many requests. Wait a moment, then try again.",
	"provider_rate_limited": "Its model provider got too many requests. Wait a moment, then try again.",
	"permission_denied":     "It does not have permission to do this. An admin can give it the access it needs.",
	"timeout":               "It ran out of time. Try again, or ask for less at once.",
	"unavailable":           "A service it needs did not answer. Try again shortly.",
	// The console points at the steps above; on GitHub the arrow links them.
	"failed_steps":   "Several steps in a row failed, so it stopped.",
	"max_iterations": "It used every step it may take and could not answer from what it had. Ask for less at once, or ask an admin to raise its step limit.",
	"output_limit":   "Its answer was longer than its model can write in one go. Ask for less at once, or for it in parts.",
	"undeliverable":  "The app this conversation is in refused the answer. Check that the app is still connected, then try again.",
	"max_attempts":   "It failed on every try.",
	"sandbox":        "The sandbox it works in failed.",
	"checkout":       "A repository it works on could not be checked out.",
}

// FailureCause reads the cause of a run's failure from the runtime's error,
// as failureCause in packages/adapter/src/run.ts does.
func FailureCause(err string) string {
	for _, m := range causeMatchers {
		if m.words.MatchString(err) {
			if m.fromModel != "" && fromModelProvider(err) {
				return m.fromModel
			}
			return m.cause
		}
	}
	if refusedTool(err) != "" {
		return "refused_tool"
	}
	for _, m := range laterCauses {
		if m.words.MatchString(err) {
			return m.cause
		}
	}
	if fromModelProvider(err) {
		return "provider_error"
	}
	if strings.Contains(strings.ToLower(err), "max attempts exhausted") {
		return "max_attempts"
	}
	return "unknown"
}

// FailureLine is what failed, in one plain line, as failureLine in
// packages/adapter/src/run.ts says it: the cause's meaning, naming the
// provider or tool the error names, and else the error's own last line.
func FailureLine(err string) string {
	provider := listed(providersIn(err))
	switch cause := FailureCause(err); cause {
	case "data_guard":
		if strings.Contains(strings.ToLower(err), "no verified decision") {
			return "The data guard could not check the request to " + or(provider, "its model provider") + ", so it held it back."
		}
		return "The data guard withheld the request to " + or(provider, "its model provider") + "."
	case "provider_error":
		status := submatch(statusCode, err)
		if model := submatch(modelName, err); status == "404" && model != "" && strings.Contains(strings.ToLower(err), "model") {
			return or(provider, "Its model provider") + " has no model named " + model + "."
		}
		if status != "" {
			return or(provider, "Its model provider") + " answered with an error (" + status + ")."
		}
		return or(provider, "Its model provider") + " answered with an error."
	case "provider_timeout":
		return or(provider, "Its model provider") + " did not answer in time."
	case "refused_tool":
		if tool := refusedTool(err); tool != "" {
			return "The " + toolTitle(tool) + " tool refused its call."
		}
		return "A tool it called refused the call."
	case "missing_connection":
		if service := submatch(notConnected, err); service != "" {
			return service + " is not connected for the person it acts for."
		}
		return "A connection it needs has not been made."
	case "max_attempts", "unknown":
		if line := innerLine(err); line != "" {
			return "It stopped on an error: " + trailingStop.ReplaceAllString(line, "") + "."
		}
		return because["max_attempts"]
	default:
		return because[cause]
	}
}

// fromModelProvider reports whether the model provider is what refused: the
// error has a segment in the runtime's form for one, not under a tool's,
// a server's or a connector's own.
func fromModelProvider(err string) bool {
	text := agentVersion.ReplaceAllString(err, "")
	loc := providerSegment.FindStringIndex(text)
	if loc == nil {
		return false
	}
	return !beforeProvider.MatchString(text[:loc[0]+1])
}

// providersIn is every model provider the error names, each once, in order.
func providersIn(err string) []string {
	var seen []string
	for _, m := range providerName.FindAllStringSubmatch(err, -1) {
		name := m[1]
		if known, ok := providerNames[strings.ToLower(name)]; ok {
			name = known
		}
		if !contains(seen, name) {
			seen = append(seen, name)
		}
	}
	return seen
}

// refusedTool is the tool a refused call named, when the error says one was.
func refusedTool(err string) string { return submatch(refusedToolCall, err) }

// innerLine is the error's last line without the runtime's wrapping, with
// addresses and credential references scrubbed, at most 160 characters.
func innerLine(err string) string {
	line := lastLine(exhausted.ReplaceAllString(err, ""))
	for {
		next := exhausted.ReplaceAllString(line, "")
		for _, w := range []*regexp.Regexp{runtimeWrapper, runtimeName, agentWrapper, runWrapper} {
			next = w.ReplaceAllString(next, "")
		}
		if next == line {
			break
		}
		line = next
	}
	line = addressUser.ReplaceAllString(strings.TrimSpace(line), "$1")
	line = addressQuery.ReplaceAllStringFunc(line, func(whole string) string {
		address := addressQuery.FindStringSubmatch(whole)[1]
		if strings.HasSuffix(whole, ":") {
			return address + ":"
		}
		return address
	})
	line = credentialRef.ReplaceAllString(line, "[hidden]")
	if r := []rune(line); len(r) > 160 {
		line = strings.TrimRightFunc(string(r[:157]), unicode.IsSpace) + "…"
	}
	return line
}

// lastLine is the last non-blank line: runtime errors nest one per line,
// and the cause is the last.
func lastLine(err string) string {
	lines := strings.Split(err, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(lines[i]); s != "" {
			return s
		}
	}
	return ""
}

// toolTitle is a tool name as a person reads it: "github.comment" is
// "GitHub comment".
func toolTitle(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '.' || r == '_' || r == '-' || unicode.IsSpace(r) })
	for i, w := range words {
		if spelled, ok := toolWordSpelling[strings.ToLower(w)]; ok {
			words[i] = spelled
		}
	}
	out := strings.Join(words, " ")
	if out == "" {
		return "Tool call"
	}
	r, size := utf8.DecodeRuneInString(out)
	return string(unicode.ToUpper(r)) + out[size:]
}

// listed joins names: "A", "A and B", "A, B and C".
func listed(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func submatch(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); len(m) > 1 {
		return m[1]
	}
	return ""
}

func or(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
