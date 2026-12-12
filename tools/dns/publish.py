"""Publish a signed policy on the operator machine. Uses the existing fleet
inventory, trusted SSH host keys and the operator's DPAPI-protected key."""
import argparse
import base64
import concurrent.futures
import ipaddress
import json
import sys
import time
from pathlib import Path

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from cryptography.hazmat.primitives import serialization as ser

PUBLIC = "ew9CeOPwsX4ltFopEIX2Qomj2uVshUAkaAv1ia+ozE4="
DEFAULT = Path(__file__).resolve().parents[2] / "app/mobile/dropocore/dnsmemory/catalog.json"
MIRRORS = {"ru1": "droponevedimka", "fi1": "dropo.fun"}
# Only these exact, stable names can appear in a signed emergency snapshot.
NAMES = ("web.telegram.org", "kws2.web.telegram.org", "kws4-1.web.telegram.org",
         "discord.com", "gateway.discord.gg", "www.youtube.com")


def remote(node, script):
    from fleet import run
    res = run(node, script, private_source=True)
    if res["exit"]:
        raise RuntimeError(node + " operation failed: " + str(res.get("stderr", ""))[:200])
    return res["data"]


def snapshots(node):
    # Never forward user queries. Only operator-selected public DNS names.
    rows = remote(node, """import json,subprocess
out={}
for name in """ + repr(NAMES) + """:
 for q in ['A','AAAA']:
  txt=subprocess.check_output(['dig','@127.0.0.1','-p','5353','+time=2','+tries=1','+noall','+answer',name,q],text=True)
  for line in txt.splitlines():
   f=line.split()
   if len(f)==5 and f[3]==q and int(f[1])>0:out.setdefault(name,[]).append([int(f[1]),f[4]])
print(json.dumps(out))""")
    records = []
    for name, values in rows.items():
        if name not in NAMES:
            raise ValueError("unknown snapshot owner")
        ips = [ipaddress.ip_address(v) for _, v in values]
        if not all(ip.is_global and not ip.is_multicast for ip in ips):
            raise ValueError("non-public address")
        limit = 60 if name.endswith("telegram.org") else 300
        lifetime = min(limit, min(ttl for ttl, _ in values))
        records.append(dict(host=name, region="fr" if node == "lv1" else "fi",
                            ips=[str(x) for x in ips[:16]], lifetime=lifetime))
    return records


def install(node, raw, setup):
    script = (Path(__file__).parent / "install.py.txt").read_text(encoding="utf-8")
    return remote(node, "site=" + repr(MIRRORS[node]) + "\nsetup=" + repr(setup) +
                  "\nraw=" + repr(raw) + "\n" + script)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--infra", required=True, type=Path)
    p.add_argument("--revision", required=True, type=int)
    p.add_argument("--catalog", type=Path, default=DEFAULT)
    p.add_argument("--snapshot", action="store_true")
    p.add_argument("--install", action="store_true")
    p.add_argument("--publish", action="store_true")
    args = p.parse_args()
    sys.path.insert(0, str(args.infra / "infra/scripts"))
    from private_storage import unprotect
    key = Ed25519PrivateKey.from_private_bytes(unprotect(
        (args.infra / ".work/operator/dns-catalog-v1.dpapi").read_bytes()))
    if base64.b64encode(key.public_key().public_bytes(ser.Encoding.Raw, ser.PublicFormat.Raw)).decode() != PUBLIC:
        raise ValueError("unexpected key")
    policy = json.loads(args.catalog.read_bytes())
    if args.revision <= json.loads(DEFAULT.read_bytes())["revision"] or set(policy) != {"purpose","revision","rules"}:
        raise ValueError("expected a new revision and policy only")
    now = int(time.time())
    policy.update(revision=args.revision,issued=now,expires=now+60*86400,records=[])
    if args.snapshot:
        with concurrent.futures.ThreadPoolExecutor(2) as pool:
            for group in pool.map(snapshots, ["lv1","fi1"]):
                for v in group:
                    v["until"] = now + v.pop("lifetime")
                    if v["until"] > time.time():
                        policy["records"].append(v)
    body = json.dumps(policy,sort_keys=True,separators=(",",":")).encode()
    raw = json.dumps(dict(Payload=base64.b64encode(body).decode(),Signature=base64.b64encode(key.sign(body)).decode())).encode()
    import subprocess
    subprocess.run(["go","run","./dnsmemory/cmd/validate"],cwd=DEFAULT.parent.parent,input=raw,check=True)
    print("Validated revision",args.revision,"regional records",len(policy["records"]))
    if args.publish:
        for node in MIRRORS:
            print(node,install(node,raw,args.install))


if __name__ == "__main__":
    main()
