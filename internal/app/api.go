package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/credref"
)

const apiUsage = `usage: humagenctl api [METHOD] PATH [--data JSON|@FILE|@-] [flags]

Sends one request to a running server's API and prints the answer as it came.
PATH starts with /api/. METHOD is GET, or POST with --data.

  humagenctl api /api/v1/me
  humagenctl api PUT /api/v1/me/context --data @context.json`

type apiOptions struct {
	method, path, server, token string
	explicitToken               bool
	body                        []byte
}

func parseAPI(args []string, in io.Reader, out io.Writer) (apiOptions, error) {
	var c apiOptions
	fs := flag.NewFlagSet("api", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	address := fs.String("server", or(os.Getenv("HUMAGEN_URL"), "http://localhost:8080"), "Humagen API URL (HUMAGEN_URL)")
	fs.StringVar(&c.token, "token", defaultToken, tokenUsage)
	data := fs.String("data", "", "the request's JSON body, @FILE to read it from a file, or @- from standard input")
	fs.Usage = func() {
		fs.SetOutput(out)
		fmt.Fprintln(out, apiUsage)
		fs.PrintDefaults()
	}
	// Flags are read on either side of the method and path.
	var words []string
	for rest := args; ; {
		if err := fs.Parse(rest); err != nil {
			return c, err
		}
		if fs.NArg() == 0 {
			break
		}
		words = append(words, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	hasData := false
	fs.Visit(func(f *flag.Flag) {
		c.explicitToken = c.explicitToken || f.Name == "token"
		hasData = hasData || f.Name == "data"
	})
	c.method = http.MethodGet
	if hasData {
		c.method = http.MethodPost
	}
	switch len(words) {
	case 1:
		c.path = words[0]
	case 2:
		c.method, c.path = strings.ToUpper(words[0]), words[1]
	default:
		return c, errors.New("humagenctl api needs a path, such as /api/v1/me")
	}
	if !slices.Contains([]string{"GET", "POST", "PUT", "PATCH", "DELETE"}, c.method) {
		return c, errors.New("the method is GET, POST, PUT, PATCH or DELETE")
	}
	if !strings.HasPrefix(c.path, "/api/") {
		return c, errors.New("the path starts with /api/, such as /api/v1/me; the server goes in --server or HUMAGEN_URL")
	}
	if c.token != "" {
		if _, err := credref.Parse(c.token); err != nil {
			return c, errors.New("--token must be a credential reference; use env:NAME, keychain:SERVICE/ACCOUNT or op://VAULT/ITEM/FIELD")
		}
	}
	var err error
	if c.server, err = apiServer(*address); err != nil {
		return c, err
	}
	if hasData {
		c.body = []byte(*data)
		if name, file := strings.CutPrefix(*data, "@"); file && name == "-" {
			c.body, err = io.ReadAll(in)
		} else if file {
			c.body, err = os.ReadFile(name)
		}
		if err != nil {
			return c, fmt.Errorf("--data: %w", err)
		}
		if !json.Valid(c.body) {
			return c, errors.New("--data is not JSON")
		}
	}
	return c, nil
}

// apiCmd sends one request as the person or token the other commands would.
// The answer is copied as it arrives, so an event stream is read as it is sent.
func apiCmd(args []string, in io.Reader, out io.Writer) error {
	c, err := parseAPI(args, in, out)
	if err != nil {
		return err
	}
	ctx := context.Background()
	reading, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	token, err := apiToken(reading, c.server, c.token, c.explicitToken)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, c.method, c.server+c.path, bytes.NewReader(c.body))
	if err != nil {
		return err
	}
	if c.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{CheckRedirect: noRedirect}).Do(req)
	if err != nil {
		return fmt.Errorf("%w; is the server running? Set its address with --server URL or HUMAGEN_URL", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return &apiError{method: c.method, path: req.URL.Path, status: resp.StatusCode, body: string(raw)}
	}
	_, err = io.Copy(out, resp.Body)
	return err
}
