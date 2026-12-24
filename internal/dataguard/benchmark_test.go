package dataguard

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/egressscope"
)

// BenchmarkGuardRoundTrip includes the real client and a loopback mTLS guard.
// The provider is an in-memory sink. No provider URL is ever dialed.
func BenchmarkGuardRoundTrip(b *testing.B) {
	python := os.Getenv("HUMAGEN_TEST_GUARD_PYTHON")
	mode := os.Getenv("HUMAGEN_BENCH_GUARD_MODE")
	if mode == "" {
		b.Skip("select pinned or pattern_fixture explicitly")
	}
	if !filepath.IsAbs(python) {
		b.Fatal("set HUMAGEN_TEST_GUARD_PYTHON to an absolute Python path")
	}
	sentences := 1
	if value := os.Getenv("HUMAGEN_BENCH_SENTENCES"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > 256 {
			b.Fatal("expected 0 to 256 sentences")
		}
		sentences = n
	}
	if mode != "pattern_fixture" && mode != "pinned" {
		b.Fatal("unknown detector mode")
	}
	if mode == "pinned" {
		dir := os.Getenv("HUMAGEN_TEST_GUARD_MODEL")
		if !filepath.IsAbs(dir) || strings.HasPrefix(dir, "//") {
			b.Fatal("set HUMAGEN_TEST_GUARD_MODEL to an absolute local directory")
		}
		for _, name := range []string{"model_q4.onnx", "model_q4.onnx_data", "tokenizer.json"} {
			info, err := os.Stat(filepath.Join(dir, name))
			if err != nil || !info.Mode().IsRegular() {
				b.Fatalf("missing or unreadable local artifact: %s", name)
			}
		}
	}
	root := b.TempDir()
	const launcher = `
from pathlib import Path
import os, sys
from bench_guard import application
from test_server import serve
root = Path(sys.argv[1])
serve(root, application(root, sys.argv[2] == "pinned"), Path(os.devnull))
`
	cmd := exec.CommandContext(b.Context(), python, "-B", "-c", launcher, root, mode)
	cmd.Dir = "../../deploy/data-guard"
	cmd.Env = append(cmd.Environ(), "HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1", "HF_HUB_DISABLE_TELEMETRY=1")
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		b.Fatal("could not launch local guard")
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	var origin string
	if _, err := fmt.Fscanln(pipe, &origin); err != nil || !strings.HasPrefix(origin, "https://127.0.0.1:") {
		b.Fatal("local guard startup failed; check local Python dependencies, OpenSSL, model hashes and recall gate")
	}
	guard, err := NewClient(origin, root)
	if err != nil {
		b.Fatal("local mTLS client setup failed")
	}
	defer guard.client.CloseIdleConnections()
	for _, tc := range []struct {
		name, project, text string
		deny, rewrite       bool
	}{
		{"secrets_clean", "secrets", "Read the forecast.", false, false},
		{"secrets_policy", "secrets", "Read the cirrus layer.", true, false},
		{"model_clean", "model", "Read the forecast.", false, false},
		{"model_policy", "model", "Read the cirrus layer.", true, false},
		{"model_rewrite", "model", "Remove the number 000-00-0000 please.", false, true},
	} {
		b.Run(fmt.Sprintf("%s/sentences_%d/%s", mode, sentences, tc.name), func(b *testing.B) {
			const dest = "https://example.invalid/v1/responses"
			body := `{"store": false, "input": "` + strings.Repeat("Clouds form as air cools. ", sentences) + tc.text + `"}`
			var sent string
			provider := exchangeTransport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					return nil, err
				}
				sent = string(raw)
				return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
			})
			client := guard.ChatHTTPClientOver(provider, func(context.Context) egressscope.Scope {
				return egressscope.Scope{Tenant: "bench", Project: tc.project}
			}, nil)
			attempt := func() time.Duration {
				sent = ""
				start := time.Now()
				resp, err := client.Post(dest, "application/json", strings.NewReader(body))
				elapsed := time.Since(start)
				if resp != nil {
					resp.Body.Close()
				}
				if tc.deny {
					var refusal *Refusal
					if !errors.As(err, &refusal) || refusal.Reason != ReasonPolicy || sent != "" {
						b.Fatal("expected refusal without dispatch")
					}
				} else if err != nil || resp == nil || resp.StatusCode != http.StatusOK {
					b.Fatal("expected approved dispatch")
				} else if tc.rewrite {
					if !strings.Contains(sent, "…") || strings.Contains(sent, "000-00-0000") {
						b.Fatal("expected verified rewrite")
					}
				} else if sent != body {
					b.Fatal("unexpected change to clean document")
				}
				return elapsed
			}
			attempt() // Warm the handler and check the decision before sampling.
			var samples []time.Duration
			for b.Loop() {
				samples = append(samples, attempt())
			}
			slices.Sort(samples)
			for _, p := range []int{50, 95} {
				b.ReportMetric(float64(samples[(len(samples)*p-1)/100])/float64(time.Millisecond), fmt.Sprintf("p%d-ms", p))
			}
		})
	}
}
