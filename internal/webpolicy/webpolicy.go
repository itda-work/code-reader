// Package webpolicy holds the content security policy of the screen: what the
// web view may run and load. It is the only place the policy is written; the
// app and the test harness put it on every answer with the same Middleware.
// It is a constant, so nothing in an opened repository can change it.
package webpolicy

import "net/http"

// Header is the response header the policy travels in.
const Header = "Content-Security-Policy"

// base is the policy of the built app. Whatever is not named is refused
// (default-src 'none'); each allowance has its reason:
//
//	script-src 'self'            the app's own files, and Wails' two scripts
//	                             (/wails/ipc.js, /wails/runtime.js). No inline
//	                             script, no event attribute, no eval.
//	style-src-elem               CodeMirror puts its theme in a <style> element;
//	  'unsafe-inline'            without this the code surface falls apart.
//	                             Styles cannot run scripts, and what they load
//	                             falls under the lines below. style="…" in
//	                             markup stays refused (style-src 'self');
//	                             element.style from a script needs no allowance.
//	font-src 'self'              the code font, served at /__font/code.
//	connect-src 'self'           the test harness's /api. In the app 'self' is
//	                             the app's own files and nothing else.
//
// base-uri, form-action and the like do not fall back to default-src, so they
// are closed by name; frame-src and object-src are named to be plain.
const base = "default-src 'none'; " +
	"style-src 'self'; style-src-elem 'self' 'unsafe-inline'; font-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-src 'none'; object-src 'none'; "

// Middleware puts the policy on every answer, errors included.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(Header, Policy)
		next.ServeHTTP(w, r)
	})
}
