<script lang="ts">
  import { onMount, tick } from "svelte";
  import { pickBackend, type AppInfo, type FileData, type Listing, type RepoInfo, type TypographyInfo } from "./lib/bridge";
  import { applyVars, loadCodeFont, profileVars, type FontState } from "./lib/profile";
  import { History } from "./lib/history";
  import { prepare, type Prepared } from "./lib/fuzzy";
  import FileTree from "./components/FileTree.svelte";
  import CodeView from "./components/CodeView.svelte";
  import QuickOpen from "./components/QuickOpen.svelte";
  import { scrollToLine } from "./lib/cm/editor";

  const backend = pickBackend();
  const history = new History();

  let info = $state<AppInfo>({ name: "", initialRepo: "", settingsError: "" });
  let typo = $state<TypographyInfo | null>(null);
  let font = $state<FontState | null>(null);
  let fontNoticeHidden = $state(false);

  let repo = $state<RepoInfo | null>(null);
  let recent = $state<string[]>([]);
  let repoError = $state("");

  let listing = $state<Listing | null>(null);
  let listing_loading = $state(false);
  let listError = $state("");
  let prepared: Prepared[] = $state([]);

  let file = $state<FileData | null>(null);
  let fileError = $state("");
  let loadingPath = $state("");
  let langName = $state("");
  let reloadedAt = $state(0);

  let sidebar = $state(true);
  let quick = $state(false);
  let canBack = $state(false);
  let canForward = $state(false);

  let tree = $state<FileTree>();
  let code: CodeView;
  let root: HTMLDivElement;

  const fmtSize = (n: number) =>
    n < 1024 ? `${n} B` : n < 1 << 20 ? `${(n / 1024).toFixed(1)} KB` : `${(n / (1 << 20)).toFixed(1)} MB`;

  function syncNav() {
    canBack = history.canBack;
    canForward = history.canForward;
  }

  function setTitle() {
    const t = repo ? (file ? `${repo.name} — ${file.path}` : repo.name) : info.name;
    document.title = t;
    backend.setTitle(t).catch(() => {});
  }

  async function openRepo(path: string) {
    repoError = "";
    try {
      const r = await backend.openRepo(path);
      repo = r;
      file = null;
      fileError = "";
      code?.clear();
      history.clear();
      syncNav();
      listing = null;
      prepared = [];
      setTitle();
      await refreshList();
    } catch (e) {
      repoError = `열지 못했습니다: ${path} (${(e as Error).message ?? e})`;
      recent = await backend.recentRepos();
    }
  }

  async function pickRepo() {
    const p = await backend.pickRepo();
    if (p) await openRepo(p);
  }

  let listSeq = 0;
  async function refreshList() {
    if (!repo) return;
    const my = ++listSeq;
    listing_loading = true;
    listError = "";
    try {
      const l = await backend.listFiles();
      if (my !== listSeq) return;
      listing = l;
      prepared = l.files.map(prepare);
    } catch (e) {
      if (my === listSeq) listError = String((e as Error).message ?? e);
    } finally {
      if (my === listSeq) listing_loading = false;
    }
  }

  let openSeq = 0;
  /** Open a file. record=false when moving through history. */
  async function openFile(path: string, line = 1, record = true) {
    if (!repo) return;
    const my = ++openSeq;
    const fromLine = file ? code.currentLine() : undefined;
    loadingPath = path;
    let f: FileData;
    try {
      f = await backend.readFile(path);
    } catch (e) {
      if (my !== openSeq) return;
      loadingPath = "";
      fileError = String((e as Error).message ?? e);
      file = null;
      return;
    }
    if (my !== openSeq) return;
    loadingPath = "";
    fileError = "";
    if (record) history.visit({ path, line }, fromLine);
    syncNav();
    file = f;
    if (f.kind === "text") code.show(f, line);
    else code.clear();
    backend.watchFile(path, f.hash).catch(() => {});
    setTitle();
    tree?.reveal(path);
  }

  async function goBack() {
    const p = history.back(file ? code.currentLine() : undefined);
    if (p) await openFile(p.path, p.line, false);
    syncNav();
  }

  async function goForward() {
    const p = history.forward(file ? code.currentLine() : undefined);
    if (p) await openFile(p.path, p.line, false);
    syncNav();
  }

  async function onDiskChange(path: string) {
    if (!file || path !== file.path) return;
    const f = await backend.readFile(path);
    if (!file || f.path !== file.path) return;
    const wasText = file.kind === "text";
    file = f;
    reloadedAt = Date.now();
    if (f.kind === "text") {
      if (wasText) code.reload(f);
      else code.show(f, history.current?.line ?? 1);
    } else code.clear();
  }

  function onkey(e: KeyboardEvent) {
    if (!e.metaKey || e.ctrlKey || e.altKey) return;
    const k = e.key.toLowerCase();
    if (k === "p" && !e.shiftKey) {
      if (repo) quick = true;
    } else if (e.key === "[" || e.code === "BracketLeft") {
      goBack();
    } else if (e.key === "]" || e.code === "BracketRight") {
      goForward();
    } else if (k === "f" && !e.shiftKey) {
      if (quick) return;
      if (file?.kind === "text") code.find();
    } else if (k === "b" && !e.shiftKey) {
      sidebar = !sidebar;
    } else if (k === "o" && !e.shiftKey) {
      pickRepo();
    } else if (k === "1") {
      sidebar = true;
      tick().then(() => tree?.focus());
    } else return;
    e.preventDefault();
    e.stopPropagation();
  }

  async function pickFromQuick(path: string) {
    quick = false;
    await openFile(path);
    code.focus();
  }

  onMount(() => {
    const off = backend.onFileChanged(onDiskChange);
    const onFocus = () => {
      if (repo) refreshList();
    };
    const onVis = () => {
      if (document.visibilityState === "visible") onFocus();
    };
    window.addEventListener("focus", onFocus);
    document.addEventListener("visibilitychange", onVis);
    (async () => {
      info = await backend.info();
      document.title = info.name;
      typo = await backend.typography();
      applyVars(root, profileVars(typo.profile, typo.font, false));
      font = await loadCodeFont(typo.font);
      applyVars(root, profileVars(typo.profile, typo.font, font.faceLoaded));
      recent = await backend.recentRepos();
      if (info.initialRepo) await openRepo(info.initialRepo);
      else {
        const cur = await backend.currentRepo();
        if (cur) await openRepo(cur.path);
      }
      document.body.dataset.ready = "1";
    })();
    // Read-only probe for the end-to-end and typography tests.
    if (backend.kind === "harness") {
      (window as any).__cr = {
        state: () => ({
          repo: repo?.name ?? null,
          listing: listing ? listing.files.length : null,
          listSource: listing?.source ?? null,
          listCandidates: listing?.candidates ?? null,
          listConfirmMs: listing?.confirmMs ?? null,
          loadingList: listing_loading,
          path: file?.path ?? null,
          kind: file?.kind ?? null,
          line: file?.kind === "text" ? code.currentLine() : null,
          firstLine: code.editor()?.state.doc.line(1).text ?? null,
          docLines: code.editor()?.state.doc.lines ?? 0,
          title: document.title,
          font: font,
          lang: langName,
          canBack,
          canForward,
          quick,
          reloadedAt,
        }),
        geometry: () => {
          const v = code.editor();
          if (!v) return null;
          const line = v.contentDOM.querySelector(".cm-line") as HTMLElement;
          const r = line.getBoundingClientRect();
          const pad = parseFloat(getComputedStyle(line).paddingLeft);
          return { x0: r.left + pad, top: r.top, lineHeight: v.defaultLineHeight, charWidth: v.defaultCharacterWidth, lines: v.state.doc.lines };
        },
        scrollTo: (n: number) => {
          const v = code.editor();
          if (v) scrollToLine(v, n);
        },
        setSidebar: (b: boolean) => (sidebar = b),
        openRepo: (p: string) => openRepo(p),
        open: (p: string) => openFile(p),
      };
    }
    return () => {
      off();
      window.removeEventListener("focus", onFocus);
      document.removeEventListener("visibilitychange", onVis);
    };
  });
</script>

<svelte:window onkeydowncapture={onkey} />

<div class={["app", { "no-sidebar": !sidebar || !repo }]} bind:this={root}>
  {#if repo}
    <aside class="side" aria-hidden={!sidebar}>
      <header>
        <span class="repo" title={repo.path}>{repo.name}</span>
        <button class="icon" title="폴더 열기 (⌘O)" onclick={pickRepo}>열기</button>
      </header>
      <div class="tree-wrap">
        {#if listing}
          {#if listing.files.length === 0}
            <p class="note">파일이 없습니다.</p>
          {:else}
            <FileTree bind:this={tree} files={listing.files} current={file?.path ?? null} onopen={(p) => openFile(p)} />
          {/if}
        {:else if listError}
          <p class="note error">목록을 얻지 못했습니다: {listError}</p>
        {:else}
          <p class="note"><span class="spin"></span> 목록을 얻는 중…</p>
        {/if}
      </div>
    </aside>
  {/if}

  <main class="main">
    <div class={["code", { hidden: !file || file.kind !== "text" }]}>
      {#if file?.invalidUtf8}
        <div class="banner warn">UTF-8이 아닌 바이트 {file.invalidBytes}개를 대체 문자(�)로 바꿔 보여 줍니다.</div>
      {/if}
      <div class="editor"><CodeView bind:this={code} onlanguage={(n) => (langName = n)} /></div>
    </div>

    {#if !repo}
      <section class="panel">
        <h1>{info.name}</h1>
        <p>읽을 폴더를 여세요. 앱은 폴더 안의 어떤 파일도 바꾸지 않습니다.</p>
        <p><button onclick={pickRepo}>폴더 열기…</button> <kbd>⌘O</kbd></p>
        {#if repoError}<p class="error">{repoError}</p>{/if}
        {#if recent.length}
          <h2>최근 연 폴더</h2>
          <ul class="recent">
            {#each recent as r}
              <li><button class="link" onclick={() => openRepo(r)} title={r}>{r.split("/").pop()}<span>{r}</span></button></li>
            {/each}
          </ul>
        {/if}
      </section>
    {:else if fileError}
      <section class="panel"><h2>열 수 없습니다</h2><p class="error">{fileError}</p></section>
    {:else if !file}
      <section class="panel">
        {#if loadingPath}
          <p><span class="spin"></span> {loadingPath}</p>
        {:else}
          <h2>파일을 고르세요</h2>
          <p class="keys">
            <span><kbd>⌘P</kbd> 빠른 열기</span>
            <span><kbd>⌘1</kbd> 파일 트리</span>
            <span><kbd>⌘[</kbd> <kbd>⌘]</kbd> 뒤로·앞으로</span>
            <span><kbd>⌘F</kbd> 파일 안 찾기</span>
            <span><kbd>⌘B</kbd> 왼쪽 접기</span>
          </p>
        {/if}
      </section>
    {:else if file.kind === "binary"}
      <section class="panel"><h2>바이너리 파일</h2><p>{file.path} · {fmtSize(file.size)}</p><p class="dim">글이 아니라 보여 주지 않습니다.</p></section>
    {:else if file.kind === "tooLarge"}
      <section class="panel"><h2>너무 큰 파일</h2><p>{file.path} · {fmtSize(file.size)}</p><p class="dim">4 MB를 넘는 파일은 보여 주지 않습니다.</p></section>
    {:else if file.kind === "missing"}
      <section class="panel"><h2>디스크에 없는 파일</h2><p>{file.path}</p><p class="dim">지워졌거나 옮겨졌습니다. 다시 생기면 자동으로 보여 줍니다.</p></section>
    {:else if file.kind === "notFile"}
      <section class="panel"><h2>보통 파일이 아닙니다</h2><p>{file.path}</p><p class="dim">폴더, 파이프, 장치 파일은 열지 않습니다.</p></section>
    {/if}
  </main>

  <footer class="status">
    <span class="nav">
      <button class="icon" disabled={!canBack} title="뒤로 (⌘[)" onclick={goBack}>←</button>
      <button class="icon" disabled={!canForward} title="앞으로 (⌘])" onclick={goForward}>→</button>
    </span>
    {#if file}
      <span class="path">{file.path}</span>
      {#if file.kind === "text"}
        <span>{langName || "일반 글"}</span>
        {#if file.lineEnding === "crlf" || file.lineEnding === "mixed"}<span>{file.lineEnding.toUpperCase()}</span>{/if}
        <span class={{ warn: file.invalidUtf8 }}>{file.invalidUtf8 ? "UTF-8 아님" : "UTF-8"}</span>
      {/if}
    {/if}
    <span class="grow"></span>
    {#if listing}<span class="dim">{listing.files.length.toLocaleString()} 파일 · {listing.source === "git" ? "git" : "폴더"}{listing.truncated ? " (잘림)" : ""}</span>{/if}
    {#if listing_loading && listing}<span class="spin"></span>{/if}
    {#if font}
      <span class={["font", { warn: font.fallback }]} data-testid="font-name" title={typo?.font.file ?? ""}>
        {font.fallback ? "⚠ " : ""}{font.label}
      </span>
    {/if}
  </footer>

  {#if font?.fallback && !fontNoticeHidden}
    <div class="toast warn" role="alert">
      기준 글꼴 「{typo?.font.wanted}」을 찾지 못해 {font.label}로 대신 보여 줍니다. 글자 수치가 PyCharm과 다릅니다.
      <button class="icon" onclick={() => (fontNoticeHidden = true)}>닫기</button>
    </div>
  {/if}
  {#if info.settingsError}
    <div class="toast warn bottom2" role="alert">설정 파일 문제로 기본값을 씁니다: {info.settingsError}</div>
  {/if}

  {#if quick}
    <QuickOpen items={prepared} onpick={pickFromQuick} onclose={() => { quick = false; code.focus(); }} />
  {/if}
</div>

<style>
  .app {
    display: grid;
    grid-template-columns: 260px 1fr;
    grid-template-rows: 1fr 24px;
    height: 100%;
  }
  .app.no-sidebar {
    grid-template-columns: 0 1fr;
  }
  .side {
    grid-row: 1;
    grid-column: 1;
    display: flex;
    flex-direction: column;
    background: var(--panel);
    border-right: 1px solid var(--panel-border);
    overflow: hidden;
    min-width: 0;
  }
  .no-sidebar .side {
    visibility: hidden;
  }
  .side header {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 8px 6px 12px;
    border-bottom: 1px solid var(--panel-border);
  }
  .repo {
    flex: 1;
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tree-wrap {
    flex: 1;
    min-height: 0;
  }
  .main {
    grid-row: 1;
    grid-column: 2;
    position: relative;
    min-width: 0;
    min-height: 0;
  }
  .code {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
  }
  .code.hidden {
    visibility: hidden;
  }
  .editor {
    flex: 1;
    min-height: 0;
  }
  .panel {
    position: absolute;
    inset: 0;
    padding: 48px 56px;
    background: var(--bg);
    color: var(--muted);
    overflow: auto;
    -webkit-user-select: text;
    user-select: text;
  }
  .panel h1 {
    color: var(--fg);
    font-size: 22px;
    font-weight: 600;
  }
  .panel h2 {
    color: var(--fg);
    font-size: 16px;
    font-weight: 600;
  }
  .keys {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .recent {
    list-style: none;
    padding: 0;
  }
  .link {
    background: none;
    border: none;
    color: var(--accent);
    padding: 3px 0;
    text-align: left;
  }
  .link span {
    color: var(--dim);
    margin-left: 10px;
  }
  .banner {
    padding: 4px 12px;
    font-size: 12px;
  }
  .warn {
    color: var(--warn);
  }
  .banner.warn {
    background: #3b3226;
  }
  .error {
    color: var(--error);
  }
  .dim {
    color: var(--dim);
  }
  .note {
    padding: 12px;
    color: var(--muted);
  }
  .status {
    grid-row: 2;
    grid-column: 1 / 3;
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 0 8px;
    font-size: 12px;
    color: var(--muted);
    background: var(--panel);
    border-top: 1px solid var(--panel-border);
    white-space: nowrap;
    overflow: hidden;
  }
  .status .path {
    color: var(--fg);
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .grow {
    flex: 1;
  }
  .icon {
    padding: 0 6px;
    font-size: 12px;
    line-height: 18px;
    background: none;
    border-color: transparent;
  }
  .icon:disabled {
    color: var(--dim);
  }
  .font.warn {
    font-weight: 600;
  }
  .toast {
    position: fixed;
    right: 16px;
    bottom: 36px;
    max-width: 460px;
    padding: 10px 12px;
    background: #3b3226;
    border: 1px solid #6b5432;
    border-radius: 6px;
    font-size: 12px;
    line-height: 1.5;
    z-index: 5;
  }
  .toast.bottom2 {
    bottom: 110px;
  }
  .spin {
    display: inline-block;
    width: 10px;
    height: 10px;
    border: 2px solid var(--dim);
    border-top-color: var(--accent);
    border-radius: 50%;
    animation: spin 0.8s linear infinite;
    vertical-align: -1px;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>
