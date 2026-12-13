"""Release Drafter style PR selection with a tracked changelog and atomic Go tags."""

import argparse
import datetime
import json
import os
from pathlib import Path
import re
import subprocess
import sys

MODULES = {
    "trogon", "mixer", "diagnostics", "effects", "text",
    "agents", "animation", "assets", "audio3d", "characters", "core", "editor",
    "gameui", "navigation", "physics", "playtest", "procedural", "render", "worlds",
}
VERSION = re.compile(r"v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-(alpha|beta|rc)\.([1-9]\d*))?", re.ASCII)
CATEGORIES = ("Breaking changes", "Added", "Fixed", "Performance", "Dependencies", "Changed")
CHANGELOG = "# Changelog\n\n"


def output(*args):
    return subprocess.check_output(args, text=True).rstrip("\n")


def git(*args):
    return output("git", *args)


def advance(version, sections):
    match = VERSION.fullmatch(version)
    if not match:
        raise ValueError(f"unsupported VERSION {version!r}")
    major, minor, patch = map(int, match.groups()[:3])
    if match[4]:
        return f"v{major}.{minor}.{patch}-{match[4]}.{int(match[5]) + 1}"
    if "Breaking changes" in sections:
        if major:
            raise ValueError("review the /vN Go module path before a breaking release")
        return f"v0.{minor + 1}.0"
    if "Added" in sections:
        return f"v{major}.{minor + 1}.0"
    return f"v{major}.{minor}.{patch + 1}"


def category(title, labels):
    kind = re.match(r"^(\w+)(?:\([^)]*\))?(!)?:\s+", title, re.I)
    if kind:
        labels = labels | {kind[1].lower()}
    if labels & {"breaking", "breaking change", "semver:major"} or (kind and kind[2]):
        return "Breaking changes"
    if labels & {"feat", "feature", "enhancement", "semver:minor"}:
        return "Added"
    if labels & {"fix", "bug", "bugfix", "semver:patch"}:
        return "Fixed"
    if labels & {"perf", "performance"}:
        return "Performance"
    if labels & {"deps", "dependencies"} or title.startswith("chore(deps):"):
        return "Dependencies"
    return "Changed"


def safe_title(raw):
    # PR titles are untrusted Markdown. Keep each entry on one line and avoid
    # mentions, embedded links, raw HTML and workflow commands.
    title = " ".join(raw.split())[:240].replace("@", "＠")
    title = title.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")
    return re.sub(r"([\\*_`\[\]~])", r"\\\1", title)


def collect(repo, commits, pulls):
    sections = {}
    merged = {}
    for pr in pulls:
        if pr["merged_at"] and pr["base"]["ref"] == "main":
            merged.setdefault(pr["merge_commit_sha"], []).append(pr)
    seen = set()
    # Newest first. A rebase ends at a PR SHA we have already passed.
    newer_merges = set()
    for sha, subject in commits:
        if sha in merged:
            newer_merges.add(sha)
            for pr in sorted(merged[sha], key=lambda item: item["number"]):
                number = int(pr["number"])
                labels = {label["name"].lower() for label in pr["labels"]}
                if number in seen or labels & {"skip-changelog", "skip-release"}:
                    continue
                seen.add(number)
                title = pr["title"]
                section = category(title, labels)
                url = f"https://github.com/{repo}/pull/{number}"
                sections.setdefault(section, []).append(f"- {safe_title(title)} ([#{number}]({url}))")
        elif re.match(r"^(feat|fix|perf|revert|deps|chore\(deps\))(\([^)]+\))?!?:\s+", subject):
            # With rebase merges GitHub maps the PR to its last commit. Avoid
            # treating earlier commits from the same PR as direct pushes.
            if newer_merges and any(
                p["merged_at"] and p["base"]["ref"] == "main" and p["merge_commit_sha"] in newer_merges
                for p in api_pages(repo, f"commits/{sha}/pulls?per_page=100")
            ):
                continue
            url = f"https://github.com/{repo}/commit/{sha}"
            section = category(subject, set())
            sections.setdefault(section, []).append(f"- {safe_title(subject)} ([{sha[:8]}]({url}))")
    return sections


def notes(repo, previous, version, sections):
    blocks = ["### " + key + "\n\n" + "\n".join(sections[key])
              for key in CATEGORIES if key in sections]
    blocks.append(f"[Full comparison](https://github.com/{repo}/compare/{previous}...{version})")
    return "\n\n".join(blocks) + "\n"


def api_pages(repo, endpoint):
    pages = json.loads(output("gh", "api", "--paginate", "--slurp", f"repos/{repo}/{endpoint}"))
    return [item for page in pages for item in page]


def publish_notes(repo, version, body):
    args = ["gh", "release", "create", version, "--repo", repo, "--verify-tag",
            "--title", version, "--notes-file", "-"]
    if "-" in version:
        args.append("--prerelease")
    subprocess.run(args, input=body, text=True, check=True)


def recover(repo, previous, changelog):
    # A failed Releases API call must never cause a second bump on retry.
    if git("show", "-s", "--format=%s", previous + "^{commit}") != f"chore(release): {previous}":
        return
    if any(r["tag_name"] == previous for r in api_pages(repo, "releases?per_page=100")):
        return
    first = changelog.removeprefix(CHANGELOG).split("\n## ", 1)[0]
    if not first.startswith(f"## {previous} "):
        raise ValueError("cannot recover release from the current changelog")
    publish_notes(repo, previous, first.split("\n\n", 1)[1].strip() + "\n")


def release(repo, publish):
    owner, name = repo.split("/")
    if owner.lower() != "trogonengine" or name not in MODULES:
        raise ValueError("unexpected release repository")
    if git("status", "--porcelain"):
        raise ValueError("use a clean checkout")
    head = git("rev-parse", "HEAD")
    if publish and output("git", "ls-remote", "origin", "refs/heads/main").split()[0] != head:
        print("main advanced; leave this release to the newer run")
        return
    previous = Path("VERSION").read_text().strip()
    if not VERSION.fullmatch(previous) or git("describe", "--tags", "--first-parent",
                                             "--match", "v[0-9]*", "--abbrev=0") != previous:
        raise ValueError("VERSION must match the latest release on main")
    log = Path("CHANGELOG.md")
    old = log.read_text()
    if not old.startswith(CHANGELOG + "## " + previous + " "):
        raise ValueError("CHANGELOG.md does not start with the current version")
    if publish:
        recover(repo, previous, old)
    # Mainline SHAs are the merge, squash or final rebase commits reported by GitHub.
    lines = git("log", "--first-parent", "--format=%H%x09%s", f"{previous}..{head}")
    commits = [line.split("\t", 1) for line in lines.splitlines() if line]
    if not commits:
        print("Already at the release tag.")
        return
    prs = api_pages(repo, "pulls?state=closed&base=main&per_page=100")
    sections = collect(repo, commits, prs)
    if not sections:
        print("No releasable changes.")
        return
    version = advance(previous, sections)
    body = notes(repo, previous, version, sections)
    if not publish:
        print(version, body, sep="\n")
        return
    today = datetime.datetime.now(datetime.timezone.utc).date()
    entry = f"## {version} - {today}\n\n{body}\n"
    log.write_text(CHANGELOG + entry + old.removeprefix(CHANGELOG))
    Path("VERSION").write_text(version + "\n")
    git("add", "--", "VERSION", "CHANGELOG.md")
    git("diff", "--cached", "--check")
    bot = ("-c", "user.name=github-actions[bot]", "-c",
           "user.email=41898282+github-actions[bot]@users.noreply.github.com")
    git(*bot, "commit", "-m", f"chore(release): {version}")
    tags = [version]
    if name == "trogon":
        tags.append("tools/lint/" + version)
    for tag in tags:
        git(*bot, "tag", "-a", tag, "-m", f"{name} {version}")
    git("push", "--atomic", "origin", "HEAD:refs/heads/main", *["refs/tags/" + tag for tag in tags])
    publish_notes(repo, version, body)
    print("Published", repo, version)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--publish", action="store_true")
    args = parser.parse_args()
    try:
        release(os.environ["GITHUB_REPOSITORY"], args.publish)
    except (ValueError, subprocess.CalledProcessError, OSError) as err:
        print(err, file=sys.stderr)
        sys.exit(1)
