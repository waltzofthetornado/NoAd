#!/usr/bin/env python3
"""Build the update.json release asset consumed by the NoAd Android app.

The app avoids api.github.com because anonymous API access is rate-limited.
It fetches https://github.com/<owner>/<repo>/releases/latest/download/update.json
instead. This file mirrors the small part of the GitHub release API shape that
the app parses: tag_name, name, body, html_url and assets.

Generate it after all other release assets exist, then upload it as an asset
on the same GitHub release. Example:

    python3 tools/make_update_manifest.py --tag v1.0.3 \
        --notes release-notes-v1.0.3.md
"""
from __future__ import annotations

import argparse
import hashlib
import json
import re
from pathlib import Path
from urllib.parse import quote

ROOT = Path(__file__).resolve().parents[1]
DEFAULT_REPO = "waltzofthetornado/NoAd"
TAG_RE = re.compile(r"^v[0-9A-Za-z._-]+$")


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def parse_sums(path: Path) -> dict[str, str]:
    result: dict[str, str] = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        parts = line.split(None, 1)
        if len(parts) != 2 or len(parts[0]) != 64:
            continue
        name = parts[1].strip()
        if name.startswith("*"):
            name = name[1:]
        result[Path(name).name] = parts[0].lower()
    return result


def asset_entry(repo: str, tag: str, path: Path) -> dict:
    digest = sha256(path)
    return {
        "name": path.name,
        "size": path.stat().st_size,
        "digest": "sha256:" + digest,
        "browser_download_url": (
            f"https://github.com/{repo}/releases/download/"
            f"{quote(tag, safe='')}/{quote(path.name, safe='')}"
        ),
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tag", required=True, help="release tag, e.g. v1.0.3")
    parser.add_argument("--notes", required=True, type=Path, help="release notes markdown file")
    parser.add_argument("--dist", type=Path, default=ROOT / "dist", help="directory with release assets")
    parser.add_argument("--repo", default=DEFAULT_REPO, help="GitHub owner/name")
    parser.add_argument("--name", default="", help="release name shown in the app")
    parser.add_argument("--output", type=Path, default=None, help="output path (default: <dist>/update.json)")
    parser.add_argument("--app-version", help="APK versionName (defaults to module tag)")
    parser.add_argument("--app-code", type=int, help="APK versionCode")
    parser.add_argument("--module-version", help="Independent module version")
    args = parser.parse_args()

    tag = args.tag.strip()
    if not TAG_RE.fullmatch(tag):
        raise SystemExit(f"invalid tag: {tag!r} (expected something like v1.0.3)")

    dist = args.dist.resolve()
    sums_path = dist / f"SHA256SUMS-{tag}.txt"
    module_path = dist / f"NoAd-{tag}.zip"
    if not module_path.is_file():
        raise SystemExit(f"missing module asset: {module_path}")
    if not sums_path.is_file():
        raise SystemExit(f"missing checksum asset: {sums_path}")

    candidates = [
        module_path,
        sums_path,
        dist / f"NoAd-source-{tag}.zip",
        dist / "NoAd.apk",
    ]
    assets = [path for path in candidates if path.is_file()]
    expected = parse_sums(sums_path)

    for path in assets:
        if path.name == sums_path.name:
            continue
        wanted = expected.get(path.name)
        if wanted is None:
            raise SystemExit(f"{path.name} is not listed in {sums_path.name}")
        actual = sha256(path)
        if actual != wanted:
            raise SystemExit(f"checksum mismatch for {path.name}: {actual} != {wanted}")

    notes = args.notes.read_text(encoding="utf-8").strip()
    manifest = {
        "tag_name": tag,
        "module_version": args.module_version or tag.lstrip("v"),
        "apk_version": args.app_version or tag.lstrip("v"),
        "apk_version_code": args.app_code or 0,
        "name": args.name.strip() or f"NoAd {tag}",
        "body": notes,
        "html_url": f"https://github.com/{args.repo}/releases/tag/{quote(tag, safe='')}",
        "assets": [asset_entry(args.repo, tag, path) for path in assets],
    }

    output = args.output.resolve() if args.output else dist / "update.json"
    output.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"wrote {output}")
    print(f"sha256 {sha256(output)}")


if __name__ == "__main__":
    main()
