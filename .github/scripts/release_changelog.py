# Copyright Trifork 2025, 2026

"""Finalize CHANGELOG.md before tagging, or extract notes from a tagged version."""

import argparse
from datetime import datetime, timezone
from pathlib import Path
import re


VERSION = r"(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)"
HEADINGS = re.compile(r"^## (.+)$", re.MULTILINE)


def version_from_tag(tag):
    if not re.fullmatch(rf"v{VERSION}", tag):
        raise ValueError(f"Expected a stable vMAJOR.MINOR.PATCH tag, got {tag!r}")
    return tag[1:]


def prepare(text, tag, release_date):
    version = version_from_tag(tag)
    headings = list(HEADINGS.finditer(text))
    if not headings:
        raise ValueError("CHANGELOG.md must start with an Unreleased section")
    first = headings[0]
    if first[1] not in ("Unreleased", f"{version} (Unreleased)"):
        raise ValueError(f"Expected Unreleased or {version} (Unreleased), got {first[1]!r}")
    if any(re.match(rf"{re.escape(version)} \(", h[1]) for h in headings[1:]):
        raise ValueError(f"Version {version} already exists in CHANGELOG.md")
    end = headings[1].start() if len(headings) > 1 else len(text)
    notes = text[first.end():end].strip()
    if not notes:
        raise ValueError("The Unreleased section is empty; add release notes first")
    return (
        text[:first.start()]
        + f"## Unreleased\n\n## {version} ({release_date})\n\n{notes}\n"
        + ("\n" + text[end:] if end < len(text) else "")
    )


def release_notes(text, tag):
    version = version_from_tag(tag)
    headings = list(HEADINGS.finditer(text))
    for index, heading in enumerate(headings):
        if re.fullmatch(rf"{re.escape(version)} \([0-9]{{4}}-[0-9]{{2}}-[0-9]{{2}}\)", heading[1]):
            end = headings[index + 1].start() if index + 1 < len(headings) else len(text)
            notes = text[heading.end():end].strip()
            if not notes:
                raise ValueError(f"Release notes for {tag} are empty")
            return notes + "\n"
    raise ValueError(f"No dated changelog section found for {tag}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("prepare", "notes"))
    parser.add_argument("tag")
    parser.add_argument("--changelog", type=Path, default=Path("CHANGELOG.md"))
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    try:
        text = args.changelog.read_text(encoding="utf-8")
        if args.command == "prepare":
            updated = prepare(text, args.tag, datetime.now(timezone.utc).date().isoformat())
            args.changelog.write_text(updated, encoding="utf-8")
        elif args.output is None:
            parser.error("notes requires --output")
        else:
            args.output.write_text(release_notes(text, args.tag), encoding="utf-8")
    except (ValueError, OSError) as error:
        parser.exit(1, f"{error}\n")


if __name__ == "__main__":
    main()
