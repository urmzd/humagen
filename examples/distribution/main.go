// Command distribution is a template: Humagen with two parts of its own. It
// is the same command tree as the humagen binary (start, serve, worker,
// config and the rest), and humagen.yaml beside it selects each part by kind.
//
// Copy this directory to start a distribution of your own
// (docs/guides/distribution.md). It is built from another module on every
// change to Humagen, so every option it calls is one your program can call.
package main

import (
	"os"

	"github.com/urmzd/humagen"

	"github.com/urmzd/humagen/examples/distribution/kinds/embedder"
	"github.com/urmzd/humagen/examples/distribution/kinds/glossary"
)

// version is set at build time: -ldflags "-X main.version=v1.2.3".
var version = "dev"

func main() {
	os.Exit(humagen.Main(humagen.Version{Version: version},
		humagen.WithKind(humagen.Embedder, embedder.Kind, embedder.New),
		humagen.WithKind(humagen.Tools, glossary.Kind, glossary.New),
	))
}
