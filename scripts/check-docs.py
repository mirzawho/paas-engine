"""Check local Markdown links and parse the committed contract fixtures."""

import json
from pathlib import Path
import re
import subprocess
from urllib.parse import unquote, urlsplit

import yaml


def check_links(files):
    for source in sorted(files):
        if source.suffix != ".md":
            continue
        for link in re.findall(r"\[[^\]]+\]\(([^)]+)\)", source.read_text()):
            url = urlsplit(link)
            if url.scheme or url.netloc:
                continue
            target = source.parent / unquote(url.path) if url.path else source
            if target.resolve() not in files:
                raise SystemExit(f"{source.name}: missing local link {link}")
            if url.fragment and target.suffix == ".md":
                headings = re.findall(r"^#+ (.+)$", target.read_text(), re.MULTILINE)
                anchors = {
                    re.sub(r"[^\w -]", "", heading.lower()).replace(" ", "-")
                    for heading in headings
                }
                if url.fragment not in anchors:
                    raise SystemExit(f"{source.name}: missing section {link}")


def check_fixtures(files):
    directory = Path("modules/operator/tests/testdata/contracts").resolve()
    for extension, parse in ((".json", json.loads), (".yaml", yaml.safe_load)):
        fixtures = sorted(f for f in files if f.parent == directory and f.suffix == extension)
        if not fixtures:
            raise SystemExit(f"No {extension} contract fixtures found")
        for fixture in fixtures:
            parse(fixture.read_text())
        print(f"Parsed {len(fixtures)} {extension} fixtures")


if __name__ == "__main__":
    tracked = subprocess.check_output(["git", "ls-files", "-z"]).decode()
    files = {Path(path).resolve() for path in tracked.split("\0") if path}
    check_links(files)
    check_fixtures(files)
