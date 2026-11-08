"""Regenerate the embedded name catalog from an explicitly selected Go SDK (no rules copied)."""

import argparse
import hashlib
from pathlib import Path
import zipfile


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--goroot", type=Path, required=True)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    with zipfile.ZipFile(args.goroot / "lib/time/zoneinfo.zip") as archive:
        names = sorted(name for name in archive.namelist() if not name.endswith("/"))
    if "UTC" not in names or "Asia/Seoul" not in names or "Local" in names:
        raise SystemExit("unexpected timezone catalog")
    if any(".." in name.split("/") or "\\" in name or name.startswith("/") for name in names):
        raise SystemExit("unsafe timezone name")
    data = ("\n" + "\n".join(names) + "\n").encode("utf-8")
    target = Path(__file__).resolve().parents[1] / "internal/modules/tradingrecord/internal/domain/book/iana_names.txt"
    if args.check:
        if target.read_bytes() != data:
            raise SystemExit("timezone catalog differs from the selected Go SDK")
    else:
        target.write_bytes(data)
    print(f"{len(names)} names; SHA-256 {hashlib.sha256(data).hexdigest()}")


if __name__ == "__main__":
    main()
