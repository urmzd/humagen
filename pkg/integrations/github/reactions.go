package github

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/address"
	transport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"

	"github.com/urmzd/humagen/pkg/egressguard"
)

// A run's status reactions (eyes, rocket, confused, -1) go on the comment or
// issue that asked for the run. GitHub keeps one reaction of each content per
// account and subject, and anyone may add the same contents. So every run of
// one App on one comment shares the App's reactions. The connector's
// reaction sink told its own reactions apart by login alone, so the end of
// one run removed the "eyes" that another run on the same comment still
// showed, and a run that failed removed the "rocket" of one that succeeded.
//
// ReactionOwners keeps which delivery owns each of the App's reactions. A
// reaction is known by its GitHub id, as GitHub returned it to the
// delivery's own create call. Inside a delivery, the API lists only the
// reactions the delivery owns, and removes a reaction from GitHub only when
// no other delivery owns it.
//
// An "eyes" of the App that no delivery owns is stale: no run ends on eyes.
// It is left when a create's answer was lost, when a process stopped between
// a create and its record, and by runs that were working when this was
// deployed. The next delivery on the subject takes it as its own, so it is
// kept while that delivery works and removed when it ends. A final status
// (rocket, -1, confused) that no delivery owns is left alone: it may be the
// only record of how an earlier run ended. The App's reactions are told
// apart by the App's user id and login, never by content alone. Reactions
// of people and of other Apps are never listed to a delivery.

// OwnedReaction is one of the App's reactions on a subject: its content and
// the deliveries that own it. No owners means its removal is under way.
type OwnedReaction struct {
	Content string
	Owners  []string
}

// ReactionOwners keeps the owners of the App's reactions on each subject (an
// issue, an issue comment or a review comment). A delivery is an opaque id.
type ReactionOwners interface {
	// Subject is every reaction of the App on subject that is recorded, by
	// GitHub id.
	Subject(tenant, subject string) (map[int64]OwnedReaction, error)
	// Own records that each of owners owns reaction id, of content, on
	// subject.
	Own(tenant, subject string, id int64, content string, owners ...string) error
	// Release ends delivery's ownership of reaction id. last is true when no
	// delivery owns it now: the record stays, with no owners, until Drop.
	Release(tenant, subject, delivery string, id int64) (last bool, content string, err error)
	// Drop removes the record of reaction id once it was removed from
	// GitHub, and returns the owners it gained since its release.
	Drop(tenant, subject string, id int64) (owners []string, err error)
	// Forget removes the records of reactions that are gone from GitHub.
	Forget(tenant, subject string, ids []int64) error
}

// maxReactionPages bounds a read of one subject's reactions, as the
// connector's own reads are bounded.
const maxReactionPages = 100

// staleStatus is the one status no run ends on.
const staleStatus = "eyes"

// KeepReactionOwners makes the API keep the owner of each status reaction in
// owners. login is the App's bot account, which adds them. Without owners,
// reactions are read and written as the connector asks.
func (a *HTTPAPI) KeepReactionOwners(owners ReactionOwners, login string) {
	a.owners, a.reactionLogin = owners, login
}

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

// ReactionsPath is the API path of the reactions on what target names, as
// the connector reads them: a comment, else a review comment, else the issue
// or pull request.
func ReactionsPath(target address.Address) (string, error) {
	if target.Connector != Name || len(target.Path) != 3 {
		return "", fmt.Errorf("github: invalid reaction target")
	}
	root := "/repos/" + target.Workspace + "/" + target.Path[0]
	if id, _ := target.Param("comment"); id != "" {
		return root + "/issues/comments/" + id + "/reactions", nil
	}
	if id, _ := target.Param("review_comment"); id != "" {
		return root + "/pulls/comments/" + id + "/reactions", nil
	}
	return root + "/issues/" + target.Path[2] + "/reactions", nil
}

// reactionSubject names what a reaction is on. Parameters that do not change
// the subject, such as a pull request's head, are left out, so two runs on
// one comment name it alike.
func reactionSubject(target address.Address) (string, error) {
	path, err := ReactionsPath(target)
	if err != nil {
		return "", err
	}
	return strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(path, "/repos/"), "/reactions")), nil
}

// appReaction is a reaction as GitHub lists it, with its account's id.
type appReaction struct {
	ID      int64  `json:"id"`
	Content string `json:"content"`
	User    struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"user"`
}

func (r appReaction) native() transport.NativeReaction {
	var n transport.NativeReaction
	n.ID, n.Content = r.ID, r.Content
	n.User.Login, n.User.Type = r.User.Login, r.User.Type
	return n
}

// get reads one GitHub API path into out, following no redirect.
func (a *HTTPAPI) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.base+path, nil)
	if err != nil {
		return err
	}
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	client := *a.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return ErrReadRedirected }
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("github: GET %s: status %d", strings.SplitN(path, "?", 2)[0], resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}

// appUser is the id of the App's bot account, learned from a reaction the
// App is known to own, or else read from GitHub. It is 0 when neither tells.
func (a *HTTPAPI) appUser(ctx context.Context) int64 {
	if id := a.reactionUser.Load(); id > 0 || a.reactionLogin == "" {
		return id
	}
	// Read for no message, so a failed lookup is no failure of a delivery.
	lookup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if deadline, ok := ctx.Deadline(); ok {
		lookup, cancel = context.WithDeadline(lookup, deadline)
		defer cancel()
	}
	var user struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Type  string `json:"type"`
	}
	if err := a.get(lookup, "/users/"+url.PathEscape(a.reactionLogin), &user); err != nil {
		return 0
	}
	if user.ID <= 0 || user.Type != "Bot" || !strings.EqualFold(user.Login, a.reactionLogin) {
		return 0
	}
	a.reactionUser.Store(user.ID)
	return user.ID
}

// ListReactions implements the connector's ReactionAPI. Inside a status
// reactions delivery it lists, on the first page, the reactions the
// delivery owns, and takes as its own any stale eyes of the App. Outside one
// it lists what GitHub lists.
func (a *HTTPAPI) ListReactions(ctx context.Context, target address.Address, page int) ([]transport.NativeReaction, error) {
	tenant, delivery, ok := a.reactionDelivery(ctx)
	if !ok {
		return a.HTTPAPI.ListReactions(ctx, target, page)
	}
	path, err := ReactionsPath(target)
	if err != nil {
		return nil, err
	}
	subject, _ := reactionSubject(target)
	if page > 1 {
		// Everything the delivery owns is on the first page it is given.
		return nil, nil
	}
	known, err := a.owners.Subject(tenant, subject)
	if err != nil {
		return nil, err
	}
	var out []transport.NativeReaction
	var stale []appReaction
	present := map[int64]bool{}
	complete := false
	for p := 1; p <= maxReactionPages; p++ {
		var rows []appReaction
		if err := a.get(ctx, fmt.Sprintf("%s?per_page=100&page=%d", path, p), &rows); err != nil {
			return nil, err
		}
		for _, r := range rows {
			rec, recorded := known[r.ID]
			if recorded && r.Content == rec.Content {
				present[r.ID] = true
				if r.User.ID > 0 && r.User.Type == "Bot" {
					a.reactionUser.CompareAndSwap(0, r.User.ID)
				}
				if slices.Contains(rec.Owners, delivery) {
					out = append(out, r.native())
					continue
				}
				if len(rec.Owners) > 0 {
					continue
				}
			}
			if r.Content == staleStatus && r.User.Type == "Bot" && strings.EqualFold(r.User.Login, a.reactionLogin) {
				stale = append(stale, r)
			}
		}
		if len(rows) < 100 {
			complete = true
			break
		}
	}
	if complete {
		// A reaction someone removed is gone for every owner.
		var gone []int64
		for id := range known {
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
	if len(stale) > 0 {
		// Taken only when the account is surely the App's, by its id.
		if app := a.appUser(ctx); app > 0 {
			for _, r := range stale {
				if r.User.ID != app {
					continue
				}
				if err := a.owners.Own(tenant, subject, r.ID, r.Content, delivery); err != nil {
					return nil, err
				}
				out = append(out, r.native())
			}
		}
	}
	return out, nil
}

// AddReaction implements the connector's ReactionAPI. Inside a status
// reactions delivery, the reaction GitHub returns is recorded as the
// delivery's own. GitHub returns the App's reaction of that content when one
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
	return id, a.owners.Own(tenant, subject, id, content, delivery)
}

// RemoveReaction implements the connector's ReactionAPI. Inside a status
// reactions delivery it ends the delivery's ownership, and removes the
// reaction from GitHub only when no other delivery owns it. A delivery that
// takes the reaction while it is being removed gets it back, created again.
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
		return errors.Join(err, a.owners.Own(tenant, subject, id, content, delivery))
	}
	owners, err := a.owners.Drop(tenant, subject, id)
	if err != nil || len(owners) == 0 {
		return err
	}
	// Another delivery took the reaction between the release and the
	// removal. It is created again for them; GitHub gives it a new id.
	again, err := a.HTTPAPI.AddReaction(ctx, target, content)
	if err != nil {
		return err
	}
	return a.owners.Own(tenant, subject, again, content, owners...)
}
