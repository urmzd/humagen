package app

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/term"

	"github.com/urmzd/humagen/internal/console"
	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/spec"
)

// envWebDir names a built console, overriding the search.
const envWebDir = "HUMAGEN_WEB_DIR"

// start runs the platform with nothing configured: dev sign-in, memory
// stores, disk files, the platform's own agents and the console. It reads
// humagen.yaml from ~/.config/humagen (specPath) when there is one, and with none
// it runs on the defaults and asks nothing: the questions are humagenctl
// setup's, or -setup's. Every first run, the questions asked or not, is
// seeded the same (seedWorkspace), and every model key the environment holds
// is taken as a reference (envModels). Once it listens it says where, and a
// first run at a person's own desktop opens the console there (welcome).
// Every serve flag works here too and wins over the file. These are a
// laptop's defaults; serve keeps a server's.
func start(o Options, args []string, in io.Reader, out io.Writer) error {
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	ask := fs.Bool("setup", false, "ask the first-run questions again before starting")
	yes := fs.Bool("yes", false, "run unattended: open no browser. start asks nothing without -setup")
	open := fs.Bool("open", false, "open the console in your browser once it runs. Left out, only a first run on a terminal at a desktop does; -open=false never does")
	// start's own flags come first; everything else is serve's.
	var rest []string
	for i, a := range args {
		name := strings.TrimLeft(strings.SplitN(a, "=", 2)[0], "-")
		if name != "setup" && name != "yes" && name != "open" {
			rest = args[i:]
			break
		}
		if err := fs.Parse([]string{a}); err != nil {
			return err
		}
	}
	if i := indexOf(rest, "--"); i >= 0 {
		rest = append(rest[:i:i], rest[i+1:]...)
	}
	// A first run is seeded: no spec yet, the questions asked now or not. A
	// spec written down before, or named with -f, is a later run.
	// On the developer's own machine runc is the runtime Docker has, and
	// sandbox refuses it unless told it is for development; a server
	// defaults to runsc and refuses runc.
	d := serveDefaults{auth: "dev", seed: true, web: webDir(os.Getenv), notes: out, sandboxRuntime: "runc", sandboxInsecure: true, envModels: true, hostSandbox: true}
	first := false
	if len(scanFiles(rest)) > 0 {
		d.seed = false
	} else {
		// The default spec is looked for only when -f names none.
		path, err := specPath()
		if err != nil {
			return err
		}
		exists := !specMissing(path)
		// The questions are asked, and humagen.yaml written, only once serve
		// knows its command line parses: -h, or a flag it does not know,
		// asks and writes nothing.
		setup := *ask
		first = !exists
		if exists || setup {
			d.files, d.seed = []string{path}, !exists
			d.prepare = func() error {
				if setup {
					if err := runSetup(bufio.NewReader(in), out, path); err != nil {
						return err
					}
				}
				fmt.Fprintf(out, "humagen: reading %s\n", path)
				return nil
			}
		}
	}
	d.welcome = &welcome{out: out, first: first}
	if *open || (first && !*yes && !given(fs, "open") && onDesktop(os.Getenv, in, out)) {
		d.welcome.browse = startBrowser
	}
	return serve(o, rest, d)
}

// startBrowser is how start opens the console. A test may replace it.
var startBrowser = openBrowser

// webDir finds a built console in HUMAGEN_WEB_DIR, a checkout or beside the
// binary, or extracts the console carried by a release binary to the cache.
func webDir(getenv func(string) string) string {
	if d := strings.TrimSpace(getenv(envWebDir)); d != "" {
		return d
	}
	for _, r := range searchRoots() {
		for _, c := range []string{
			filepath.Join(r, "apps", "console", "dist"),
			filepath.Join(r, "apps", "web", "dist"),
			filepath.Join(r, "console"),
			filepath.Join(r, "web"),
		} {
			if st, err := os.Stat(filepath.Join(c, "index.html")); err == nil && !st.IsDir() {
				return c
			}
		}
	}
	return embeddedWebDir()
}

// embeddedWebDir is the console this binary carries, written out, or "" when
// it carries none or it cannot be written.
func embeddedWebDir() string {
	d, err := console.Dir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "humagen: cannot write the built-in console: %v\n", err)
		return ""
	}
	return d
}

// searchRoots are where a checkout or an install keeps humagen's other parts.
func searchRoots() []string {
	var roots []string
	if wd, err := os.Getwd(); err == nil {
		roots = append(roots, wd)
	}
	if exe, err := os.Executable(); err == nil {
		roots = append(roots, filepath.Dir(exe), filepath.Join(filepath.Dir(exe), "share", "humagen"))
	}
	return roots
}

func indexOf(args []string, s string) int {
	for i, a := range args {
		if a == s {
			return i
		}
	}
	return -1
}

// interactive reports whether in is a terminal a person can answer on. A
// character device is not enough: /dev/null is one.
func interactive(in io.Reader) bool {
	f, ok := in.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// probe parses args as fs would, without setting any of fs's flags, and
// returns what parsing would: flag.ErrHelp for -h, an error for a flag fs
// does not define or one missing its value. A value fs would refuse is left
// to fs.
func probe(fs *flag.FlagSet, args []string) error {
	dry := flag.NewFlagSet(fs.Name(), flag.ContinueOnError)
	dry.SetOutput(io.Discard)
	fs.VisitAll(func(f *flag.Flag) {
		b, ok := f.Value.(interface{ IsBoolFlag() bool })
		dry.Var(ignored{isBool: ok && b.IsBoolFlag()}, f.Name, "")
	})
	return dry.Parse(args)
}

// ignored is a flag's value that keeps nothing, for probe.
type ignored struct{ isBool bool }

func (ignored) String() string     { return "" }
func (ignored) Set(string) error   { return nil }
func (v ignored) IsBoolFlag() bool { return v.isBool }

// given reports whether a parse set the flag name, to anything.
func given(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

// modelKeysSet are the model key variables (platform.ModelKeyEnv) that
// getenv holds a value for, in the order start takes them.
func modelKeysSet(getenv func(string) string) []string {
	var out []string
	for _, name := range platform.ModelKeyEnv {
		if strings.TrimSpace(getenv(name)) != "" {
			out = append(out, name)
		}
	}
	return out
}

// envModel is the model provider start declares for a model key variable:
// named for its kind, as the platform's agents' chain names providers
// (platform.BuiltinChain), with its key read from the variable when used.
func envModel(variable string) spec.Model {
	kind := map[string]string{"ANTHROPIC_API_KEY": "anthropic", "OPENAI_API_KEY": "openai", "GOOGLE_API_KEY": "google"}[variable]
	return spec.Model{
		Slot:        spec.Slot{Kind: kind, Block: spec.MustJSON(spec.ModelBlock{Key: &spec.Ref{Ref: "env:" + variable}})},
		ModelShared: spec.ModelShared{Name: kind},
	}
}

// declaresModels reports whether any Platform document declares a model.
func declaresModels(cfg spec.Config) bool {
	for _, p := range cfg.Platforms {
		if len(p.Spec.Models) > 0 {
			return true
		}
	}
	return false
}

// withModels is cfg with ms declared in tenant's workspace, in a Platform
// document of its own: what the models are built from, never written down.
func withModels(cfg spec.Config, tenant string, ms []spec.Model) spec.Config {
	if len(ms) == 0 {
		return cfg
	}
	out := cfg
	out.Platforms = append(slices.Clone(cfg.Platforms), spec.Platform{Metadata: spec.Metadata{Name: tenant}})
	out.Platforms[len(out.Platforms)-1].Spec.Models = slices.Clone(ms)
	return out
}
