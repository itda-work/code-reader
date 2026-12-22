//go:build dev

package webpolicy

// Policy under `wails dev` (the dev build tag, which `wails build` does not
// set) also allows what vite's live reload needs, all on this machine: its
// socket, asked at the page's own host and then at vite's port, and the
// blob: worker that waits for a stopped vite to come back.
const Policy = base + "script-src 'self'; " +
	"connect-src 'self' ws://wails.localhost:* ws://localhost:* ws://127.0.0.1:*; worker-src 'self' blob:"
