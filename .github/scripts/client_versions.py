"""Print a Markdown report when Mainspring presents an older Codex or Claude
Code than the latest release, and nothing when it's current.

Run by .github/workflows/client-versions.yml. Reads the versions from the Go
sources, the latest Codex release and its bundled model catalog from GitHub,
and the latest Claude Code from npm.
"""
import json
import re
import subprocess
import urllib.request


def source_const(path, name):
    text = open(path, encoding="utf-8").read()
    m = re.search(rf'\b{name}\s*=\s*"([0-9][0-9.]*)"', text)
    if not m:
        raise SystemExit(f"{name} not found in {path}")
    return m.group(1)


def ver(v):
    return tuple(int(x) for x in re.findall(r"\d+", v)[:3])


def gh_json(*args):
    return json.loads(subprocess.run(["gh", *args], check=True, capture_output=True, text=True).stdout)


def gh_raw(path):
    return subprocess.run(["gh", "api", path, "-H", "Accept: application/vnd.github.raw"],
                          check=True, capture_output=True, text=True).stdout


codex_have = source_const("internal/provider/codex/sanitize.go", "ClientVersion")
claude_have = source_const("internal/provider/claude/identity.go", "cliVersion")

release = gh_json("api", "repos/openai/codex/releases/latest")
codex_tag = release["tag_name"]
codex_latest = codex_tag.removeprefix("rust-v")
catalog = json.loads(gh_raw(f"repos/openai/codex/contents/codex-rs/models-manager/models.json?ref={codex_tag}"))
hidden = [
    (m["slug"], m["minimal_client_version"])
    for m in catalog.get("models", [])
    if m.get("visibility") != "hide" and m.get("minimal_client_version")
    and ver(m["minimal_client_version"]) > ver(codex_have)
]

with urllib.request.urlopen("https://registry.npmjs.org/@anthropic-ai/claude-code/latest", timeout=30) as r:
    claude_latest = json.load(r)["version"]

lines = []
if ver(codex_latest) > ver(codex_have):
    lines.append(f"## Codex: Mainspring presents {codex_have}, the latest is [{codex_latest}]({release['html_url']})\n")
    if hidden:
        lines.append("Codex doesn't list these models to Mainspring until it presents a newer version:\n")
        lines += [f"- `{slug}` needs {need}" for slug, need in hidden]
        lines.append("")
    else:
        lines.append("No model needs the newer version yet.\n")
if ver(claude_latest) > ver(claude_have):
    lines.append(f"## Claude Code: Mainspring presents {claude_have}, the latest is {claude_latest}\n")
if lines:
    lines.append("Update the identity (version, headers, request shape) to the new release, not only the version string.")
    print("\n".join(lines))
