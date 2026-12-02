#!/usr/bin/python3
"""OpenSSH forced command on a public, read-only HTTPS mirror."""
import base64
import fcntl
import json
import os
from pathlib import Path
import sys
import tempfile
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey

PUBLIC = "srJMDymJyUawo+vhKwGiLt5Wk0P+JFjx77weX6teY8Y="
STATE = Path("/var/lib/dropo-address-mirror/data")


def unpack(raw):
    if len(raw) > 2048:
        raise ValueError("document too long")
    env = json.loads(raw)
    body = base64.b64decode(env["Payload"], validate=True)
    Ed25519PublicKey.from_public_bytes(base64.b64decode(PUBLIC)).verify(
        base64.b64decode(env["Signature"], validate=True), body)
    record = json.loads(body)
    if record["purpose"] != "dropo-regions-v1" or type(record["revision"]) != int or record["revision"] < 1:
        raise ValueError("bad regional payload")
    return record


if __name__ == "__main__":
    if os.environ.get("SSH_ORIGINAL_COMMAND") != "publish":
        raise SystemExit(1)
    raw = sys.stdin.buffer.read(2049)
    incoming = unpack(raw)
    path = STATE / "current.json"
    with (STATE / "lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        if path.exists():
            old = unpack(path.read_bytes())
            if old["revision"] > incoming["revision"] or old["revision"] == incoming["revision"] and old != incoming:
                raise SystemExit("Refused rollback")
        with tempfile.NamedTemporaryFile(dir=STATE, delete=False) as tmp:
            tmp.write(raw)
            tmp.flush()
            os.fchmod(tmp.fileno(), 0o644)
            os.fsync(tmp.fileno())
        os.replace(tmp.name, path)
        print("Mirror revision", incoming["revision"])
