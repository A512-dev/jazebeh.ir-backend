#!/usr/bin/env python3
"""Create and verify a demo marketing-agency customer through the API."""

import json
import os
import sys
import urllib.error
import urllib.request
from demo_script_utils import load_development_env, mock_otp_for


def post(url, payload):
    request = urllib.request.Request(url, data=json.dumps(payload).encode(), headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(request) as response:
            return json.loads(response.read())
    except urllib.error.HTTPError as exc:
        raise RuntimeError(f"HTTP {exc.code}: {exc.read().decode(errors='replace')}") from exc


def main():
    load_development_env()
    env = os.environ
    required = ["DEMO_EMAIL", "DEMO_MOBILE", "DEMO_COMPANY_NAME", "DEMO_NATIONAL_ID",
                "DEMO_COMPANY_PHONE", "DEMO_COMPANY_ADDRESS", "DEMO_POSTAL_CODE",
                "DEMO_SHEBA_NUMBER"]
    missing = [key for key in required if not env.get(key)]
    if missing:
        raise ValueError("missing environment variables: " + ", ".join(missing))
    base = env.get("API_BASE_URL", "http://localhost:8080").rstrip("/")
    password = env.get("DEMO_PASSWORD", "Demo1234!")
    signup = post(base + "/api/v1/auth/signup", {
        "account_type": "marketing_agency", "company_name": env["DEMO_COMPANY_NAME"],
        "national_id": env["DEMO_NATIONAL_ID"], "company_phone": env["DEMO_COMPANY_PHONE"],
        "company_address": env["DEMO_COMPANY_ADDRESS"], "postal_code": env["DEMO_POSTAL_CODE"],
        "sheba_number": env["DEMO_SHEBA_NUMBER"],
        "representative_first_name": env.get("DEMO_FIRST_NAME", "Demo"),
        "representative_last_name": env.get("DEMO_LAST_NAME", "Agency"),
        "representative_mobile": env["DEMO_MOBILE"], "email": env["DEMO_EMAIL"],
        "password": password, "confirm_password": password,
    })["data"]["customer_id"]
    otp = env.get("DEMO_OTP") or env.get("MOCK_OTP_CODE") or (
        "123456" if env.get("EXTERNAL_SERVICES_MODE", "mock").lower() == "mock"
        else mock_otp_for(env["DEMO_MOBILE"])
    )
    verified = post(base + "/api/v1/auth/verify", {
        "customer_id": signup, "otp_code": otp, "otp_type": "mobile",
    })["data"]
    print(json.dumps({"customer_id": signup, "account_type": "marketing_agency",
                      "email": env["DEMO_EMAIL"],
                      "access_token": verified["access_token"]}, indent=2))


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, KeyError, ValueError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        sys.exit(1)
