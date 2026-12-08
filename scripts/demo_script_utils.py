"""Shared helpers for local demo-data scripts."""

import json
import os
import re
import time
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


def mock_outbox_path():
    return Path(os.getenv("MOCK_OTP_OUTBOX", "data/mock-otp.jsonl"))


def mock_outbox_position():
    """Capture the outbox position before signup to exclude old messages."""
    try:
        stat = mock_outbox_path().stat()
        return stat.st_ino, stat.st_size
    except FileNotFoundError:
        return None, 0


def mock_otp_for(mobile, position, timeout=30):
    """Wait for a new mock OTP for this mobile after the captured position."""
    path = mock_outbox_path()
    inode, offset = position
    digits = re.sub(r"\D", "", mobile)[-10:]
    deadline = time.monotonic() + timeout
    while True:
        try:
            with path.open("rb") as outbox:
                stat = os.fstat(outbox.fileno())
                start = offset if inode == stat.st_ino and stat.st_size >= offset else 0
                outbox.seek(start)
                data = outbox.read().decode("utf-8", errors="replace")
            found = None
            for line in data.splitlines():
                try:
                    record = json.loads(line)
                except json.JSONDecodeError:
                    continue
                recipient = re.sub(r"\D", "", str(record.get("recipient", "")))[-10:]
                matches = re.findall(r"(?<!\d)\d{6}(?!\d)", str(record.get("message", "")))
                if recipient == digits and matches:
                    found = matches[-1]
            if found:
                return found
        except FileNotFoundError:
            pass
        if time.monotonic() >= deadline:
            raise ValueError(f"no new mock OTP found for {mobile} in {path}; set DEMO_OTP if using another OTP provider")
        time.sleep(0.1)
