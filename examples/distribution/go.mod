module github.com/urmzd/humagen/examples/distribution

go 1.27.4

require github.com/urmzd/humagen v0.0.0

// Inside the Humagen repository the template builds against the checkout it
// is in. A copy of this directory drops this line and requires a release:
// docs/guides/distribution.md.
replace github.com/urmzd/humagen => ../..
