"""Release Drafter style PR selection with a tracked changelog and atomic Go tags.

main only accepts changes through pull requests, so a release is a PR from
release/<version> that the job merges with a merge commit. The tags go on that
merge commit, which keeps `git describe --first-parent` working on main.
"""

import argparse
import datetime
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time

MODULES = {
    "trogon", "mixer", "diagnostics", "effects", "text",
    "agents", "animation", "assets", "audio3d", "characters", "core", "editor",
    "gameui", "navigation", "physics", "playtest", "procedural", "render", "worlds",
}
VERSION = re.compile(r"v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-(alpha|beta|rc)\.([1-9]\d*))?", re.ASCII)
CATEGORIES = ("Breaking changes", "Added", "Fixed", "Performance", "Dependencies", "Changed")
CHANGELOG = "# Changelog\n\n"
BOT = "github-actions[bot]"
BOT_EMAIL = "41898282+github-actions[bot]@users.noreply.github.com"
RELEASE_TITLE = re.compile(r"chore\(release\): v\d", re.ASCII)


class GitHubError(RuntimeError):
    pass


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
                if RELEASE_TITLE.match(pr["title"]):
                    # The release PR itself, e.g. after a manual retag.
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


def github(repo, method, endpoint, **fields):
    """One REST call. Raises GitHubError with GitHub's message on failure."""
    args = ["gh", "api", "-X", method, f"repos/{repo}/{endpoint}"]
    for key, value in fields.items():
        args += ["-f", f"{key}={value}"]
    proc = subprocess.run(args, capture_output=True, text=True)
    if proc.returncode:
        try:
            message = json.loads(proc.stdout)["message"]
        except (ValueError, KeyError, TypeError):
            message = (proc.stdout + proc.stderr).strip()
        raise GitHubError(f"{method} {endpoint}: {message}")
    return json.loads(proc.stdout) if proc.stdout.strip() else None


def publish_notes(repo, version, body):
    args = ["gh", "release", "create", version, "--repo", repo, "--verify-tag",
            "--title", version, "--notes-file", "-"]
    if "-" in version:
        args.append("--prerelease")
    subprocess.run(args, input=body, text=True, check=True)


def subject(rev):
    return git("show", "-s", "--format=%s", rev + "^{commit}")


def parents(rev):
    return git("rev-list", "--parents", "-n", "1", rev).split()[1:]


def is_release(rev, version):
    # Old releases are direct commits; new ones are the merge of the release PR.
    title = f"chore(release): {version}"
    if subject(rev) == title:
        return True
    above = parents(rev)
    return len(above) == 2 and subject(above[1]) == title


def recover(repo, previous, changelog):
    # A failed Releases API call must never cause a second bump on retry.
    if not is_release(previous, previous):
        return
    if any(r["tag_name"] == previous for r in api_pages(repo, "releases?per_page=100")):
        return
    first = changelog.removeprefix(CHANGELOG).split("\n## ", 1)[0]
    if not first.startswith(f"## {previous} "):
        raise ValueError("cannot recover release from the current changelog")
    publish_notes(repo, previous, first.split("\n\n", 1)[1].strip() + "\n")


def tag_names(name, version):
    return [version] + (["tools/lint/" + version] if name == "trogon" else [])


def push_tags(name, version, commit):
    tags = tag_names(name, version)
    for tag in tags:
        git("-c", f"user.name={BOT}", "-c", f"user.email={BOT_EMAIL}",
            "tag", "-a", tag, "-m", f"{name} {version}", commit)
    git("push", "--atomic", "origin", *["refs/tags/" + tag for tag in tags])


def finish_merged(name, version, last):
    """Tag a release PR that was merged by a run that stopped before tagging."""
    lines = git("log", "--first-parent", "--format=%H", f"{last}..HEAD").splitlines()
    for sha in lines:
        above = parents(sha)
        if len(above) != 2 or subject(above[1]) != f"chore(release): {version}":
            continue
        if git("show", f"{sha}:VERSION").strip() != version:
            continue
        if parents(above[1]) != [above[0]]:
            raise ValueError(
                f"release merge {sha[:12]} for {version} landed on {above[0][:12]}, not on the "
                "commit it was prepared from; check its changelog and tag it by hand")
        print(f"Tagging {version} on the merged release PR {sha[:12]}")
        push_tags(name, version, sha)
        return True
    return False


def remote_main():
    return output("git", "ls-remote", "origin", "refs/heads/main").split()[0]


def remote_branch(branch):
    found = output("git", "ls-remote", "origin", "refs/heads/" + branch)
    return found.split()[0] if found else None


def delete_branch(branch):
    if remote_branch(branch):
        git("push", "origin", "--delete", "refs/heads/" + branch)


def clear_stale(repo, branch, version):
    """Close what an earlier, interrupted run left behind for this version."""
    owner = repo.split("/")[0]
    for pr in github(repo, "GET", f"pulls?state=open&head={owner}:{branch}") or []:
        if pr["user"]["login"] != BOT:
            raise ValueError(f"release PR #{pr['number']} by {pr['user']['login']} is open; "
                             "merge or close it first")
        print(f"Closing the stale release PR #{pr['number']}")
        github(repo, "PATCH", f"pulls/{pr['number']}", state="closed")
    tip = remote_branch(branch)
    if not tip:
        return
    git("fetch", "--quiet", "origin", "refs/heads/" + branch)
    if (git("show", "-s", "--format=%ae%x09%s", "FETCH_HEAD")
            != f"{BOT_EMAIL}\tchore(release): {version}"):
        raise ValueError(f"branch {branch} exists and was not made by the release job; remove it first")
    print(f"Deleting the stale branch {branch}")
    git("push", "origin", "--delete", "refs/heads/" + branch)


def wait_mergeable(repo, number, tries=20, pause=3):
    # GitHub computes mergeability after the PR opens; merging earlier can fail.
    for _ in range(tries):
        try:
            if github(repo, "GET", f"pulls/{number}").get("mergeable") is not None:
                return
        except GitHubError:
            pass
        time.sleep(pause)


def open_and_merge(repo, branch, version, head, commit):
    try:
        pr = github(repo, "POST", "pulls", title=f"chore(release): {version}", head=branch,
                    base="main", body=f"Release {version}. Opened and merged by the release job "
                    "in CI; the tags go on the merge commit.")
    except GitHubError as err:
        delete_branch(branch)
        raise ValueError(
            f"could not open the release PR ({err}). The job token needs pull-requests: write "
            "and the repository must allow GitHub Actions to create pull requests.") from None
    number = pr["number"]
    print(f"Opened release PR #{number}")
    def withdraw():
        try:
            github(repo, "PATCH", f"pulls/{number}", state="closed")
        finally:
            delete_branch(branch)

    wait_mergeable(repo, number)
    if remote_main() != head:
        withdraw()
        print(f"main advanced; closed release PR #{number} and left the release to the newer run")
        return None
    try:
        merged = github(repo, "PUT", f"pulls/{number}/merge", merge_method="merge", sha=commit)
    except GitHubError as err:
        withdraw()
        raise ValueError(f"release PR #{number} was not merged ({err}); closed it and deleted "
                         f"{branch}. Nothing was tagged.") from None
    print(f"Merged release PR #{number}")
    return merged["sha"]


def release(repo, publish):
    owner, name = repo.split("/")
    if owner.lower() != "trogonengine" or name not in MODULES:
        raise ValueError("unexpected release repository")
    if git("status", "--porcelain"):
        raise ValueError("use a clean checkout")
    head = git("rev-parse", "HEAD")
    if publish and remote_main() != head:
        print("main advanced; leave this release to the newer run")
        return
    previous = Path("VERSION").read_text().strip()
    last = git("describe", "--tags", "--first-parent", "--match", "v[0-9]*", "--abbrev=0")
    if publish and VERSION.fullmatch(previous) and last != previous:
        if finish_merged(name, previous, last):
            last = previous
    if not VERSION.fullmatch(previous) or last != previous:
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
    git("-c", f"user.name={BOT}", "-c", f"user.email={BOT_EMAIL}",
        "commit", "-m", f"chore(release): {version}")
    commit = git("rev-parse", "HEAD")
    branch = "release/" + version
    clear_stale(repo, branch, version)
    for tag in tag_names(name, version):
        # Fail before touching main when a tag is already taken.
        if output("git", "ls-remote", "origin", "refs/tags/" + tag):
            raise ValueError(f"tag {tag} already exists on origin")
    git("push", "origin", f"{commit}:refs/heads/{branch}")
    merge = open_and_merge(repo, branch, version, head, commit)
    if merge is None:
        return
    git("fetch", "--quiet", "origin", "refs/heads/main")
    if parents(merge) != [head, commit]:
        delete_branch(branch)
        raise ValueError(f"merge {merge[:12]} is not the release PR merged onto {head[:12]}; "
                         "nothing was tagged")
    delete_branch(branch)
    push_tags(name, version, merge)
    publish_notes(repo, version, body)
    print("Published", repo, version)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--publish", action="store_true")
    args = parser.parse_args()
    try:
        release(os.environ["GITHUB_REPOSITORY"], args.publish)
    except (ValueError, GitHubError, subprocess.CalledProcessError, OSError) as err:
        print(err, file=sys.stderr)
        sys.exit(1)
