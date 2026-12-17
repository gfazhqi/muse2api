#!/usr/bin/env python3
"""Import farmed muse.ai cookie jars into a running muse2api instance.

Usage:
  python3 scripts/import_farm.py --jsonl /home/ubuntu/work/muse-farm/accounts.jsonl \
      --base http://127.0.0.1:18610 [--dry-run] [--label-prefix farm]

Reads credentials from the sibling .env (MUSE2API_ADMIN_USERNAME/PASSWORD).
Only records that carry hatch_sess are importable: hatch_sess + hatch_vml are
the essential cookies the protocol driver needs, anything else is upstream
tracking noise. Records without hatch_sess are listed as 'not importable'.
"""
from __future__ import annotations

import argparse
import http.cookiejar
import json
import pathlib
import sys
import urllib.error
import urllib.request

ESSENTIAL = ("hatch_sess", "hatch_vml")
KEEP_PREFIXES = ("hatch_",)
KEEP_DOMAINS = ("muse.ai",)


def read_env(path: pathlib.Path) -> dict[str, str]:
    out: dict[str, str] = {}
    for line in path.read_text().splitlines():
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, value = line.split("=", 1)
        out[key.strip()] = value.strip()
    return out


def pick_cookies(cookies: list[dict]) -> dict[str, str]:
    """Flatten one exported jar into name->value, muse.ai cookies first."""
    picked: dict[str, str] = {}

    def wanted(cookie: dict) -> bool:
        domain = str(cookie.get("domain", "")).lstrip(".")
        name = str(cookie.get("name", ""))
        if not name or not cookie.get("value"):
            return False
        return any(domain.endswith(d) for d in KEEP_DOMAINS) and (
            name.startswith(KEEP_PREFIXES) or domain.endswith("muse.ai")
        )

    for cookie in cookies:  # muse.ai-domain cookies win over third-party copies
        if wanted(cookie):
            picked.setdefault(cookie["name"], cookie["value"])
    return picked


def post_json(opener, base: str, path: str, payload: dict, cookie_header: str | None = None):
    data = json.dumps(payload).encode()
    req = urllib.request.Request(base + path, data=data, method="POST")
    req.add_header("Content-Type", "application/json")
    if cookie_header:
        req.add_header("Cookie", cookie_header)
    with opener.open(req, timeout=30) as resp:
        return resp.status, json.loads(resp.read() or b"{}")


class CookieSession(urllib.request.HTTPCookieProcessor):
    pass


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--jsonl", required=True)
    ap.add_argument("--base", default="http://127.0.0.1:18610")
    ap.add_argument("--env", default=str(pathlib.Path(__file__).resolve().parents[1] / ".env"))
    ap.add_argument("--label-prefix", default="farm")
    ap.add_argument("--limit", type=int, default=0)
    ap.add_argument("--dry-run", action="store_true")
    args = ap.parse_args()

    env = read_env(pathlib.Path(args.env))
    jar = http.cookiejar.CookieJar()
    opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))

    records = [json.loads(line) for line in pathlib.Path(args.jsonl).read_text().splitlines() if line.strip()]
    usable = [(i, r) for i, r in enumerate(records) if "hatch_sess" in {c["name"] for c in r.get("cookies", [])}]
    skipped_no_sess = [r["email"] for r in records if r not in [u[1] for u in usable]]
    print(f"records={len(records)} importable={len(usable)} without_hatch_sess={len(skipped_no_sess)}")
    if args.limit:
        usable = usable[: args.limit]
    if args.dry_run or not usable:
        for i, r in usable:
            print(f"  dry-run {i} {r['email']} cookies={len(pick_cookies(r['cookies']))}")
        return 0

    status, body = post_json(
        opener, args.base, "/admin/login",
        {"username": env.get("MUSE2API_ADMIN_USERNAME", "admin"), "password": env["MUSE2API_ADMIN_PASSWORD"]},
    )
    if status != 200:
        print(f"admin login failed: {status} {body}", file=sys.stderr)
        return 1

    added = skipped = failed = 0
    for i, record in enumerate(records):
        if record not in [u[1] for u in usable]:
            continue
        cookies = pick_cookies(record["cookies"])
        missing = [name for name in ESSENTIAL if not cookies.get(name)]
        label = f"{args.label_prefix}-{i:02d}-{record['email'].split('@')[0][:12]}"
        try:
            status, body = post_json(opener, args.base, "/admin/accounts",
                                     {"label": label, "cookies": cookies, "skip_existing": True})
        except urllib.error.HTTPError as err:
            print(f"  {label}: HTTP {err.code} {err.read()[:200]!r}")
            failed += 1
            continue
        if status in (200, 201):
            added += body.get("count", 0)
            skipped += body.get("skipped_count", 0)
            flag = "NEW" if body.get("count") else "SKIP"
            print(f"  {flag} {label} cookies={len(cookies)} missing={missing or '-'} auto_check={body.get('auto_check')}")
        else:
            failed += 1
            print(f"  {label}: {status} {body}")
    print(f"imported={added} skipped_existing={skipped} failed={failed}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
