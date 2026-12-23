#!/bin/zsh
# Title band layout (fix-titlebar): the built screen on the real Go core
# (tools/harness) in an off-screen WKWebView, three times:
#   off         ?harness=1                         as before: no band, nothing moves
#   on          ?harness=1&titlebar=1              the band the real window shows
#   fullscreen  ?harness=1&titlebar=1&fullscreen=1 the band without the buttons' place
# and once the way the app runs it, with Wails' own scripts (harness -wails):
# what a press on the band asks the window for (#24).
# It also checks that the window buttons macOS draws (tools/e2e/winbuttons.swift)
# fall inside the place the band leaves empty, measured on the screen.
# Output: .scratch/e2e-titlebar/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/e2e-titlebar/$RUN
mkdir -p $OUT/tmp $OUT/mc $OUT/data $OUT/press $OUT/data-press
: > $OUT/harness.log > $OUT/press/harness.log # there before the first look at them
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc
REPO=$OUT/repo
G=(env GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git -C $REPO)
python3 $ROOT/tools/e2e/fixture.py $REPO
LONG=$REPO/a-rather-long-folder-name/another-quite-long-folder-name/and-one-more-level-of-folders
mkdir -p $LONG
printf '# long\n\nA file deep in folders.\n' > $LONG/the-file-name-stays.md
$G init -q -b main
$G add -A
$G -c user.name=fixture -c user.email=fixture@example.invalid commit -qm fixture

go build -o $OUT/harness $ROOT/tools/harness
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
# where this macOS puts the window buttons (a window shaped like Wails', never shown)
swiftc -O -module-cache-path $OUT/mc -o $OUT/winbuttons $ROOT/tools/e2e/winbuttons.swift
$OUT/winbuttons > $OUT/winbuttons.json
$OUT/harness -dist ${SCREEN_DIST:-$ROOT/frontend/dist} -data $OUT/data $REPO > $OUT/harness.log 2>&1 &
HPID=$!
trap 'kill $HPID 2>/dev/null || true' EXIT
for i in {1..100}; do
  URL=$(sed -n 's/^listening //p' $OUT/harness.log); [[ -n $URL ]] && break; sleep 0.05
done
ok=1
for mode in off on fullscreen; do
  q="harness=1"
  [[ $mode == on ]] && q="harness=1&titlebar=1"
  [[ $mode == fullscreen ]] && q="harness=1&titlebar=1&fullscreen=1"
  mkdir -p $OUT/$mode
  $OUT/drive "${URL}?$q" $ROOT/tools/e2e/titlebar_steps.json -scale 2 -size 900x600 -out $OUT/$mode > $OUT/$mode/result.json || ok=0
done
$OUT/harness -v -wails $(cd $ROOT && go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v2) -dist ${SCREEN_DIST:-$ROOT/frontend/dist} -data $OUT/data-press $REPO > $OUT/press/harness.log 2>&1 &
PPID2=$!
trap 'kill $HPID $PPID2 2>/dev/null || true' EXIT
for i in {1..100}; do
  URL=$(sed -n 's/^listening //p' $OUT/press/harness.log); [[ -n $URL ]] && break; sleep 0.05
done
$OUT/drive "${URL}?harness=1" $ROOT/tools/e2e/titlebar_press.json -scheme wails -scale 2 -size 900x600 -out $OUT/press > $OUT/press/result.json || ok=0
python3 - $OUT <<'PY' || ok=0
import json, sys
out = sys.argv[1]
fails = []
def check(c, msg):
    if not c: fails.append(msg)
res = {}
for mode in ("off", "on", "fullscreen"):
    d = json.load(open(f"{out}/{mode}/result.json"))
    check(d["ok"], f"{mode}: drive failed: {d.get('error')}")
    res[mode] = d["saved"]
for mode, s in res.items():
    L = s["layout"]
    print(mode, json.dumps({k: L[k] for k in ("titlebar", "drag", "titleText", "headTruncated", "tailText", "pressableInZone", "textInZone")}, ensure_ascii=False))
    print("   sideHeader.top", L["sideHeader"]["top"], "main.top", L["main"]["top"], "code.top", L["code"]["top"], "editor.top", L["editor"]["top"], "firstLine.top", L["firstLine"]["top"], "status.top", L["status"]["top"], "zoomAsked", s["zoomAsked"])
off, on, fs = (res[m]["layout"] for m in ("off", "on", "fullscreen"))
# off: no band, the layout starts at the top as in slices 1 a and 1 b
check(off["titlebar"] is None, "off: a band is drawn")
for k in ("sideHeader", "main", "code", "editor"):
    check(off[k]["top"] == 0, f"off: {k} top {off[k]['top']} != 0")
for mode, L in (("on", on), ("fullscreen", fs)):
    tb = L["titlebar"]
    check(tb and tb["top"] == 0 and tb["height"] == 32 and tb["left"] == 0 and tb["width"] == L["viewport"]["w"], f"{mode}: band box {tb}")
    check(L["drag"] == "drag", f"{mode}: band does not drag the window ({L['drag']!r})")
    for k in ("sideHeader", "main", "code", "editor"):
        check(L[k]["top"] == 32, f"{mode}: {k} top {L[k]['top']} != 32")
    # everything below the band keeps its size relations: the editor is 32px shorter
    check(L["status"]["top"] == off["status"]["top"], f"{mode}: status bar moved")
    check(abs((off["editor"]["height"] - L["editor"]["height"]) - 32) < 0.5, f"{mode}: editor height {L['editor']['height']} vs {off['editor']['height']}")
    check(L["firstLine"]["top"] - L["editor"]["top"] == off["firstLine"]["top"] - off["editor"]["top"], f"{mode}: first code line offset changed")
    check("repo" in L["titleText"] and "the-file-name-stays.md" in L["titleText"], f"{mode}: title {L['titleText']!r}")
    check(L["tailText"] == "the-file-name-stays.md", f"{mode}: file name {L['tailText']!r}")
    check(L["titleText"] == "repo — a-rather-long-folder-name/another-quite-long-folder-name/and-one-more-level-of-folders/the-file-name-stays.md", f"{mode}: title text {L['titleText']!r}")
    check(L["tail"]["right"] <= L["viewport"]["w"], f"{mode}: file name cut off")
    check(res[mode]["zoomAsked"] == 1, f"{mode}: double click asked to zoom {res[mode]['zoomAsked']} times")
# on (900px wide, 84px kept on each side): the title is too long and loses its middle
check(on["headTruncated"] is True, "on: long title should lose its middle")
# on: the buttons' place is empty
check(on["pressableInZone"] == [] and on["textInZone"] == [], f"on: something in the 84x32 corner: {on['pressableInZone']} {on['textInZone']}")
check(on["titleBox"]["left"] >= 84, f"on: title starts at {on['titleBox']['left']}")
# positive control for the corner check: with the band off, the folder name sits there
check(off["textInZone"] != [], "control: with the band off, nothing was found in the corner (the check sees nothing)")
check(fs["titleBox"]["left"] < 84, f"fullscreen: the buttons' place is kept ({fs['titleBox']['left']})")
# The window buttons, as this macOS places them, against the band as drawn:
# the empty place is [0, title's left edge) x [0, band height).
wb = json.load(open(f"{out}/winbuttons.json"))
band_h, keep = on["titlebar"]["height"], on["titleBox"]["left"]
print("window buttons (macOS %s, title bar %s):" % (wb["macOS"], wb["titlebarHeight"]),
      "; ".join("%s x %g..%g y %g..%g" % (b["name"], b["left"], b["right"], b["top"], b["bottom"]) for b in wb["buttons"]),
      "| band kept: %g x %g" % (keep, band_h))
def outside(keep_w, h):
    bad = []
    for b in wb["buttons"]:
        if b["left"] < 0 or b["top"] < 0 or b["right"] > keep_w or b["bottom"] > h:
            bad.append(f"{b['name']} outside {keep_w}x{h}")
        if abs(b["centreY"] - h / 2) > 1:
            bad.append(f"{b['name']} centre y {b['centreY']} vs band centre {h / 2}")
    return bad
check(len(wb["buttons"]) == 3, f"window buttons found: {len(wb['buttons'])}")
for m in outside(keep, band_h):
    check(False, "buttons: " + m)
# positive control: a 60px empty place catches the zoom button
control = outside(60, band_h)
print("control with 60px:", control)
check(any(m.startswith("zoom outside") for m in control), "control: a 60px place did not catch the zoom button (the check sees nothing)")
# What the band asked the window for, in order, between the marks the steps log.
d = json.load(open(f"{out}/press/result.json"))
check(d["ok"], f"press: drive failed: {d.get('error')}")
asked, part = {}, None
for line in open(f"{out}/press/harness.log"):
    msg = line.split("bridge ", 1)[1].strip() if "bridge " in line else ""
    if msg.startswith('C{"name":"main.App.DragWindow"'):
        msg = "follow"
    if "press-mark " in msg:
        part = msg.split("press-mark ", 1)[1]
        asked[part] = []
    elif part and msg in ("drag", "Wt", "follow"):
        asked[part].append(msg)
asked = {k: sorted(v) for k, v in asked.items()}
print("asked of the window:", asked)
want = {"press, no move": ["drag", "follow"], "move": [], "second press": ["Wt"], "right button": [], "below the band": [], "end": []}
check(asked == want, f"press: {asked}, want {want}")
if fails:
    print("FAIL:\n  " + "\n  ".join(fails)); sys.exit(1)
PY
[[ $ok == 1 ]] && echo "e2e-titlebar: PASS -> $OUT" || { echo "e2e-titlebar: FAIL -> $OUT"; exit 1; }
