#!/usr/bin/python3
"""Publish both direct regional IPv4 endpoints, or retry the current revision."""
import argparse
import base64
import fcntl
import ipaddress
import json
import os
from pathlib import Path
import socket
import ssl
import subprocess
import tempfile
from cryptography.hazmat.primitives.serialization import load_pem_private_key

STATE = Path("/var/lib/dropo-address-publisher")
NAMES = {"fr": "lv1.dropo.fun", "fi": "fi1.dropo.fun"}


def check(region, value):
    ip = ipaddress.IPv4Address(value)
    if not ip.is_global or ip.is_multicast or ip.is_reserved:
        raise ValueError("public unicast IPv4 required")
    tls = ssl.create_default_context()
    tls.set_alpn_protocols(["h2"])
    with socket.create_connection((str(ip), 2446), timeout=6) as conn:
        with tls.wrap_socket(conn, server_hostname=NAMES[region]) as session:
            if session.selected_alpn_protocol() != "h2":
                raise ValueError("regional TLS endpoint did not negotiate h2")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--fr")
    parser.add_argument("--fi")
    args = parser.parse_args()
    os.umask(0o077)
    current = STATE / "current.json"
    with (STATE / "lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        previous = {}
        if current.exists():
            previous = json.loads(base64.b64decode(json.loads(current.read_bytes())["Payload"]))
        values = {k: getattr(args, k) or previous.get(k) for k in NAMES}
        if None in values.values() or values["fr"] == values["fi"]:
            parser.error("supply distinct --fr and --fi on first use")
        changed = [k for k, v in values.items() if v != previous.get(k)]
        if changed:
            for region in changed:
                check(region, values[region])
            revision = previous.get("revision", 0) + 1
            payload = json.dumps(dict(purpose="dropo-regions-v1", revision=revision, **values),
                                 sort_keys=True, separators=(",", ":")).encode()
            key = load_pem_private_key((STATE / "signing.pem").read_bytes(), password=None)
            envelope = {"Payload": base64.b64encode(payload).decode(),
                        "Signature": base64.b64encode(key.sign(payload)).decode()}
            with tempfile.NamedTemporaryFile(dir=STATE, delete=False) as tmp:
                tmp.write(json.dumps(envelope).encode())
                tmp.flush()
                os.fsync(tmp.fileno())
            os.replace(tmp.name, current)
        failed = []
        for mirror in ("ru", "fi"):
            try:
                subprocess.run(["ssh", "-F", str(STATE / "ssh_config"), mirror, "publish"],
                               input=current.read_bytes(), check=True, timeout=15)
            except (OSError, subprocess.SubprocessError):
                failed.append(mirror)
        if failed:
            raise SystemExit("Retry without arguments for mirrors: " + ", ".join(failed))
        print("Published revision", previous.get("revision", 0) + bool(changed), values)


if __name__ == "__main__":
    main()
