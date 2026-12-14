#!/usr/bin/env python3
"""Sanitize a recorded agent transcript (JSONL of {phase, dir, line}) before it goes into test/fake-agents/fixtures.

Replaces personal paths, empties lists that enumerate the recorder's local skills/plugins/agents,
drops lines produced by the recorder's own hooks, and fails if anything token-like remains.
Usage: scripts/sanitize-fixture.py <in.jsonl> <out.jsonl>
"""
import json
import re
import sys

PATHS = [
    (re.compile(r"/var/folders/[^/\"]+/[^/\"]+/T/"), "/tmp/"),
    (re.compile(r"/private/var/folders/[^/\"]+/[^/\"]+/T/"), "/tmp/"),
    (re.compile(r"/Users/[^/\"]+"), "/home/user"),
]
LOCAL_LISTS = {"tools", "mcp_servers", "slash_commands", "agents", "skills", "plugins", "commands",
               "availableCommands", "models", "availableModels", "output_style", "fast_mode_state"}
DROP_SYSTEM = {"hook_started", "hook_response"}
SECRET = re.compile(r"sk-ant-|oat01|Bearer\s|ya29\.|[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[a-z]{2,}")


def scrub(v):
    if isinstance(v, dict):
        return {k: ([] if k in LOCAL_LISTS and isinstance(x, list) else scrub(x)) for k, x in v.items()}
    if isinstance(v, list):
        return [scrub(x) for x in v]
    if isinstance(v, str):
        for pat, rep in PATHS:
            v = pat.sub(rep, v)
    return v


def main(src, dst):
    out = []
    for raw in open(src, encoding="utf-8"):
        rec = json.loads(raw)
        line = rec["line"]
        if line.get("type") == "system" and line.get("subtype") in DROP_SYSTEM:
            continue
        rec["line"] = scrub(line)
        text = json.dumps(rec, ensure_ascii=False)
        if SECRET.search(text):
            sys.exit(f"secret-like content left in {src}: {SECRET.search(text).group(0)!r}")
        out.append(text)
    with open(dst, "w", encoding="utf-8") as f:
        f.write("\n".join(out) + "\n")


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
