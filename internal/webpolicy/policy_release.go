//go:build !dev

package webpolicy

// Policy is the policy of the built app (every build without the dev tag).
const Policy = base + "script-src 'self'; connect-src 'self'"
