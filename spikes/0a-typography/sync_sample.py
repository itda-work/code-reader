"""Copy sample.rs into index.html's embedded block (file:// pages cannot fetch it)."""
from pathlib import Path

here = Path(__file__).parent
html = (here / "index.html").read_text(encoding="utf-8")
src = (here / "sample.rs").read_text(encoding="utf-8")
assert "</script" not in src
start = html.index('<script type="text/plain" id="sample">') + len('<script type="text/plain" id="sample">')
end = html.index("</script>\n<!-- SAMPLE END -->")
new = html[:start] + src + html[end:]
if new != html:
    (here / "index.html").write_text(new, encoding="utf-8")
    print("index.html updated")
else:
    print("index.html already in sync")
