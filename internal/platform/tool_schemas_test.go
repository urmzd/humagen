package platform

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/provider/google"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/evals"
	"github.com/urmzd/humagen/pkg/prompts"
)

// runToolDefs is the definition of every tool a run can be offered, built
// the way a turn builds its tools: from the registry, by name. A connector
// action is not built here, since no client is seated.
func runToolDefs(t *testing.T, p *Platform) []sdktypes.ToolDef {
	t.Helper()
	req := runtime.Request{Tenant: "acme", RunID: "r1", Definition: native.Revision{Spec: native.Spec{Name: "lead"}}}
	tools, err := p.registryTools()(req, func(event.Action) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	all, err := p.SystemTools()
	if err != nil {
		t.Fatal(err)
	}
	var out []sdktypes.ToolDef
	for _, tl := range all {
		if !tl.Exposure.Runs() || tl.Upstream {
			continue
		}
		if got, err := tools.Lookup(tl.Name); err == nil {
			out = append(out, got.Definition())
		}
	}
	// No knowledge base is given to lead, so its turn is not offered the
	// search, which is held to the same rules.
	out = append(out, p.corpusSearchTool(req).Definition())
	if len(out) < 40 {
		t.Fatalf("built %d run tools, want the registry's", len(out))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// asksForJSON matches a property's words that name JSON, and toolAsksForJSON
// a tool's own words that ask for it. A tool may say it returns JSON.
var (
	asksForJSON     = regexp.MustCompile(`\bJSON\b`)
	toolAsksForJSON = regexp.MustCompile(`(?i)\bJSON (array|object)\b|\bas JSON\b`)
)

// stringsThatHoldJSON are the string properties that may name JSON, each
// with the reason a string is the right type for it.
var stringsThatHoldJSON = map[string]string{
	// The property is a file's whole text. For format=native that text is
	// JSON, and for every other format it is not.
	ToolFileWrite + ".content": "a file's text, which is JSON for one format only",
}

// A tool that asks for JSON declares an array or an object, not a string.
// The Humagen SDK checks a call's arguments against the schema before the tool runs,
// so a string property refuses the array or object its words ask for.
// The test reads words only: it catches a property, or a tool, whose
// description mentions JSON. A string property that takes structured text
// without saying JSON passes it.
func TestNoToolAsksForJSONInAStringProperty(t *testing.T) {
	p := registryPlatform(t)
	var found []string
	for _, def := range runToolDefs(t, p) {
		typed := false
		for name, prop := range def.Parameters.Properties {
			if prop.Type != sdktypes.SchemaString {
				typed = true
				continue
			}
			key := def.Name + "." + name
			if asksForJSON.MatchString(prop.Description) && stringsThatHoldJSON[key] == "" {
				found = append(found, key+": "+prop.Description)
			}
		}
		// The tool's own words ask for JSON, and every property is a string.
		if toolAsksForJSON.MatchString(def.Description) && !typed && !slices.ContainsFunc(found, func(s string) bool { return strings.HasPrefix(s, def.Name+".") }) {
			allowed := false
			for name := range def.Parameters.Properties {
				allowed = allowed || stringsThatHoldJSON[def.Name+"."+name] != ""
			}
			if !allowed {
				found = append(found, def.Name+": "+def.Description)
			}
		}
	}
	sort.Strings(found)
	if len(found) > 0 {
		t.Errorf("%d tools ask for JSON in a string property:\n%s", len(found), strings.Join(found, "\n"))
	}
	for key := range stringsThatHoldJSON {
		tool, prop, _ := strings.Cut(key, ".")
		if !slices.ContainsFunc(runToolDefs(t, p), func(d sdktypes.ToolDef) bool {
			return d.Name == tool && d.Parameters.Properties[prop].Type == sdktypes.SchemaString
		}) {
			t.Errorf("%s is allowed to hold JSON as a string, and is no string property of a run tool", key)
		}
	}
}

// asksForANumber matches a property's words that ask for a count, an
// offset or a bounded whole number, such as "How many hours back to look,
// 1 to 720".
var asksForANumber = regexp.MustCompile(`(?i)\bhow many\b|\boffset\b|\b\d+ to \d+\b`)

// stringsThatHoldNumbers are the string properties whose words match
// asksForANumber, each with the reason a string is the right type for it.
var stringsThatHoldNumbers = map[string]string{}

// A tool that asks for a number declares an integer or a number, not a
// string. The Humagen SDK checks a call's arguments against the schema before the
// tool runs, so a string property refuses the number a model sends:
// runs_summary refused {"hours": 24} with "property "hours" must be string,
// got number".
func TestNoToolAsksForANumberInAStringProperty(t *testing.T) {
	defs := runToolDefs(t, registryPlatform(t))
	var found []string
	for _, def := range defs {
		for name, prop := range def.Parameters.Properties {
			key := def.Name + "." + name
			if prop.Type == sdktypes.SchemaString && asksForANumber.MatchString(prop.Description) && stringsThatHoldNumbers[key] == "" {
				found = append(found, key+": "+prop.Description)
			}
		}
	}
	sort.Strings(found)
	if len(found) > 0 {
		t.Errorf("%d tools ask for a number in a string property:\n%s", len(found), strings.Join(found, "\n"))
	}
	for _, c := range []struct {
		tool, prop string
		value      any
	}{
		{ToolRunsSummary, "hours", float64(24)},
		{ToolProjectChanges, "days", float64(7)},
		{ToolArtifactList, "limit", float64(5)},
		{ToolArtifactRead, "offset", float64(1024)},
		{ToolCatalogSearch, "limit", float64(10)},
		{ToolCorpusSearch, "limit", float64(8)},
		{ToolGoalStart, "turns", float64(5)},
	} {
		def := toolDef(t, defs, c.tool)
		if err := sdktypes.ValidateToolArgs(def.Parameters, map[string]any{c.prop: c.value}); err != nil && strings.Contains(err.Error(), c.prop) {
			t.Errorf("%s refuses the number it asks for: %v", c.tool, err)
		}
	}
}

// numArg reads a property declared as a number as the text a tool parses,
// and keeps reading the string a caller that skips the schema check sends.
func TestNumArgReadsANumberAndItsText(t *testing.T) {
	for _, c := range []struct {
		value any
		want  string
	}{
		{float64(24), "24"}, {json.Number("24"), "24"}, {24, "24"}, {int64(24), "24"},
		{" 24 ", "24"}, {"", ""}, {nil, ""}, {float64(2.5), "2.5"}, {true, "true"},
	} {
		if got := numArg(map[string]any{"n": c.value}, "n"); got != c.want {
			t.Errorf("numArg(%#v) = %q, want %q", c.value, got, c.want)
		}
	}
	if got := numArg(map[string]any{}, "n"); got != "" {
		t.Errorf("numArg of an absent property = %q", got)
	}
}

// toolDef is one run tool's definition.
func toolDef(t *testing.T, defs []sdktypes.ToolDef, name string) sdktypes.ToolDef {
	t.Helper()
	for _, d := range defs {
		if d.Name == name {
			return d
		}
	}
	t.Fatalf("no run tool %q", name)
	return sdktypes.ToolDef{}
}

// jsonTools are the tools that take an array or an object, with a value a
// model sends for each.
var jsonTools = []struct {
	tool, prop, typ string
	value           any
}{
	{ToolPublish, "edits", sdktypes.SchemaArray, []any{map[string]any{"old": "Costs fell", "new": "Costs held"}}},
	{ToolRecordEval, "checks", sdktypes.SchemaArray, []any{map[string]any{"kind": "contains", "value": "evidence"}}},
	{ToolWriteEval, "suite", sdktypes.SchemaObject, map[string]any{
		"name": "evidence", "target": "agent", "subject": "writer",
		"cases": []any{map[string]any{"id": "1", "input": "question", "checks": []any{map[string]any{"kind": "contains", "value": "evidence"}}}},
	}},
	{ToolWorkspacePrompt, "config", sdktypes.SchemaObject, map[string]any{"workspace": "Be brief.", "slack_word_budget": float64(300)}},
	{ToolPreviewWorkspacePrompt, "config", sdktypes.SchemaObject, map[string]any{"workspace": "Be brief.", "slack_word_budget": float64(300)}},
}

// Each tool that takes JSON declares the array or object it takes, so the
// value a model sends passes the Humagen SDK's check of a call's arguments, and no
// nested array is without items or nested object without properties.
func TestToolsThatTakeJSONDeclareIt(t *testing.T) {
	defs := runToolDefs(t, registryPlatform(t))
	for _, c := range jsonTools {
		def := toolDef(t, defs, c.tool)
		prop := def.Parameters.Properties[c.prop]
		if prop.Type != c.typ {
			t.Errorf("%s.%s is declared %q, want %q", c.tool, c.prop, prop.Type, c.typ)
		}
		if err := sdktypes.ValidateToolArgs(def.Parameters, map[string]any{c.prop: c.value}); err != nil && strings.Contains(err.Error(), c.prop) {
			t.Errorf("%s refuses the %s it asks for: %v", c.tool, c.typ, err)
		}
		// What Anthropic and OpenAI are sent: PropertyDef.JSONSchema.
		var problems []string
		describedJSONSchema(prop.JSONSchema(), c.tool+"."+c.prop, &problems)
		for _, problem := range problems {
			t.Error(problem)
		}
	}
}

// describedJSONSchema checks one JSON Schema node as the Anthropic and OpenAI
// adapters send it: an array says what it holds, and an object names its
// properties and requires only ones it names.
func describedJSONSchema(node map[string]any, path string, problems *[]string) {
	switch node["type"] {
	case sdktypes.SchemaArray:
		items, ok := node["items"].(map[string]any)
		if !ok {
			*problems = append(*problems, path+" is an array with no items")
			return
		}
		describedJSONSchema(items, path+"[]", problems)
	case sdktypes.SchemaObject:
		props, _ := node["properties"].(map[string]any)
		if len(props) == 0 {
			*problems = append(*problems, path+" is an object with no properties")
		}
		required, _ := node["required"].([]string)
		for _, name := range required {
			if _, ok := props[name]; !ok {
				*problems = append(*problems, path+" requires "+name+", which it does not declare")
			}
		}
		for name, child := range props {
			if m, ok := child.(map[string]any); ok {
				describedJSONSchema(m, path+"."+name, problems)
			}
		}
	case sdktypes.SchemaString, sdktypes.SchemaInteger, sdktypes.SchemaNumber, sdktypes.SchemaBoolean:
	default:
		*problems = append(*problems, path+" has type "+strings.TrimSpace(strings.Join([]string{"", toText(node["type"])}, " ")))
	}
}

func toText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// googleDeclarations sends defs to Google through the Humagen SDK's adapter, the one
// the google kind builds, and returns the function declarations of the
// request it wrote, by name.
func googleDeclarations(t *testing.T, defs []sdktypes.ToolDef) map[string]map[string]any {
	t.Helper()
	seen := make(chan map[string]any, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		seen <- body
		http.Error(w, `{"error":{"code":400,"message":"stop","status":"INVALID_ARGUMENT"}}`, http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("GOOGLE_GEMINI_BASE_URL", srv.URL)
	p, err := google.New(t.Context(), google.Config{APIKey: "k", Model: "gemini-3-flash-preview"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Stream(t.Context(), sdktypes.Request{Messages: sdktypes.ForModel([]sdktypes.Message{sdktypes.UserMsg(sdktypes.TextPart{Text: "hi"})}), Tools: defs})
	if err == nil {
		for range out {
		}
	}
	var body map[string]any
	select {
	case body = <-seen:
	default:
		t.Fatal("no request reached the provider")
	}
	found := map[string]map[string]any{}
	tools, _ := body["tools"].([]any)
	for _, tool := range tools {
		m, _ := tool.(map[string]any)
		decls, _ := m["functionDeclarations"].([]any)
		for _, d := range decls {
			decl, _ := d.(map[string]any)
			name, _ := decl["name"].(string)
			found[name] = decl
		}
	}
	return found
}

// describedForGoogle checks one schema node of a Google request below a
// tool's parameters. Google refuses an array without items and an object
// without properties, and a request holds every tool, so one such node
// fails every call the run makes.
func describedForGoogle(node map[string]any, path string, problems *[]string) {
	switch node["type"] {
	case "ARRAY":
		items, ok := node["items"].(map[string]any)
		if !ok {
			*problems = append(*problems, path+" is an ARRAY with no items")
			return
		}
		describedForGoogle(items, path+"[]", problems)
	case "OBJECT":
		props, _ := node["properties"].(map[string]any)
		if len(props) == 0 {
			*problems = append(*problems, path+" is an OBJECT with no properties")
		}
		required, _ := node["required"].([]any)
		for _, name := range required {
			if _, ok := props[toName(name)]; !ok {
				*problems = append(*problems, path+" requires "+toName(name)+", which it does not declare")
			}
		}
		for name, child := range props {
			if m, ok := child.(map[string]any); ok {
				describedForGoogle(m, path+"."+name, problems)
			}
		}
	case "STRING", "INTEGER", "NUMBER", "BOOLEAN":
	default:
		*problems = append(*problems, path+" has type "+toText(node["type"]))
	}
}

func toName(v any) string {
	s, _ := v.(string)
	return s
}

// Every run tool, converted for Google as a run's request is, declares what
// each property holds in a form Google takes. The tools that take JSON reach
// it as the arrays and objects they declare.
func TestEveryRunToolConvertsForGoogle(t *testing.T) {
	defs := runToolDefs(t, registryPlatform(t))
	decls := googleDeclarations(t, defs)
	if len(decls) != len(defs) {
		t.Fatalf("Google was sent %d tools of %d", len(decls), len(defs))
	}
	var problems []string
	for name, decl := range decls {
		params, _ := decl["parameters"].(map[string]any)
		props, _ := params["properties"].(map[string]any)
		for prop, node := range props {
			if m, ok := node.(map[string]any); ok {
				describedForGoogle(m, name+"."+prop, &problems)
			}
		}
	}
	sort.Strings(problems)
	for _, problem := range problems {
		t.Error(problem)
	}
	want := map[string]string{sdktypes.SchemaArray: "ARRAY", sdktypes.SchemaObject: "OBJECT"}
	for _, c := range jsonTools {
		params, _ := decls[c.tool]["parameters"].(map[string]any)
		props, _ := params["properties"].(map[string]any)
		node, _ := props[c.prop].(map[string]any)
		if node["type"] != want[c.typ] {
			t.Errorf("Google is sent %s.%s as %v, want %s", c.tool, c.prop, node["type"], want[c.typ])
		}
	}
	// The shapes, as Google reads them.
	at := func(tool string, path ...string) map[string]any {
		params, _ := decls[tool]["parameters"].(map[string]any)
		node := params
		for _, step := range path {
			next, _ := node[step].(map[string]any)
			node = next
		}
		return node
	}
	for what, node := range map[string]map[string]any{
		"an edit's old text":      at(ToolPublish, "properties", "edits", "items", "properties", "old"),
		"an edit's new text":      at(ToolPublish, "properties", "edits", "items", "properties", "new"),
		"a check's kind":          at(ToolRecordEval, "properties", "checks", "items", "properties", "kind"),
		"a suite's case's checks": at(ToolWriteEval, "properties", "suite", "properties", "cases", "items", "properties", "checks", "items", "properties", "value"),
		"a config's workspace":    at(ToolWorkspacePrompt, "properties", "config", "properties", "workspace"),
		"a preview's workspace":   at(ToolPreviewWorkspacePrompt, "properties", "config", "properties", "workspace"),
	} {
		if node["type"] != "STRING" {
			t.Errorf("Google is not sent %s as a string: %v", what, node)
		}
	}
	if budget := at(ToolWorkspacePrompt, "properties", "config", "properties", "slack_word_budget"); budget["type"] != "INTEGER" {
		t.Errorf("Google is not sent the word budget as an integer: %v", budget)
	}
}

// A tool reads its JSON argument as the value a model sends, and as a string
// holding the same JSON from a caller that does not check arguments. The
// bounds are the same for both.
func TestJSONArgumentsAreReadAsValuesAndAsStrings(t *testing.T) {
	both := func(key string, value any) []map[string]any {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return []map[string]any{{key: value}, {key: string(raw)}}
	}
	for _, args := range both("checks", []any{map[string]any{"kind": "contains", "value": "evidence"}}) {
		got, err := checksArg(args)
		if err != nil || len(got) != 1 || got[0] != (evals.Check{Kind: evals.Contains, Value: "evidence"}) {
			t.Errorf("checks from %T = %+v, %v", args["checks"], got, err)
		}
	}
	for _, args := range both("config", map[string]any{"platform": "Be exact.", "workspace": "Be brief.", "slack_word_budget": float64(300)}) {
		got, err := promptsConfigArg(args)
		if err != nil || got != (prompts.Config{Platform: "Be exact.", Workspace: "Be brief.", SlackWords: 300}) {
			t.Errorf("config from %T = %+v, %v", args["config"], got, err)
		}
	}
	for _, args := range both("config", map[string]any{"workspace": "Be brief.", "tone": "warm"}) {
		if _, err := promptsConfigArg(args); err == nil {
			t.Errorf("config from %T took a field it does not have", args["config"])
		}
	}
	suite := map[string]any{
		"name": "evidence", "target": "agent", "subject": "writer", "pass_rate": float64(80), "every_seconds": float64(3600),
		"cases": []any{map[string]any{"id": "1", "input": "question", "checks": []any{map[string]any{"kind": "contains", "value": "evidence"}}}},
	}
	for _, args := range both("suite", suite) {
		got, err := suiteArg(args)
		if err != nil || got.Name != "evidence" || got.Target != evals.Agent || got.PassRate != 80 || got.EverySeconds != 3600 || len(got.Cases) != 1 || got.Cases[0].Checks[0].Value != "evidence" {
			t.Errorf("suite from %T = %+v, %v", args["suite"], got, err)
		}
	}
	for _, args := range both("suite", map[string]any{"name": "evidence", "owner": "ada"}) {
		if _, err := suiteArg(args); err == nil {
			t.Errorf("suite from %T took a field it does not have", args["suite"])
		}
	}
	for _, args := range both("suite", map[string]any{"name": "evidence", "description": strings.Repeat("x", 128000)}) {
		if _, err := suiteArg(args); err == nil {
			t.Errorf("suite from %T passed its size limit", args["suite"])
		}
	}
	for _, args := range both("edits", []any{map[string]any{"old": "Costs fell", "new": "Costs held"}}) {
		got, err := editsArg(args)
		var edits []artifactEdit
		if err != nil || json.Unmarshal([]byte(got), &edits) != nil || len(edits) != 1 || edits[0] != (artifactEdit{Old: "Costs fell", New: "Costs held"}) {
			t.Errorf("edits from %T = %q, %v", args["edits"], got, err)
		}
	}
	// No edits: absent, null, an empty array and an empty string.
	for _, args := range []map[string]any{{}, {"edits": nil}, {"edits": []any{}}, {"edits": ""}} {
		if got, err := editsArg(args); got != "" || err != nil {
			t.Errorf("no edits from %v = %q, %v", args, got, err)
		}
	}
	// An absent or null config or suite is refused by name, not as an empty read.
	for _, args := range []map[string]any{{}, {"config": nil}, {"suite": nil}} {
		if _, err := promptsConfigArg(args); err == nil || !strings.Contains(err.Error(), "config is required") {
			t.Errorf("config from %v = %v, want it required", args, err)
		}
		if _, err := suiteArg(args); err == nil || !strings.Contains(err.Error(), "suite is required") {
			t.Errorf("suite from %v = %v, want it required", args, err)
		}
	}
	// A value that is neither is refused, not read as nothing.
	if _, err := editsArg(map[string]any{"edits": 3.0}); err == nil {
		t.Error("a number was read as edits")
	}
	if _, err := checksArg(map[string]any{"checks": map[string]any{"kind": "contains"}}); err == nil {
		t.Error("an object was read as checks")
	}
}

// write_eval_suite saves a suite given as the object it declares.
func TestWriteEvalSuiteTakesAnObject(t *testing.T) {
	p := registryPlatform(t)
	defer func() { _ = p.Close() }()
	if _, err := p.Agents.Create(t.Context(), "acme", wire.AgentSpec{Name: "writer", Provider: "offline", Model: "offline", SystemPrompt: "cite evidence"}, "test"); err != nil {
		t.Fatal(err)
	}
	req := runtime.Request{Tenant: "acme", Definition: native.Revision{Spec: native.Spec{Name: BuiltinBuilder}}}
	suite := map[string]any{
		"name": "evidence", "target": "agent", "subject": "writer",
		"cases": []any{map[string]any{"id": "1", "input": "question", "checks": []any{map[string]any{"kind": "contains", "value": "evidence"}}}},
	}
	if _, err := p.builderWriteEvalTool(req).Execute(t.Context(), map[string]any{"suite": suite}); err != nil {
		t.Fatalf("a suite given as an object could not be written: %v", err)
	}
	kept, err := p.Evals.Get("acme", "evidence")
	if err != nil || kept.Subject != "writer" || len(kept.Cases) != 1 || kept.Cases[0].Checks[0] != (evals.Check{Kind: evals.Contains, Value: "evidence"}) {
		t.Fatalf("the suite kept = %+v, %v", kept, err)
	}
}
