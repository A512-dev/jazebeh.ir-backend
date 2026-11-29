#!/usr/bin/env python3
"""Create N bundles for an authenticated demo customer."""

import argparse
import json
import os
import sys
import urllib.error
import urllib.request
from demo_script_utils import load_development_env


def main():
    load_development_env()
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("count", type=int, help="number of bundles to create")
    parser.add_argument("--base-url", default=os.getenv("API_BASE_URL", "http://localhost:8080"))
    parser.add_argument("--token", default=os.getenv("DEMO_ACCESS_TOKEN"))
    parser.add_argument("--customer-name", default=os.getenv("DEMO_COMPANY_NAME", "Demo Agency"))
    args = parser.parse_args()
    if not args.token:
        parser.error("set DEMO_ACCESS_TOKEN or pass --token from create_demo_user.py")
    if not 1 <= args.count <= 500:
        parser.error("count must be between 1 and 500")
    for index in range(1, args.count + 1):
        payload = {
            "title": f"{args.customer_name} demo bundle {index:02d}",
            "objective": f"Demo objective {index:02d}",
            "target_audience_persona": f"Demo audience for {args.customer_name}",
            "description": "Generated demo bundle",
            "target_customer_name": args.customer_name,
            "job_category": "Demo", "job": "Demo",
        }
        req = urllib.request.Request(args.base_url.rstrip("/") + "/api/v1/bundles",
                                     data=json.dumps(payload).encode(),
                                     headers={"Content-Type": "application/json", "Authorization": f"Bearer {args.token}"})
        try:
            with urllib.request.urlopen(req) as response:
                result = json.loads(response.read())
        except urllib.error.HTTPError as exc:
            raise RuntimeError(f"bundle {index} failed: HTTP {exc.code}: {exc.read().decode(errors='replace')}") from exc
        print(f"{index}/{args.count}: bundle id={result['data']['id']}")


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, KeyError, ValueError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        sys.exit(1)
