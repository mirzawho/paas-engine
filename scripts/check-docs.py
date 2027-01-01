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


def check_precedence(cases):
    """Check the synthetic source and inline examples without rendering values."""
    for case in cases:
        selected = dict(case.get("sharedBaseline", {}))
        for ref in case.get("envFrom", []):
            kind, target = next(iter(ref.items()))
            source = f"{kind}:{target['name']}"
            for name, value in case["sourceData"][source].items():
                selected[name] = {
                    "source": source, "value": value, "sensitive": kind == "secretRef",
                }
        winners = {}
        for entry in case.get("inline", []):
            if "secret" in entry:
                raise SystemExit("Obsolete inline field in precedence fixture")
            if "value" in entry:
                winners[entry["name"]] = entry
        for name, entry in winners.items():
            if name in selected and not entry.get("overwrite", False):
                continue
            value = entry["value"]
            if value is None:
                value = "null"
            selected[name] = {"value": value, "source": "inline", "sensitive": False}
        if selected != case["expected"]:
            raise SystemExit(f"Precedence mismatch in {case['name']}")


def check_examples(directory):
    paper = Path("docs/papers/yellow-paper.md").read_text()
    examples = []
    for path in (*sorted(Path("docs/guides/en").glob("*.md")), Path("docs/papers/yellow-paper.md")):
        for block in re.findall(r"```yaml\n(.*?)```", path.read_text(), re.DOTALL):
            obj = yaml.safe_load(block)
            if "spec" not in obj:
                continue
            spec = obj["spec"]
            if set(spec) & {"state", "enabled", "paused", "running", "stopped", "suspend", "suspended"}:
                raise SystemExit(f"{path}: lifecycle field in example")
            if any("secret" in entry for entry in spec.get("env", [])):
                raise SystemExit(f"{path}: inline secret field in example")
            replicas = spec.get("replicas", 1)
            if type(replicas) is not int or not 0 <= replicas <= 2**31 - 1:
                raise SystemExit(f"{path}: invalid replica count")
            if "probe" in spec and "port" not in spec:
                raise SystemExit(f"{path}: probe requires a port")
            resources = spec["resources"]
            if set(resources) != {"requests", "limits"} or any(
                set(pair) != {"cpu", "memory"} or not all(isinstance(v, str) for v in pair.values())
                for pair in resources.values()
            ):
                raise SystemExit(f"{path}: invalid per-replica quantities")
            examples.append(obj)
    full = yaml.safe_load((directory / "application.yaml").read_text())
    if full not in examples:
        raise SystemExit("Full Application example differs from its fixture")
    # The worked example deliberately uses millicores and mebibytes.
    quantities = full["spec"]["resources"]
    per_pod = [
        int(quantities[kind][resource].removesuffix(unit))
        for kind in ("requests", "limits")
        for resource, unit in (("cpu", "m"), ("memory", "Mi"))
    ]
    table = re.findall(r"^\| (\d+) \| (\d+)m \| (\d+)Mi \| (\d+)m \| (\d+)Mi \|$", paper, re.MULTILINE)
    totals = {int(row[0]): list(map(int, row[1:])) for row in table}
    for count in (1, 3, 4, 5):
        if totals.get(count) != [count * quantity for quantity in per_pod]:
            raise SystemExit(f"Resource totals disagree for {count} replicas")
    print(f"Checked {len(examples)} configuration examples and four resource totals")


def check_fixtures(files):
    directory = Path("modules/operator/tests/testdata/contracts").resolve()
    for extension, parse in ((".json", json.loads), (".yaml", yaml.safe_load)):
        fixtures = sorted(f for f in files if f.parent == directory and f.suffix == extension)
        if not fixtures:
            raise SystemExit(f"No {extension} contract fixtures found")
        for fixture in fixtures:
            parse(fixture.read_text())
        print(f"Parsed {len(fixtures)} {extension} fixtures")
    check_examples(directory)
    check_precedence(json.loads((directory / "environment-precedence.json").read_text())["cases"])
    print("Checked synthetic precedence results")


if __name__ == "__main__":
    tracked = subprocess.check_output(["git", "ls-files", "-z"]).decode()
    files = {Path(path).resolve() for path in tracked.split("\0") if path}
    check_links(files)
    check_fixtures(files)
