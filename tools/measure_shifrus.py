"""Verify a complete Shifrus hosts block against desktop/shield_rules.go.

    python3 tools/measure_shifrus.py path/to/hosts-copy
    python3 tools/measure_shifrus.py /etc/hosts --resolve

The default is offline and read-only. Only use --resolve on a test Mac
with all rules enabled. The system resolver may send external DNS queries.
"""
import argparse
from collections import Counter
import hashlib
from pathlib import Path
import re
import socket
import sys


def rules():
    source = Path(__file__).resolve().parents[1] / "desktop/shield_rules.go"
    body = source.read_text(encoding="utf-8").split("var shieldRules = []shieldRule{", 1)
    if len(body) != 2 or not body[1].rstrip().endswith("}"):
        raise ValueError("Unrecognized shield rules")
    domains = {}
    for line in body[1].rstrip()[:-1].splitlines():
        line = line.strip()
        if not line or line.startswith("//"):
            continue
        row = re.fullmatch(r'\{"([a-z0-9.-]+)",\s*"([a-z]+)"\},', line)
        if not row or row[1] in domains:
            raise ValueError("Invalid or duplicate shield rule")
        domains[row[1]] = row[2]
    if not domains:
        raise ValueError("No rules found")
    return domains


def check_block(raw, domains):
    payload = "".join(f"0.0.0.0 {host}\r\n:: {host}\r\n" for host in sorted(domains)).encode()
    digest = hashlib.sha256(payload).hexdigest().encode()
    tag = b"# Shifrus tracking filter"
    block = (b"\r\n" + tag + b" begin v1 " + digest + b"\r\n" +
             payload + tag + b" end v1\r\n")
    if len(raw) > 1024 * 1024 or b"\x00" in raw or raw.count(tag) != 2 or block not in raw:
        raise ValueError("Expected one intact Shifrus block with every IPv4 and IPv6 rule")
    for line in raw.replace(block, b"\n").splitlines():
        for alias in line.partition(b"#")[0].lower().split()[1:]:
            if alias.rstrip(b".").decode("ascii", "replace") in domains:
                raise ValueError("Rule also defined outside the Shifrus block")


def resolve(domains):
    checks = [(socket.AF_INET, {"0.0.0.0"}), (socket.AF_INET6, {"::"}),
              (socket.AF_UNSPEC, {"0.0.0.0", "::"})]
    for host in domains:
        for family, allowed in checks:
            rows = socket.getaddrinfo(host, 443, family, socket.SOCK_STREAM)
            addresses = {row[4][0] for row in rows}
            if not addresses or not addresses <= allowed:
                raise ValueError(f"Unexpected resolution for {host} ({family.name})")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("hosts", type=Path)
    parser.add_argument("--resolve", action="store_true", help="Use the system resolver (may send DNS queries)")
    args = parser.parse_args()
    try:
        domains = rules()
        raw = args.hosts.read_bytes()
        check_block(raw, domains)
        print("Verified IPv4 and IPv6 rules:", len(domains), dict(Counter(domains.values())))
        if args.resolve:
            if sys.platform != "darwin" or not args.hosts.samefile("/etc/hosts"):
                parser.error("--resolve requires the live macOS hosts file")
            resolve(domains)
            if args.hosts.read_bytes() != raw:
                raise ValueError("Hosts file changed during checks")
            print("System resolver checks passed")
    except (OSError, ValueError) as error:
        parser.error(str(error))


if __name__ == "__main__":
    main()
