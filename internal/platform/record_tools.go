package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/records"
)

// These are capabilities of the coordinator. Core specialists receive only
// the brief it gives them. MCP and native calls share one implementation.
type recordDef struct {
	name, description  string
	parts              int
	role               projects.Role
	required, optional string
}

var recordDefs = []recordDef{
	{"list_databases", "List project databases. Pass the project name or ~ as path.", 1, projects.Viewer, "path", "after"},
	{"read_database", "Read field types, views and workflows at project/database.", 2, projects.Viewer, "path", ""},
	{"define_database", "Create a project database or replace its definition. Keep all existing fields and types. Views are named exact filters. A workflow maps a view to a next step for its owner on entering that view.", 2, projects.Owner, "path version fields", "views workflows"},
	{"find_records", "Search a project/database by saved view or exact fields. Follow next as after even on empty filtered pages.", 2, projects.Viewer, "path", "filter view after"},
	{"get_record", "Read one record by project/database/id before making changes.", 3, projects.Viewer, "path", ""},
	{"upsert_record", "Create or replace one complete record. Reuse its stable id. Include the current version and owner when updating. Omitted fields and owner are cleared.", 3, projects.Member, "path version values", "owner"},
	{"link_records", "Connect existing records across projects, or unlink them. Direction is from path to target.", 3, projects.Member, "path relation target", "remove"},
	{"assess_impact", "Trace related work up to four links away. Find affected owners and the records that explain their involvement. Check truncated.", 3, projects.Viewer, "path", ""},
	{"watch_record", "Follow record changes, a view transition, or a verified GitHub merge. Mode self sends you an inbox update. Mode coordinate starts Humagen to identify and notify affected owners. Use remove to stop.", 3, projects.Member, "path mode", "pull view remove"},
	{"notify_stakeholders", "During a coordination event only, notify the affected owners you selected from assess_impact. The server checks access and supplies the event text.", 3, projects.Member, "path recipients", ""},
	{"create_project", "Create a child project under path. Use ~ for the workspace.", 1, projects.Member, "path name", "title description customer"},
	{"draft_library_skill", "Draft a tool-free skill for review in this project. This never publishes or enables a skill.", 1, projects.Owner, "path name description instructions version", ""},
}

var fieldHelp = map[string]string{
	"path":      "Exact project, project/database, or project/database/id. Use ~ for the workspace. Pick lowercase stable ids.",
	"after":     "Cursor from next.",
	"version":   "Current version. Use zero to create.",
	"fields":    "Columns in the database. Preserve existing names and types.",
	"views":     "Named filters. Every condition must match.",
	"workflows": "Next step to send when a record enters the named view.",
	"view":      "Saved view name.",
	"owner":     "Workspace user subject responsible for this record.",
	"relation":  "Relationship name such as blocks or affects.", "target": "Other record's full path.",
	"remove":     "true to remove the link or subscription, otherwise false.",
	"pull":       "Exact GitHub owner/repository#number for a merge in this project. Omit for record changes.",
	"mode":       "self or coordinate. Coordination requires project ownership.",
	"recipients": "Comma-separated affected owner subjects. Never include free-form message text.",
	"name":       "Unique name.", "title": "Display name.", "description": "Short description.", "customer": "Customer name for an account project.",
	"instructions": "Steps to repeat. Do not include personal data or secrets.",
}

func recordToolNames() []string {
	names := make([]string, 0, len(recordDefs))
	for _, d := range recordDefs {
		names = append(names, d.name)
	}
	return names
}

func (p *Platform) registerRecordTools() error {
	for _, d := range recordDefs {
		params := recordParameters(d)
		props := map[string]any{}
		for name, p := range params.Properties {
			props[name] = p.JSONSchema()
		}
		t := SystemTool{Name: d.name, Title: strings.ReplaceAll(d.name, "_", " "), Description: d.description,
			Input:    map[string]any{"type": "object", "properties": props, "additionalProperties": false, "required": strings.Fields(d.required)},
			Exposure: ExposeMCP | ExposeRuns, Permission: auth.ProjectsRead, Category: operations.ReadContext, ReadOnly: true, Parallel: true, Idempotent: true}
		if d.role != projects.Viewer {
			t.Permission = auth.ProjectsWrite
			t.Category = operations.Other
			t.ReadOnly = false
			t.Parallel = false
			t.Idempotent = false
			t.Approval = p.scheduleApproval(func(q ApprovalCall) string {
				data, _ := json.Marshal(q.Call.Arguments)
				return fmt.Sprintf("Allow %s with these values? %s", t.Title, string(data))
			})
		}
		if d.name == "notify_stakeholders" {
			t.Exposure = ExposeRuns
			t.Category = operations.ExternalMessages
			t.Approval = ToolApproval{}
		}
		if d.name == "create_project" || d.name == "draft_library_skill" {
			t.Key = runToolKey(d.name)
			t.Exposure = ExposeRuns
		}
		invoke := func(ctx context.Context, who auth.Principal, raw json.RawMessage, audience []auth.Principal, runID string) (string, error) {
			if len(raw) > 32<<10 {
				return "", records.ErrInvalid
			}
			args, err := decodeRecordArgs(params, raw)
			if err != nil {
				return "", err
			}
			if !who.Can(t.Permission) || !who.Can(auth.ProjectsRead) {
				return "", auth.ErrForbidden
			}
			result, err := p.recordOperation(ctx, d, who, audience, args, runID)
			if err != nil {
				return "", err
			}
			data, err := json.Marshal(result)
			if len(data) > 64<<10 {
				return "", records.ErrLimit
			}
			return string(data), err
		}
		if t.Exposure.MCP() {
			t.Call = func(ctx context.Context, c SystemCall, args json.RawMessage) (SystemResult, error) {
				if !c.Who.Can(t.Permission) {
					return SystemResult{IsError: true, Text: "403: you need " + string(t.Permission)}, nil
				}
				out, err := invoke(ctx, c.Who, args, nil, "")
				if err != nil {
					return SystemResult{IsError: true, Text: err.Error()}, nil
				}
				return SystemResult{Text: out}, nil
			}
		}
		t.Run = func(turn *ToolTurn) (sdktypes.Tool, error) {
			req := turn.Request
			return &sdktypes.ToolFunc{Def: sdktypes.ToolDef{Name: t.Name, Description: t.Description, Parameters: params, Volatile: !t.ReadOnly}, Fn: func(ctx context.Context, args map[string]any) (string, error) {
				who, run, _, err := p.backgroundCaller(req)
				if err != nil {
					return "", err
				}
				if !t.ReadOnly && d.name != "notify_stakeholders" {
					if _, _, _, err = p.schedulePerson(req); err != nil || !req.Park {
						return "", auth.ErrForbidden
					}
				}
				audience, err := p.corpusAudienceOf(req)
				if err != nil || audience.unmapped != 0 || (!audience.direct() && (audience.kind != AudienceGroup || len(audience.readers) == 0 || !t.ReadOnly)) {
					return "", errors.New("use a private conversation for this record operation")
				}
				raw, err := json.Marshal(args)
				if err != nil {
					return "", err
				}
				return invoke(ctx, who, raw, audience.readers, run.ID)
			}}, nil
		}
		if err := p.RegisterSystemTool(t); err != nil {
			return err
		}
	}
	return nil
}

func (p *Platform) recordOperation(ctx context.Context, d recordDef, who auth.Principal, audience []auth.Principal, params recordArgs, runID string) (result any, err error) {
	a := params.text
	path, tenant := a["path"], who.Tenant
	project, err := records.Project(path, d.parts)
	if err != nil {
		return nil, err
	}
	tree := p.Projects.Tree(tenant)
	readable := func(project string) bool {
		for _, r := range append(slices.Clone(audience), who) {
			if r.Tenant != tenant || !r.Can(auth.ProjectsRead) || !tree.Resolve(projects.NameOf(project), ReaderOf(r)).Role.AtLeast(projects.Viewer) {
				return false
			}
		}
		return tree.Has(projects.NameOf(project))
	}
	if !readable(project) {
		return nil, projects.ErrNotFound
	}
	pr, _, err := p.projectRole(tree, who, projects.NameOf(project), d.role)
	if err != nil {
		return nil, err
	}
	if d.role != projects.Viewer && pr.Archived {
		return nil, projects.ErrForbidden
	}
	version := params.version
	switch d.name {
	case "create_project":
		body := map[string]any{"parent": pr.Name, "name": a["name"], "title": a["title"], "description": a["description"]}
		if a["customer"] != "" {
			body["kind"] = "account"
			body["account"] = map[string]string{"customer": a["customer"]}
		}
		return p.recordAPI(ctx, who, d.name, body)
	case "draft_library_skill":
		scope := map[string]string{"kind": "project", "project": pr.Name}
		if pr.IsRoot() {
			scope = map[string]string{"kind": "workspace"}
		}
		def := map[string]any{"name": a["name"], "description": a["description"], "instructions": a["instructions"], "tools": []string{}}
		return p.recordAPI(ctx, who, d.name, map[string]any{"scope": scope, "definition": def, "version": version})
	case "list_databases":
		dbs, next, e := p.Records.Databases(ctx, tenant, project, a["after"])
		return map[string]any{"databases": dbs, "next": next}, e
	case "read_database":
		return p.Records.Database(ctx, tenant, path)
	case "get_record":
		return p.Records.Get(ctx, tenant, path)
	case "find_records":
		return p.Records.Find(ctx, tenant, path, a["view"], a["after"], params.filter)
	case "assess_impact":
		return p.Records.Impact(ctx, tenant, path, readable)
	}
	attempt, err := p.BeginAudit(who, audit.Change{Action: d.name, Resource: "record", ID: path, Project: pr.Name})
	if err != nil {
		return nil, err
	}
	defer func() {
		if finish := attempt.Finish(err); finish != nil {
			p.LogAuditCompletionFailure(finish)
		}
	}()
	switch d.name {
	case "define_database":
		return p.Records.Define(ctx, tenant, records.Database{Path: path, Version: version, Fields: params.fields, Views: params.views, Workflows: params.workflows})
	case "upsert_record":
		row := records.Row{Path: path, Version: version, Owner: a["owner"], Values: params.values}
		if row.Owner != "" && row.Owner != who.Subject && !p.recordReader(tenant, row.Owner, project) {
			return nil, errors.New("owner must be a project reader")
		}
		saved, e := p.Records.Save(ctx, tenant, who.Subject, p.now(), row)
		if e != nil {
			return nil, e
		}
		if e = p.recordChanged(ctx, tenant, saved); e != nil {
			return nil, fmt.Errorf("saved version %d, retry this exact write to finish notifications: %w", saved.Version, e)
		}
		return saved, nil
	case "link_records":
		target, e := records.Project(a["target"], 3)
		if e != nil {
			return nil, e
		}
		other, _, e := p.ProjectRole(who, target, projects.Member)
		if e != nil {
			return nil, e
		}
		if other.Archived {
			return nil, projects.ErrForbidden
		}
		return path, p.Records.Link(ctx, tenant, records.Link{From: path, To: a["target"], Relation: a["relation"]}, params.remove)
	case "watch_record":
		return p.recordWatch(ctx, who, pr, a, params.remove)
	case "notify_stakeholders":
		return p.notifyRecordOwners(ctx, who, runID, path, a["recipients"])
	}
	return nil, records.ErrInvalid
}

func (p *Platform) recordAPI(ctx context.Context, who auth.Principal, name string, body map[string]any) (any, error) {
	out, err := p.scheduleOperation(ctx, who, name, map[string]any{"body": body})
	if err != nil {
		return nil, err
	}
	return json.RawMessage(out), nil
}
