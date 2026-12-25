package httpapi

import (
	"context"
	"crypto/hmac"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/notifications"
	"github.com/urmzd/humagen/pkg/people"
)

// Invites. An admin names an address and a role (people:write), and whoever
// opens the link signs in as anyone does and then asks to join.
//
//   - The link's token is in the address's fragment, which a browser sends to
//     no server and in no referrer. The console posts it. Opening the link
//     changes nothing, so a scanner that opens it joins nobody.
//   - The token is not enough to join. The sign-in must carry the invited
//     address, verified by the provider, or the person types a code sent
//     there, under the limits of a sign-in code (signin_email.go).
//   - An invite that was used, cancelled, replaced, never made, or made in
//     another workspace is the same 404.

// joinPath is the console's page for an invite's link.
const joinPath = "/join"

// How someone shows that an invite's address is theirs.
const (
	proofSignIn = "sign_in"
	proofCode   = "code"
	proofNone   = "none"
)

// MailInvites sends invites, and the codes that prove their addresses,
// through sender. Without one an admin is given each link to pass on. Call it
// before the server serves.
func (a *Authn) MailInvites(sender notifications.EmailSender) { a.invites = sender }

func (s *Server) inviteRoutes(mux *routes) {
	mux.HandleFunc("GET /api/v1/invites", s.authed(auth.PeopleWrite, s.listInvites))
	mux.HandleFunc("POST /api/v1/invites", s.authed(auth.PeopleWrite, s.createInvite))
	mux.HandleFunc("POST /api/v1/invites/check", s.authed(auth.PeopleWrite, s.checkInvite))
	mux.HandleFunc("POST /api/v1/invites/{invite}/resend", s.authed(auth.PeopleWrite, s.resendInvite))
	mux.HandleFunc("DELETE /api/v1/invites/{invite}", s.authed(auth.PeopleWrite, s.cancelInvite))
	// Any signed-in caller may ask about the invite whose link they hold, for
	// themselves alone: whoever is invited holds no role yet.
	mux.HandleFunc("POST /api/v1/me/invite", s.authed("", s.showInvite))
	mux.HandleFunc("POST /api/v1/me/invite/code", s.authed("", s.sendInviteCode))
	mux.HandleFunc("POST /api/v1/me/invite/join", s.authed("", s.joinByInvite))
}

// inviteView is an open invite as an admin sees it.
type inviteView struct {
	ID      string    `json:"id"`
	Address string    `json:"address"`
	Role    string    `json:"role"`
	At      time.Time `json:"invited_at"`
	Expires time.Time `json:"expires_at"`
}

func viewInvite(i people.Invite) inviteView {
	return inviteView{ID: i.ID, Address: i.Address, Role: string(i.Role), At: i.At, Expires: i.Expires}
}

// sentInvite is an invite just made or sent again.
type sentInvite struct {
	Invite  inviteView `json:"invite"`
	Emailed bool       `json:"emailed"`
	// Link is for the admin to pass on, when it was not emailed. It is shown
	// this once.
	Link string `json:"link,omitempty"`
}

// ownInvite is an invite as whoever opened its link sees it.
type ownInvite struct {
	Role string `json:"role"`
	// Address is the invited one with most of its name left out: whoever
	// holds the link may not be who it was for.
	Address string    `json:"address"`
	Proof   string    `json:"proof"`
	Expires time.Time `json:"expires_at"`
}

func (s *Server) listInvites(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	list, err := s.P.Invites(r.Context(), who)
	if err != nil {
		s.problem(w, err)
		return
	}
	out := make([]inviteView, len(list))
	for i, inv := range list {
		out[i] = viewInvite(inv)
	}
	ok(w, http.StatusOK, map[string]any{"invites": out, "emails": s.Authn.invites != nil})
}

func (s *Server) createInvite(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	var in struct {
		Address string    `json:"address"`
		Role    auth.Role `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	address, isOne := auth.Mailbox(in.Address)
	if !isOne {
		fail(w, http.StatusBadRequest, "That is not an email address.")
		return
	}
	i, token, err := s.P.Invite(r.Context(), who, address, in.Role, "POST /api/v1/invites")
	s.inviteSent(w, r, http.StatusCreated, i, token, err)
}

func (s *Server) resendInvite(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	i, token, err := s.P.ResendInvite(r.Context(), who, r.PathValue("invite"), "POST /api/v1/invites/{invite}/resend")
	s.inviteSent(w, r, http.StatusOK, i, token, err)
}

func (s *Server) inviteSent(w http.ResponseWriter, r *http.Request, status int, i people.Invite, token string, err error) {
	if err != nil {
		s.problem(w, err)
		return
	}
	out := sentInvite{Invite: viewInvite(i)}
	link := s.Authn.origin() + joinPath + "#" + token
	if out.Emailed = s.Authn.mailInvite(context.WithoutCancel(r.Context()), i, link); !out.Emailed {
		out.Link = link
	}
	ok(w, status, out)
}

func (s *Server) cancelInvite(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	if err := s.P.CancelInvite(r.Context(), who, r.PathValue("invite"), "DELETE /api/v1/invites/{invite}"); err != nil {
		s.problem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// checkInvite says whether this server's own sign-in settings keep an address
// out, as far as the address alone tells. It asks nobody whether anyone has
// it, and says nothing of who has signed in.
func (s *Server) checkInvite(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	var in struct {
		Address string `json:"address"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := s.P.MayInvite(who); err != nil {
		s.problem(w, err)
		return
	}
	address, isOne := auth.Mailbox(in.Address)
	if !isOne {
		fail(w, http.StatusBadRequest, "That is not an email address.")
		return
	}
	out := map[string]any{"blocked": false}
	if only := s.Authn.onlyDomain(); only != "" && !strings.HasSuffix(address, "@"+only) {
		out["blocked"], out["domain"] = true, only
	}
	ok(w, http.StatusOK, out)
}

// onlyDomain is the one domain whose accounts this server signs in, or "" when
// the identity provider decides, which the server cannot ask.
func (a *Authn) onlyDomain() string {
	if a.proxy == nil {
		return ""
	}
	return strings.ToLower(a.proxy.domain)
}

// origin is where browsers reach this server.
func (a *Authn) origin() string {
	switch {
	case a.proxy != nil:
		return "https://" + a.proxy.host
	case a.OAuth != nil:
		return strings.TrimSuffix(a.OAuth.RedirectURL, "/auth/callback")
	}
	return ""
}

// invited reads the invite a posted token names for its caller, who is a
// person at their own sign-in: a call an agent makes as them is not. address
// is the one that sign-in proves.
func (s *Server) invited(w http.ResponseWriter, r *http.Request, who auth.Principal, token string) (i people.Invite, address string, found bool) {
	_, dispatched := r.Context().Value(dispatchedKey{}).(auth.Principal)
	if dispatched || s.Authn.primary == nil {
		s.problem(w, people.ErrInviteOver)
		return i, "", false
	}
	i, err := s.P.InviteFor(r.Context(), who, token)
	if err != nil {
		s.problem(w, err)
		return i, "", false
	}
	id, err := s.Authn.verified(r)
	if err != nil {
		s.problem(w, err)
		return i, "", false
	}
	return i, id.address, true
}

func (s *Server) showInvite(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	var in struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &in) {
		return
	}
	i, address, found := s.invited(w, r, who, in.Token)
	if !found {
		return
	}
	proof := proofNone
	switch {
	case address == i.Address:
		proof = proofSignIn
	case s.Authn.invites != nil:
		proof = proofCode
	}
	ok(w, http.StatusOK, ownInvite{Role: string(i.Role), Address: masked(i.Address), Proof: proof, Expires: i.Expires})
}

// masked is an address with its name cut to one letter.
func masked(address string) string {
	name, domain, _ := strings.Cut(address, "@")
	return name[:min(1, len(name))] + "***@" + domain
}

// sendInviteCode mails a code to the invited address, for a person whose
// sign-in does not carry it.
func (s *Server) sendInviteCode(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	var in struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &in) {
		return
	}
	i, _, found := s.invited(w, r, who, in.Token)
	if !found {
		return
	}
	unsent := func() {
		failCode(w, http.StatusServiceUnavailable, "invite_code_unsent", "The code could not be sent. An admin can give you a role.")
	}
	a := s.Authn
	if a.invites == nil {
		unsent()
		return
	}
	now := a.clock()
	may, err := a.signIns().mayMail(i.Address, now)
	if err != nil {
		s.Log.Error("httpapi: codes sent could not be counted", "error", err)
		unsent()
		return
	}
	a.signIns().maybeSweep(now)
	if !may {
		failCode(w, http.StatusTooManyRequests, "sign_in_code_limit", "Too many codes were asked for. Try again in an hour.")
		return
	}
	code := newEmailCode()
	held := people.InviteCode{Digest: inviteDigest(in.Token, who, i, code), Expires: now.Add(loginTTL)}
	ctx := context.WithoutCancel(r.Context())
	var refused error
	err = s.P.HoldInviteCode(ctx, who, i, in.Token, held, "POST /api/v1/me/invite/code", func() error {
		refused = a.send(ctx, a.invites, a.inviteCodeMail(i, code), now)
		return refused
	})
	switch {
	case refused != nil:
		s.Log.Error("httpapi: an invite's code could not be mailed", "invite", i.ID, "error", refused)
		unsent()
	case err != nil:
		s.problem(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// inviteDigest is what the store keeps of a code. Its key is the link's token,
// which the store does not have, and it is good for one person.
func inviteDigest(token string, who auth.Principal, i people.Invite, code string) string {
	return codeDigest(token, who.Subject+"\n"+i.Address, code)
}

func (s *Server) joinByInvite(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	var in struct {
		Token string `json:"token"`
		Code  string `json:"code"`
	}
	if !decode(w, r, &in) {
		return
	}
	i, address, found := s.invited(w, r, who, in.Token)
	if !found {
		return
	}
	if address != i.Address && in.Code != "" {
		// The try is on record before the code is compared, so tries made at
		// once are not one try.
		digest, err := s.P.People.TryCode(r.Context(), who.Tenant, in.Token, who.Subject, emailTries, s.Authn.clock())
		if err != nil {
			s.problem(w, err)
			return
		}
		if digest == "" {
			s.Log.Warn("httpapi: an invite's code was typed too late or too often", "invite", i.ID, "subject", who.Subject)
			failCode(w, http.StatusForbidden, "sign_in_code_wrong", "That code no longer works. Send another.")
			return
		}
		if !hmac.Equal([]byte(inviteDigest(in.Token, who, i, digits(in.Code))), []byte(digest)) {
			failCode(w, http.StatusForbidden, "sign_in_code_wrong", "That is not the code.")
			return
		}
		address = i.Address
	}
	if err := s.P.JoinByInvite(r.Context(), who, i, in.Token, address, "POST /api/v1/me/invite/join"); err != nil {
		s.problem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// mailInvite sends an invite's link to its address, and reports whether the
// relay took it. Mail that may not be sent, or fails, leaves the link to the
// admin.
func (a *Authn) mailInvite(ctx context.Context, i people.Invite, link string) bool {
	if a.invites == nil {
		return false
	}
	now := a.clock()
	may, err := a.signIns().mayMail(i.Address, now)
	a.signIns().maybeSweep(now)
	if err == nil && !may {
		err = errors.New("as many messages were sent as are in an hour")
	}
	if err == nil {
		err = a.send(ctx, a.invites, a.inviteMail(i, link), now)
	}
	if err != nil {
		a.logger().Error("httpapi: an invite could not be mailed", "invite", i.ID, "error", err)
	}
	return err == nil
}

func (a *Authn) host() string {
	u, err := url.Parse(a.origin())
	if err != nil {
		return ""
	}
	return u.Host
}

func (a *Authn) inviteMail(i people.Invite, link string) notifications.EmailMessage {
	return notifications.EmailMessage{
		ID: "invite-" + token(), To: i.Address, Subject: "Join " + a.host(),
		Body: fmt.Sprintf(`You are invited to join %s with the %s role.

Open this link, sign in, and press Join. It works once, until %s.

%s

If you did not expect this, ignore this message.
`, a.host(), i.Role, i.Expires.UTC().Format("2 January 2006, 15:04 UTC"), link),
	}
}

func (a *Authn) inviteCodeMail(i people.Invite, code string) notifications.EmailMessage {
	return notifications.EmailMessage{
		ID: "invite-" + token(), To: i.Address, Subject: "Your code for " + a.host(),
		Body: fmt.Sprintf(`%s %s

Enter this code to join %s. It works once, for %d minutes, and only for the person who asked for it.

Give it to nobody: whoever asks you for it wants to join with your invite. If you did not ask for it, ignore this message.
`, code[:emailCodeDigits/2], code[emailCodeDigits/2:], a.host(), int(loginTTL.Minutes())),
	}
}
