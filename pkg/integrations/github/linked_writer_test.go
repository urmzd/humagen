package github

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLinkedWriterVerifiesTheIDOnThePermissionResponse(t *testing.T) {
	for _, tc := range []struct {
		name       string
		permission string
		want       bool
	}{
		{"current login", `{"permission":"write","user":{"id":42}}`, true},
		{"reassigned login", `{"permission":"admin","user":{"id":99}}`, false},
		{"read only", `{"permission":"read","user":{"id":42}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var paths []string
			client := &http.Client{Transport: appRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				paths = append(paths, r.URL.Path)
				switch r.URL.Path {
				case "/user/42":
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"login":"renamed","id":42}`))}, nil
				case "/repos/acme/repo/collaborators/renamed/permission":
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.permission))}, nil
				default:
					t.Fatalf("unexpected request to %s", r.URL.Path)
					return nil, nil
				}
			})}
			got, err := NewHTTPAPI("test-installation-token", client).CanWriteAs(t.Context(), Ref{Owner: "acme", Repo: "repo", Number: 1}, 42)
			if got != tc.want || err != nil || len(paths) != 2 {
				t.Fatalf("got %v, %v via %v; want %v", got, err, paths, tc.want)
			}
		})
	}
}
