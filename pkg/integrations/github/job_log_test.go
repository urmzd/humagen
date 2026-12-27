package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const jobSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// jobHost answers a job, its log's redirect and the log.
func jobHost(t *testing.T, log string) (*HTTPAPI, *[]string) {
	t.Helper()
	var tokens []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/acme/site/actions/jobs/5", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"id":5,"run_id":21,"head_sha":%q,"name":"test"}`, jobSHA)
	})
	mux.HandleFunc("GET /repos/acme/site/actions/jobs/5/logs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/stored?sig=secret", http.StatusFound)
	})
	mux.HandleFunc("GET /repos/acme/site/actions/jobs/6", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"id":6,"run_id":21,"head_sha":%q,"name":"away"}`, jobSHA)
	})
	mux.HandleFunc("GET /repos/acme/site/actions/jobs/6/logs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://logs.example.com/stored?sig=secret", http.StatusFound)
	})
	mux.HandleFunc("GET /stored", func(w http.ResponseWriter, r *http.Request) {
		tokens = append(tokens, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(log))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &HTTPAPI{base: srv.URL, token: "token-gh", http: srv.Client()}, &tokens
}

// The log is read through its signed link, with no credential, and shown up
// to just after its last error, without times or colors.
func TestAFailedJobsLogEndsAtItsError(t *testing.T) {
	stamp := "2026-12-25T10:00:00.1234567Z "
	api, tokens := jobHost(t, stamp+"ok one\r\n"+stamp+"\x1b[31mFAIL TestCache\x1b[0m\n"+stamp+"##[error]Process completed with exit code 1.\n"+strings.Repeat(stamp+"cleanup\n", 40))
	got, err := api.JobLog(context.Background(), Ref{Owner: "acme", Repo: "site", Number: 7}, 5, jobSHA)
	if err != nil {
		t.Fatal(err)
	}
	want := "ok one\nFAIL TestCache\n##[error]Process completed with exit code 1.\n" + strings.TrimSuffix(strings.Repeat("cleanup\n", jobLogAfter), "\n")
	if got.Log != want || got.Cut || got.RunID != 21 || got.Name != "test" {
		t.Fatalf("log = %+v", got)
	}
	if len(*tokens) != 1 || (*tokens)[0] != "" {
		t.Fatalf("the signed link was sent %q", *tokens)
	}
}

// A log longer than what is kept of one still shows the failure at its end.
func TestALogOverTheBoundShowsItsFailure(t *testing.T) {
	line := strings.Repeat("x", 99) + "\n"
	for name, size := range map[string]int{"just over": maxJobLog + len(line), "many times over": 5 * maxJobLog} {
		api, _ := jobHost(t, "the start\n"+strings.Repeat(line, size/len(line))+"--- FAIL: TestCache\n##[error]Process completed with exit code 1.\n")
		got, err := api.JobLog(context.Background(), Ref{Owner: "acme", Repo: "site", Number: 7}, 5, jobSHA)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.HasSuffix(got.Log, "\n--- FAIL: TestCache\n##[error]Process completed with exit code 1.") || !got.Cut || len(got.Log) > maxJobLogShown {
			t.Errorf("%s: cut=%v, %d bytes, ending %q", name, got.Cut, len(got.Log), got.Log[max(0, len(got.Log)-80):])
		}
	}
}

// A job of another commit, a log elsewhere than GitHub's storage and a job
// that is gone are refused, and no error holds a signed link.
func TestAJobsLogIsReadOnlyFromGitHubForItsCommit(t *testing.T) {
	api, tokens := jobHost(t, "x")
	ref := Ref{Owner: "acme", Repo: "site", Number: 7}
	if _, err := api.JobLog(context.Background(), ref, 5, strings.Repeat("b", 40)); err == nil || !strings.Contains(err.Error(), "another commit") {
		t.Fatalf("another commit's job: %v", err)
	}
	if _, err := api.JobLog(context.Background(), ref, 6, jobSHA); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("a log on another host: %v", err)
	}
	if _, err := api.JobLog(context.Background(), ref, 9, jobSHA); !errors.Is(err, ErrJobLogGone) {
		t.Fatalf("a missing job: %v", err)
	}
	if len(*tokens) != 0 {
		t.Fatal("a refused log was downloaded")
	}
}

func TestLogsComeFromGitHubsStorage(t *testing.T) {
	cloud, server := &HTTPAPI{base: "https://api.github.com"}, &HTTPAPI{base: "https://git.acme.test/api/v3"}
	for link, want := range map[string]bool{
		"https://productionresultssa3.blob.core.windows.net/x?sig=1":    true,
		"https://results-receiver.actions.githubusercontent.com/x":      true,
		"http://productionresultssa3.blob.core.windows.net/x":           false,
		"https://mallory.blob.core.windows.net/x":                       false,
		"https://productionresultssa3.blob.core.windows.net.evil.dev/x": false,
		"https://u:p@productionresultssa3.blob.core.windows.net/x":      false,
		"https://productionresultssa3.blob.core.windows.net:8443/x":     false,
		"https://169.254.169.254/x":                                     false,
	} {
		u, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		if got := cloud.logHost(u); got != want {
			t.Errorf("%s: %v", link, got)
		}
		if server.logHost(u) {
			t.Errorf("GitHub Enterprise Server took %s", link)
		}
	}
	if own, _ := url.Parse("https://git.acme.test/_logs/x"); !server.logHost(own) {
		t.Error("GitHub Enterprise Server refused its own host")
	}
}

func TestALongLogKeepsItsEnd(t *testing.T) {
	text, cut := failureEnd(strings.Repeat("line of output\n", 5000) + "the end\n")
	if !cut || len(text) > maxJobLogShown || !strings.HasSuffix(text, "\nthe end") || !strings.HasPrefix(text, "line of output\n") {
		t.Fatalf("cut=%v, %d bytes", cut, len(text))
	}
	if text, cut = failureEnd(strings.Repeat("x", 2*maxJobLogShown)); !cut || len(text) != maxJobLogShown {
		t.Fatalf("one long line: cut=%v, %d bytes", cut, len(text))
	}
	if text, cut = failureEnd(""); cut || text != "" {
		t.Fatalf("an empty log = %q, %v", text, cut)
	}
}
