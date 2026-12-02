//go:build !race

package humagen

// raceBuild reports whether this test binary was built with the race
// detector, so a go command the tests run reads the same build from the cache.
const raceBuild = false
