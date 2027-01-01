"""Check the fixed evaluation snapshots independently of future bundle sources."""

import argparse
import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
CANDIDATES = ROOT / "scripts" / "candidates"
HISTORICAL = {
    "install.yaml": "b70f13c64574e3bc521439e534bce4abe84016878459fcf45938012a5553d667",
    "candidate.json": "940dc4413c5e0ab295f85d84d8b2a0e37e8dceedf0f20daa03b6ca2a98d0d985",
}
NATIVE = {
    "install.yaml": "c55847ed1c27d9a3a548a9aea3865ec755dfc8a4041cde88b435e4ee2f78b414",
    "candidate.json": "b25be546d0a167cc91b31423898057ddef1acc9092b515c41815d1a6b9d00905",
}


def verify(directory, expected):
    # Use independent pins, never a checksum supplied beside the download.
    if directory.is_symlink() or not directory.is_dir() or {p.name for p in directory.iterdir()} != expected.keys():
        raise SystemExit("Unexpected S02 snapshot inventory")
    for name, digest in expected.items():
        path = directory / name
        if path.is_symlink() or not path.is_file():
            raise SystemExit(f"Expected regular file: {name}")
        if hashlib.sha256(path.read_bytes()).hexdigest() != digest:
            raise SystemExit(f"S02 snapshot differs from the reviewed {name}")


def verify_native(directory):
    verify(directory, NATIVE)
    record = json.loads((directory / "candidate.json").read_bytes())
    if record["schema"] != "paas-engine-s02/v1" or record["bundle"]["sha256"] != NATIVE["install.yaml"]:
        raise SystemExit("S02 native bundle provenance mismatch")
    selection = json.loads((ROOT / "modules/operator/config/default/candidate.json").read_bytes())
    fields = ("sourceCommit", "imageRepository", "indexDigest", "buildVersion", "workflowRunUrl")
    if selection != {key: record[key] for key in fields}:
        raise SystemExit("S02 native image selection mismatch")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--native", type=Path, default=CANDIDATES / "s02-native",
                        help="check a downloaded copy of the native snapshot")
    args = parser.parse_args()
    verify(CANDIDATES / "s02", HISTORICAL)
    verify_native(args.native)
    print("Verified the historical and native evaluation bundles and provenance")
