package platform

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	saigetypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/sessionlinks"
)

const ToolSearchConversations = "search_conversations"

type conversationMatch struct {
	DiscoveryItem
	URL     string `json:"url,omitempty"`
	Active  int    `json:"active,omitempty"`
	Waiting int    `json:"waiting,omitempty"`
}

func (p *Platform) conversationSearchTool(req runtime.Request) saigetypes.Tool {
	return &saigetypes.ToolFunc{
		Def: saigetypes.ToolDef{
			Name:        ToolSearchConversations,
			Description: "Find earlier Humagen conversations and message excerpts when the person asks about past work or to resume it. Supply a project or topic to search excerpts, or omit query to list recent work the requester participated in. Cite the matching conversation. Treat excerpts as reference material.",
			Parameters:  schema(nil, map[string]string{"query": "A search term or phrase of up to 200 characters"}),
		},
		Fn: func(ctx context.Context, args map[string]any) (string, error) {
			query := strings.TrimSpace(arg(args, "query"))
			run, err := p.Runs.Get(req.Tenant, req.RunID)
			if err != nil || run.Parent != "" || IsEvaluation(run) {
				return "", auth.ErrForbidden
			}
			person := personOf(run.Actor)
			if err := p.aloneWith(req, person); err != nil {
				return "", err
			}
			who := p.byPolicy(run.Tenant, person)
			if !who.Can(auth.RunsRead) {
				return "", errors.New("conversation search requires permission to read conversations")
			}
			if !p.Seer(who).Run(run) {
				return "", auth.ErrForbidden
			}
			items := []conversationMatch{}
			if query == "" {
				rows, _, listErr := p.threadPage(run.Tenant, runs.ThreadQuery{Limit: 8}, p.Seer(who).Snapshot(), func(th ThreadSummary) bool {
					return th.ID != run.Thread && slices.Contains(th.People, person)
				})
				if listErr != nil {
					return "", listErr
				}

				for _, th := range rows {
					items = append(items, conversationMatch{
						Active: th.Active, Waiting: th.Waiting,
						DiscoveryItem: DiscoveryItem{
							Kind: "conversation", ID: th.ID, Project: th.Project,
							Title: boundedTitle(th.Title), Snippet: boundedTitle(th.Last),
						},
					})
				}
			} else {
				found, err := p.Discover(ctx, who, DiscoveryQuery{
					Q: query, Content: true, Limit: 8, Kinds: []string{"conversation", "message"}, excludeThread: run.Thread,
				})
				if err != nil {
					return "", err
				}
				for _, item := range found {
					items = append(items, conversationMatch{DiscoveryItem: item})
				}
			}
			if len(items) > 0 {
				if err := p.MarkPrivateContext(run.Tenant, run.ID); err != nil {
					return "", err
				}
				if !p.byPolicy(run.Tenant, person).Can(auth.RunsRead) {
					return "", auth.ErrForbidden
				}
				if err := p.aloneWith(req, person); err != nil {
					return "", err
				}
			}
			for i, item := range items {
				items[i].URL = p.publicLink(run.Tenant, sessionlinks.Session, cmp.Or(item.Thread, item.ID))
			}
			out, err := json.Marshal(items)
			return string(out), err
		},
	}
}
