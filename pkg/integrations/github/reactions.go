package github

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/urmzd/humagen-sdk/orchestration/address"
	transport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"

	"github.com/urmzd/humagen/pkg/egressguard"
)

// A run's status reactions (eyes, rocket, confused, -1) go on the comment or
// issue that asked for the run. GitHub keeps one reaction of each content per
// account and subject, and anyone may add the same contents. So every run of
// one app on one comment shares the app's reactions. The connector's
// reaction sink told its own reactions apart by login alone, so the end of
// one run removed the "eyes" that another run on the same comment still
// showed, and a run that failed removed the "rocket" of one that succeeded.
//
// ReactionOwners keeps which delivery added each of the app's reactions. A
// reaction is known by the id GitHub returned to that delivery's own create
// call, which only the app's token can get. Inside a delivery, the API lists
// only the reactions that the delivery owns. It removes a reaction from
// GitHub only when no other delivery owns it. Reactions of people, of other
// apps, and of other deliveries are never listed to a delivery, so they
// never change what it does.

// ReactionOwners keeps the owners of the app's reactions on each subject (an
// issue, an issue comment or a review comment). A delivery is an opaque id.
type ReactionOwners interface {
	// Owned is the reactions on subject that delivery owns, by GitHub id,
	// with the content of each.
	Owned(tenant, subject, delivery string) (map[int64]string, error)
	// Own records that delivery owns reaction id, of content, on subject.
	Own(tenant, subject, delivery string, id int64, content string) error
	// Release ends delivery's ownership of reaction id. last is true when no
	// delivery owns the reaction now; its record is then removed, and content
	// is what it was.
	Release(tenant, subject, delivery string, id int64) (last bool, content string, err error)
	// Forget removes the records of reactions that are gone from GitHub.
	Forget(tenant, subject string, ids []int64) error
}

// maxReactionPages bounds a read of one subject's reactions, as the
// connector's own reads are bounded.
const maxReactionPages = 100

// KeepReactionOwners makes the API keep the owner of each status reaction it
// adds in owners. Without it, reactions are read and written as the
// connector asks.
func (a *HTTPAPI) KeepReactionOwners(owners ReactionOwners) { a.owners = owners }

// reactionDelivery is the delivery a reaction call is made for: the status
// reactions message whose delivery state the call is inside. It is false for
// any other call, such as a read of the reactions on an answer for feedback.
func (a *HTTPAPI) reactionDelivery(ctx context.Context) (tenant, delivery string, ok bool) {
	if a.owners == nil {
		return "", "", false
	}
	k, ok := egressguard.MessageOf(ctx)
	if !ok || egressguard.MessageKind(k) != "reactions" {
		return "", "", false
	}
	raw, err := json.Marshal(k)
	if err != nil {
		return "", "", false
	}
	sum := sha256.Sum256(raw)
	return k.Tenant, hex.EncodeToString(sum[:16]), true
}

// reactionSubject names what a reaction is on, as the connector's reaction
// path does: a comment, else a review comment, else the issue or pull
// request. Parameters that do not change the subject, such as a pull
// request's head, are left out, so two runs on one comment name it alike.
func reactionSubject(target address.Address) (string, error) {
	if target.Connector != Name || len(target.Path) != 3 {
		return "", fmt.Errorf("github: invalid reaction target")
	}
	root := strings.ToLower(target.Workspace + "/" + target.Path[0])
	if id, _ := target.Param("comment"); id != "" {
		return root + "/issues/comments/" + id, nil
	}
	if id, _ := target.Param("review_comment"); id != "" {
		return root + "/pulls/comments/" + id, nil
	}
	return root + "/issues/" + target.Path[2], nil
}

// ListReactions implements the connector's ReactionAPI. Inside a status
// reactions delivery it lists, on the first page, only the reactions that
// the delivery owns and that GitHub still shows with the content it was
// created with. Outside one it lists what GitHub lists.
func (a *HTTPAPI) ListReactions(ctx context.Context, target address.Address, page int) ([]transport.NativeReaction, error) {
	tenant, delivery, ok := a.reactionDelivery(ctx)
	if !ok {
		return a.HTTPAPI.ListReactions(ctx, target, page)
	}
	subject, err := reactionSubject(target)
	if err != nil {
		return nil, err
	}
	if page > 1 {
		return nil, nil
	}
	owned, err := a.owners.Owned(tenant, subject, delivery)
	if err != nil || len(owned) == 0 {
		// A delivery that owns nothing has nothing to find: its create call
		// returns the app's reaction when there is one already.
		return nil, err
	}
	var out []transport.NativeReaction
	present := map[int64]bool{}
	complete := false
	for p := 1; p <= maxReactionPages; p++ {
		rows, err := a.HTTPAPI.ListReactions(ctx, target, p)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if content, mine := owned[r.ID]; mine && r.Content == content && !present[r.ID] {
				present[r.ID] = true
				out = append(out, r)
			}
		}
		if len(rows) < 100 {
			complete = true
			break
		}
		if len(present) == len(owned) {
			break
		}
	}
	if complete {
		// A reaction someone removed is gone for every owner.
		var gone []int64
		for id := range owned {
			if !present[id] {
				gone = append(gone, id)
			}
		}
		if len(gone) > 0 {
			if err := a.owners.Forget(tenant, subject, gone); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// AddReaction implements the connector's ReactionAPI. Inside a status
// reactions delivery, the reaction GitHub returns is recorded as the
// delivery's own. GitHub returns the app's reaction of that content when one
// is there already, and then the deliveries share it.
func (a *HTTPAPI) AddReaction(ctx context.Context, target address.Address, content string) (int64, error) {
	id, err := a.HTTPAPI.AddReaction(ctx, target, content)
	if err != nil {
		return id, err
	}
	tenant, delivery, ok := a.reactionDelivery(ctx)
	if !ok {
		return id, nil
	}
	subject, err := reactionSubject(target)
	if err != nil {
		return 0, err
	}
	return id, a.owners.Own(tenant, subject, delivery, id, content)
}

// RemoveReaction implements the connector's ReactionAPI. Inside a status
// reactions delivery it ends the delivery's ownership, and removes the
// reaction from GitHub only when no other delivery owns it.
func (a *HTTPAPI) RemoveReaction(ctx context.Context, target address.Address, id int64) error {
	tenant, delivery, ok := a.reactionDelivery(ctx)
	if !ok {
		return a.HTTPAPI.RemoveReaction(ctx, target, id)
	}
	subject, err := reactionSubject(target)
	if err != nil {
		return err
	}
	last, content, err := a.owners.Release(tenant, subject, delivery, id)
	if err != nil || !last {
		return err
	}
	if err := a.HTTPAPI.RemoveReaction(ctx, target, id); err != nil {
		// Still the delivery's own, so its next write removes it.
		return errors.Join(err, a.owners.Own(tenant, subject, delivery, id, content))
	}
	return nil
}
