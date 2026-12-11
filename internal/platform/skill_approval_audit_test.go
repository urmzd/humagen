package platform_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/urmzd/humagen/pkg/audit"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/state"
)

type approvalAuditFault struct{ state.Store }

var errApprovalAudit = errors.New("simulated audit storage fault")

func (s approvalAuditFault) Write(ctx context.Context, ns string, ops ...state.Op) error {
	for _, op := range ops {
		if ns == "audit" && bytes.Contains(op.Value, []byte(`"action":"skill.proposal.approve"`)) {
			return errApprovalAudit
		}
	}
	return s.Store.Write(ctx, ns, ops...)
}

func TestFailedApprovalAuditLeavesNoWorkspaceDraft(t *testing.T) {
	p := start(t, call.Limits{})
	shareField(t, p, "")
	r := publishInField(t, p, "launch-plan", "List the launch steps in order.")
	proposal, err := p.ProposeSkill(t.Context(), shareAda, r.ID, r.Version)
	if err != nil {
		t.Fatal(err)
	}
	p.Audit, err = audit.Open(approvalAuditFault{state.NewMemory()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.ApproveProposal(t.Context(), shareRoot, proposal.ID, nil)
	if !errors.Is(err, errApprovalAudit) {
		t.Fatalf("unexpected approval result %v", err)
	}
	history, err := p.SkillLibrary.History(tenant, library.Scope{Kind: "workspace"}, r.Name)
	if err != nil {
		t.Fatal(err)
	}
	after, err := p.SkillLibrary.Proposal(tenant, proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 0 || after.State != library.ProposalOpen {
		t.Errorf("approval returned the simulated storage error; workspace revisions=%d; proposal state=%s", len(history), after.State)
	}
}
