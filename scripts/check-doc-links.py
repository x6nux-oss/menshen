import os
import re
import subprocess
from pathlib import Path
from urllib.parse import unquote, urlsplit

tracked = set(subprocess.check_output(["git", "ls-files", "-z"], text=True).split("\0"))
missing = []
for source in sorted(tracked):
    if not source.endswith(".md"):
        continue
    page = Path(source)
    if not page.is_file():
        continue
    for link in re.findall(r"\]\(([^\s)]+)\)", page.read_text(encoding="utf-8")):
        url = urlsplit(link)
        if url.scheme or url.netloc:
            continue
        target = os.path.normpath(page.parent / unquote(url.path)) if url.path else source
        if target not in tracked or not Path(target).is_file():
            missing.append(f"{source} → {link}")
if missing:
    raise SystemExit("失效的本地链接\n" + "\n".join(missing))
