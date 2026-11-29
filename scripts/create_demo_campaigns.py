#!/usr/bin/env python3
"""Create one demo marketing agency with bundles and draft campaigns."""

import argparse
import json
import os
import sys
import urllib.error
import urllib.request
from demo_script_utils import load_development_env, mock_otp_for


def request_json(base_url, path, payload, token=None):
    request = urllib.request.Request(
        base_url.rstrip("/") + path,
        data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json", **({"Authorization": f"Bearer {token}"} if token else {})},
    )
    try:
        with urllib.request.urlopen(request) as response:
            result = json.loads(response.read())
            if response.status >= 300:
                raise RuntimeError(f"HTTP {response.status}: {result}")
            return result
    except urllib.error.HTTPError as exc:
        raise RuntimeError(f"HTTP {exc.code}: {exc.read().decode(errors='replace')}") from exc


def main():
    load_development_env()
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base-url", default=os.getenv("API_BASE_URL", "http://localhost:8080"))
    parser.add_argument("--bundles", type=int, default=int(os.getenv("DEMO_BUNDLE_COUNT", "5")))
    parser.add_argument("--count", type=int, default=50)
    parser.add_argument("--dry-run", action="store_true")
    args = parser.parse_args()
    env = os.environ
    required = ["DEMO_EMAIL", "DEMO_MOBILE", "DEMO_COMPANY_NAME", "DEMO_NATIONAL_ID",
                "DEMO_COMPANY_PHONE", "DEMO_COMPANY_ADDRESS", "DEMO_POSTAL_CODE",
                "DEMO_SHEBA_NUMBER", "DEMO_LEVEL1", "DEMO_LEVEL2",
                "DEMO_LEVEL3", "DEMO_TAG"]
    missing = [name for name in required if not env.get(name)]
    if missing:
        parser.error("missing environment variables: " + ", ".join(missing))
    if not 1 <= args.bundles <= 100 or not 1 <= args.count <= 500:
        parser.error("--bundles must be 1..100 and --count must be 1..500")
    password = env.get("DEMO_PASSWORD", "Demo1234!")
    if args.dry_run:
        print(f"Would create one marketing_agency customer, {args.bundles} bundles, and {args.count} campaigns.")
        return

    signup = request_json(args.base_url, "/api/v1/auth/signup", {
        "account_type": "marketing_agency",
        "company_name": env["DEMO_COMPANY_NAME"], "national_id": env["DEMO_NATIONAL_ID"],
        "company_phone": env["DEMO_COMPANY_PHONE"], "company_address": env["DEMO_COMPANY_ADDRESS"],
        "postal_code": env["DEMO_POSTAL_CODE"], "sheba_number": env["DEMO_SHEBA_NUMBER"],
        "representative_first_name": env.get("DEMO_FIRST_NAME", "Demo"),
        "representative_last_name": env.get("DEMO_LAST_NAME", "Agency"),
        "representative_mobile": env["DEMO_MOBILE"], "email": env["DEMO_EMAIL"],
        "password": password, "confirm_password": password,
    })["data"]["customer_id"]
    otp = env.get("DEMO_OTP") or env.get("MOCK_OTP_CODE") or (
        "123456" if env.get("EXTERNAL_SERVICES_MODE", "mock").lower() == "mock"
        else mock_otp_for(env["DEMO_MOBILE"])
    )
    auth = request_json(args.base_url, "/api/v1/auth/verify", {
        "customer_id": signup, "otp_code": otp, "otp_type": "mobile",
    })["data"]
    token = auth["access_token"]
    bundle_ids = []
    for i in range(1, args.bundles + 1):
        response = request_json(args.base_url, "/api/v1/bundles", {
            "title": f"Demo bundle {i:02d}",
            "objective": f"Demo campaign objective {i:02d}",
            "target_audience_persona": f"Audience for {env['DEMO_LEVEL1']} / {env['DEMO_LEVEL2']}",
            "description": "Generated demo bundle", "job_category": "Demo", "job": "Demo",
        }, token)
        bundle_ids.append(response["data"]["id"])
        print(f"bundle {i}/{args.bundles}: id={bundle_ids[-1]}")
    for i in range(1, args.count + 1):
        response = request_json(args.base_url, "/api/v1/campaigns", {
            "title": f"Demo campaign {i:02d}", "bundle_id": bundle_ids[(i - 1) % len(bundle_ids)],
            "phase": "execution", "audience_targeting_method": "standard",
            "level1": env["DEMO_LEVEL1"], "level2s": [env["DEMO_LEVEL2"]],
            "level3s": [env["DEMO_LEVEL3"]], "tags": [env["DEMO_TAG"]],
            "platform": "sms", "content": f"Demo message {i:02d}",
        }, token)
        print(f"campaign {i}/{args.count}: id={response['data'].get('id')}")
    print(f"Created agency customer id={signup}, {len(bundle_ids)} bundles, {args.count} campaigns.")


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, KeyError, ValueError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        sys.exit(1)
