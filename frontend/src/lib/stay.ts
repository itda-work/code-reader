// The app is one page and never leaves it. The content security policy does
// not cover going to another address, and Wails lets the web view go anywhere,
// so a link in drawn text could swap the app for a page from outside. This
// stops that. It is a rail, not a wall: it holds against
// markup, while a script that already runs in the page could find a way round
// it (what keeps scripts from running is the policy).

/** Whether going from here to dest leaves the app's own address. */
export function leaves(dest: string, here: string): boolean {
  try {
    const d = new URL(dest, here), h = new URL(here);
    // not URL.origin: it is "null" for every wails:// address
    return d.protocol !== h.protocol || d.host !== h.host;
  } catch {
    return true;
  }
}

/** Keep win on the app's page. */
export function stayHere(win: Window) {
  // Links, before anything else on the page sees the click. The app draws none
  // of its own, so every one of them is stopped.
  const onClick = (e: Event) => {
    if (e.composedPath().some((n) => n instanceof Element && (n.hasAttribute("href") || n.hasAttribute("xlink:href")))) e.preventDefault();
  };
  win.addEventListener("click", onClick, true);
  win.addEventListener("auxclick", onClick, true);
  // Every other way (Navigation API, Safari 26.2 and later). Reloading the
  // app's own address stays possible. Not every one: at wails:// WebKit sends
  // no such event for a <meta refresh> (tools/e2e/lock.py keeps count).
  (win as any).navigation?.addEventListener("navigate", (e: any) => {
    if (e.cancelable && leaves(e.destination.url, win.location.href)) e.preventDefault();
  });
}
