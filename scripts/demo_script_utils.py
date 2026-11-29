"""Shared helpers for local demo-data scripts."""

import json
import os
import re
from pathlib import Path


def load_development_env():
    """Read root .env.development without overriding exported shell values."""
    path = Path.cwd() / ".env.development"
    if not path.is_file():
        return
    for line in path.read_text().splitlines():
        stripped = line.strip()
        if not stripped or stripped.startswith("#") or "=" not in stripped:
            continue
        key, value = stripped.split("=", 1)
        key, value = key.strip(), value.strip()
        if len(value) >= 2 and value[0] == value[-1] and value[0] in "\"'":
            value = value[1:-1]
        os.environ.setdefault(key, value)


def mock_otp_for(mobile):
    """Return the latest OTP in the configured mock outbox for this mobile."""
    path = Path(os.getenv("MOCK_OTP_OUTBOX", "data/mock-otp.jsonl"))
    if not path.is_absolute():
        path = Path.cwd() / path
    digits = re.sub(r"\D", "", mobile)[-10:]
    if not path.is_file():
        raise ValueError(f"mock OTP outbox not found: {path}; set DEMO_OTP manually if using another OTP provider")
    found = None
    for line in path.read_text().splitlines():
        try:
            record = json.loads(line)
        except json.JSONDecodeError:
            continue
        recipient = re.sub(r"\D", "", str(record.get("recipient", "")))[-10:]
        matches = re.findall(r"(?<!\d)\d{6}(?!\d)", str(record.get("message", "")))
        if recipient == digits and matches:
            found = matches[-1]
    if not found:
        raise ValueError(f"no mock OTP found for {mobile} in {path}")
    return found
