package github

import (
	"strconv"

	"github.com/urmzd/saige/orchestration/address"
	transport "github.com/urmzd/saige/orchestration/connectors/github"
)

type API = transport.API
type ChangeRequest = transport.ChangeRequest
type Check = transport.Check
type CheckAPI = transport.CheckAPI
type CheckOutput = transport.CheckOutput
type CommitResult = transport.CommitResult
type Context = transport.Context
type ContextAPI = transport.ContextAPI
type ContextComment = transport.ContextComment
type ContextFile = transport.ContextFile
type ContextSubject = transport.ContextSubject
type Fake = transport.Fake
type FakeCheck = transport.FakeCheck
type FakeComment = transport.FakeComment
type FakeCommit = transport.FakeCommit
type FileAPI = transport.FileAPI
type FileContent = transport.FileContent
type FileEdit = transport.FileEdit
type Guide = transport.Guide
type GuideAPI = transport.GuideAPI
type LatestCommentsAPI = transport.LatestCommentsAPI
type MutationAPI = transport.MutationAPI
type NotFoundError = transport.NotFoundError
type ReactionCounts = transport.ReactionCounts
type ReadError = transport.ReadError
type Ref = transport.Ref
type ReplyAPI = transport.ReplyAPI
type RepositoryAPI = transport.RepositoryAPI
type RepositoryContext = transport.RepositoryContext
type RepositoryItem = transport.RepositoryItem
type Verifier = transport.Verifier
type WorkflowAPI = transport.WorkflowAPI
type WorkflowPage = transport.WorkflowPage
type WorkflowRun = transport.WorkflowRun

const Name = transport.Name
const HeaderEvent = transport.HeaderEvent
const HeaderDelivery = transport.HeaderDelivery
const MaxBodyChars = transport.MaxBodyChars

var NewFake = transport.NewFake

// ErrCommentsChanged reports comments deleted while they were read
// (LatestCommentsAPI). ErrReadRedirected reports a read GitHub answered from
// another location that the read does not follow. ReadWhereNamed marks a
// context for a read that follows no redirect.
var (
	ErrCommentsChanged = transport.ErrCommentsChanged
	ErrReadRedirected  = transport.ErrReadRedirected
	ReadWhereNamed     = transport.ReadWhereNamed
)

func refAddress(r Ref, kind string) address.Address {
	return address.Address{Connector: Name, Workspace: r.Owner, Path: []string{r.Repo, kind, strconv.Itoa(r.Number)}}
}
