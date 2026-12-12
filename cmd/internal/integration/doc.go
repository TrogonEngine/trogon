// Package integration holds tests that run plugins together. Plugins never
// import each other, not even in tests, so a test that needs two of them
// (the agent API over the world plugin's store, say) lives here, at the
// composition root's side of the dependency rules.
package integration
