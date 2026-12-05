package platform

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/urmzd/humagen/pkg/accounts"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/integrations/github"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/saige/orchestration/connector"
	transport "github.com/urmzd/saige/orchestration/connectors/github"
)

// authorizeFixPull binds repository writes to the actual run's requester.
// Runtime operation gates independently require both file and external-write
// permission/approval, and the connector confines its explicit destination.
func (p *Platform) authorizeFixPull(c clients.Client, api transport.API) func(context.Context, transport.Ref) error {
	return func(ctx context.Context, ref transport.Ref) error {
		current, enabled := p.currentInstallation(c)
		if !enabled || current.GitHub == nil || !current.GitHub.FixPullRequests || !current.AllowsAction("github_create_fix_pr") {
			return fmt.Errorf("github: fix PR capability is unavailable")
		}
		run, err := p.Runs.Get(c.Tenant, connector.RunID(ctx))
		if err != nil {
			return err
		}
		if run.Tenant != c.Tenant || !current.Routes(run.Agent) {
			return fmt.Errorf("github: run is outside installation")
		}
		login := ""
		if run.Origin == "github" && run.Client == c.ID && !run.Actor.Bot {
			login = run.Actor.ID
		}
		if login == "" {
			person := runs.AskedBy(run)
			if person != "" {
				linked, err := p.Accounts.Of(c.Tenant, accounts.GitHub, person)
				if err == nil {
					return p.authorizeLinkedFixPull(ctx, api, c.Tenant, person, linked.ID, ref)
				}
				if !errors.Is(err, accounts.ErrNotFound) {
					return fmt.Errorf("github: could not verify the requester's linked account")
				}
				for name, subject := range current.GitHub.People {
					if subject == person {
						if login != "" {
							return fmt.Errorf("github: requester has ambiguous GitHub identity")
						}
						login = name
					}
				}
			}
		}
		if login == "" {
			return fmt.Errorf("github: link your GitHub account in Settings > Connections to request a pull request")
		}
		writer, ok := api.(transport.MutationAPI)
		if !ok {
			return fmt.Errorf("github: repository permissions cannot be checked")
		}
		allowed, err := writer.CanWrite(ctx, ref, login)
		if err != nil {
			return err
		}
		if !allowed {
			return fmt.Errorf("github: requester no longer has repository write permission")
		}
		return nil
	}
}

func (p *Platform) authorizeLinkedFixPull(ctx context.Context, api transport.API, tenant, person, accountID string, ref transport.Ref) error {
	id, err := strconv.ParseInt(accountID, 10, 64)
	if err != nil || id <= 0 {
		return fmt.Errorf("github: the linked GitHub account is invalid")
	}
	// The run's requester already passed its surface's admission policy.
	// Verify the account and workspace membership here. The GitHub ingress
	// check only has a subject and would drop console sign-in group grants.
	if subject, _ := p.linkedPerson(tenant, accounts.GitHub, "", accountID); subject != person {
		return fmt.Errorf("github: the linked GitHub account cannot act for this workspace member")
	}
	writer, ok := api.(github.LinkedWriterAPI)
	if !ok {
		return fmt.Errorf("github: linked repository permissions cannot be checked")
	}
	allowed, err := writer.CanWriteAs(ctx, ref, id)
	if err != nil {
		return err
	}
	if !allowed {
		return fmt.Errorf("github: your linked account needs write access to %s/%s", ref.Owner, ref.Repo)
	}
	if subject, _ := p.linkedPerson(tenant, accounts.GitHub, "", accountID); subject != person {
		return fmt.Errorf("github: the linked account changed while checking repository access")
	}
	return nil
}
