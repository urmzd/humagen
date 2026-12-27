package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	transport "github.com/urmzd/humagen-sdk/orchestration/connectors/github"
)

// Reading why a GitHub Actions job failed.
//
// GitHub answers a job's log with a redirect to a signed link on its log
// storage. The link is followed once, with no credential, and only to a host
// GitHub serves logs from; it is never put in an error or a log.

const (
	// maxJobLog bounds what is kept of one job's log while it is read: its
	// end, for a failure is near it. jobLogTimeout bounds the rest.
	maxJobLog = 16 << 20
	// maxJobLogShown bounds what is returned.
	maxJobLogShown = 24 << 10
	// jobLogTimeout bounds both requests together.
	jobLogTimeout = 30 * time.Second
	// jobLogMark starts a line GitHub marks as an error.
	jobLogMark = "##[error]"
	// jobLogAfter is how many lines are kept after the last marked one.
	jobLogAfter = 5
)

// ErrJobLogGone is a log GitHub no longer keeps, or never had.
var ErrJobLogGone = errors.New("github: that job has no log to read")

// WorkflowJobLog is the end of one failed job's log.
type WorkflowJobLog struct {
	JobID   int64
	RunID   int64
	Name    string
	HeadSHA string
	Log     string
	// Cut says earlier lines were left out.
	Cut bool
}

// JobLogAPI reads the end of a job's log, for a job of one commit.
type JobLogAPI interface {
	JobLog(ctx context.Context, ref Ref, job int64, sha string) (WorkflowJobLog, error)
}

var _ JobLogAPI = (*HTTPAPI)(nil)

// JobLog reads the end of a job's log, up to just after its last error. The
// job must have run on sha. It needs the App's Actions permission.
func (a *HTTPAPI) JobLog(ctx context.Context, ref Ref, job int64, sha string) (WorkflowJobLog, error) {
	if !validPushRepo(ref.Owner, ref.Repo) || job <= 0 || !transport.ValidSHA(sha) {
		return WorkflowJobLog{}, fmt.Errorf("github: a job's log needs its repository, its id and its commit")
	}
	ctx, cancel := context.WithTimeout(ctx, jobLogTimeout)
	defer cancel()
	at := fmt.Sprintf("%s/repos/%s/%s/actions/jobs/%d", a.base, url.PathEscape(ref.Owner), url.PathEscape(ref.Repo), job)
	resp, err := a.jobRequest(ctx, a.http, at, a.token)
	if err != nil {
		return WorkflowJobLog{}, err
	}
	var meta transport.WorkflowJob
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&meta)
	drainBody(resp)
	if resp.StatusCode != http.StatusOK {
		return WorkflowJobLog{}, jobLogStatus(resp.StatusCode)
	}
	if err != nil || meta.ID != job {
		return WorkflowJobLog{}, fmt.Errorf("github: the job could not be read")
	}
	if !strings.EqualFold(meta.HeadSHA, sha) {
		return WorkflowJobLog{}, fmt.Errorf("github: job %d ran on another commit", job)
	}
	resp, err = a.jobRequest(ctx, a.http, at+"/logs", a.token)
	if err != nil {
		return WorkflowJobLog{}, err
	}
	if resp.StatusCode == http.StatusFound || resp.StatusCode == http.StatusTemporaryRedirect {
		link, perr := resp.Request.URL.Parse(resp.Header.Get("Location"))
		drainBody(resp)
		if perr != nil || !a.logHost(link) {
			return WorkflowJobLog{}, fmt.Errorf("github: the log's download link is not GitHub's")
		}
		// The client's own transport adds the App's token, so the link is
		// followed through the one that holds none.
		if resp, err = a.jobRequest(ctx, &http.Client{Transport: a.pushTransport()}, link.String(), ""); err != nil {
			return WorkflowJobLog{}, fmt.Errorf("github: the log could not be downloaded")
		}
	}
	defer drainBody(resp)
	if resp.StatusCode != http.StatusOK {
		return WorkflowJobLog{}, jobLogStatus(resp.StatusCode)
	}
	var end logEnd
	if _, err := io.Copy(&end, resp.Body); err != nil {
		return WorkflowJobLog{}, fmt.Errorf("github: the log could not be downloaded")
	}
	end.trim()
	text, cut := failureEnd(string(end.kept))
	return WorkflowJobLog{JobID: job, RunID: meta.RunID, Name: meta.Name, HeadSHA: strings.ToLower(meta.HeadSHA), Log: text, Cut: cut || end.cut}, nil
}

// logEnd keeps the last maxJobLog bytes written to it once it is trimmed. It
// holds about twice that at most meanwhile, so few writes move what is kept.
type logEnd struct {
	kept []byte
	cut  bool
}

func (e *logEnd) Write(p []byte) (int, error) {
	e.kept = append(e.kept, p...)
	if len(e.kept) >= 2*maxJobLog {
		e.trim()
	}
	return len(p), nil
}

func (e *logEnd) trim() {
	if over := len(e.kept) - maxJobLog; over > 0 {
		e.kept, e.cut = e.kept[:copy(e.kept, e.kept[over:])], true
	}
}

func jobLogStatus(status int) error {
	switch status {
	case http.StatusNotFound, http.StatusGone:
		return ErrJobLogGone
	case http.StatusForbidden:
		return fmt.Errorf(`github: the GitHub App needs the "Actions" repository permission to read a job's log`)
	}
	return fmt.Errorf("github: GitHub answered %d for the job's log", status)
}

// jobRequest sends one GET and follows no redirect.
func (a *HTTPAPI) jobRequest(ctx context.Context, client *http.Client, endpoint, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("github: the job could not be asked for")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		// The error names the address, which for a log is a signed link.
		return nil, fmt.Errorf("github: GitHub could not be reached")
	}
	return resp, nil
}

func drainBody(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
}

// logHost reports whether link is where GitHub serves logs from for the API
// at a.base: its log storage for github.com, and its own host for GitHub
// Enterprise Server.
func (a *HTTPAPI) logHost(link *url.URL) bool {
	base, err := url.Parse(a.base)
	if err != nil || link == nil || link.User != nil || link.Scheme != base.Scheme {
		return false
	}
	host := strings.ToLower(link.Hostname())
	if !strings.EqualFold(base.Hostname(), "api.github.com") {
		return strings.EqualFold(link.Host, base.Host)
	}
	if link.Port() != "" {
		return false
	}
	return strings.HasSuffix(host, ".actions.githubusercontent.com") ||
		strings.HasPrefix(host, "productionresultssa") && strings.HasSuffix(host, ".blob.core.windows.net")
}

// logStamp is the time GitHub writes before each line, and logColor a
// terminal color.
var (
	logStamp = regexp.MustCompile(`(?m)^\x{feff}?\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d+Z ?`)
	logColor = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
)

// failureEnd is the end of a log up to just after its last marked error, at
// most maxJobLogShown bytes in whole lines, and whether earlier lines were
// left out. With no marked error it is the log's own end.
func failureEnd(log string) (string, bool) {
	log = strings.ToValidUTF8(strings.ReplaceAll(log, "\r\n", "\n"), "")
	log = strings.TrimRight(logColor.ReplaceAllString(logStamp.ReplaceAllString(log, ""), ""), "\n")
	lines := strings.Split(log, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], jobLogMark) {
			lines = lines[:min(len(lines), i+1+jobLogAfter)]
			break
		}
	}
	from, size := len(lines), 0
	for from > 0 && size+len(lines[from-1])+1 <= maxJobLogShown {
		from--
		size += len(lines[from]) + 1
	}
	if from == len(lines) {
		// One line longer than everything that is shown.
		last := lines[len(lines)-1]
		return strings.ToValidUTF8(last[len(last)-maxJobLogShown:], ""), true
	}
	return strings.Join(lines[from:], "\n"), from > 0
}
