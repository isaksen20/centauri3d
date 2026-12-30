#!/usr/bin/env python3
"""Sign the exact manifest bytes with the Centauri3D release key."""

import argparse
import base64
import json
from pathlib import Path
import subprocess

PUBLIC_KEY = Path(__file__).resolve().parent.parent / "internal/updates/release-key.pem"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("manifest", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--key", required=True, type=Path)
    args = parser.parse_args()

    public_key = subprocess.check_output(["openssl", "pkey", "-pubout", "-in", args.key])
    if public_key != PUBLIC_KEY.read_bytes():
        raise SystemExit("Signeringsnøkkelen samsvarer ikke med Centauri3Ds offentlige nøkkel.")
    manifest = args.manifest.read_bytes()
    if len(manifest) > 32 * 1024:
        raise SystemExit("Oppdateringslisten er for stor.")
    json.loads(manifest)
    signature = subprocess.check_output([
        "openssl", "pkeyutl", "-sign", "-rawin", "-inkey", args.key, "-in", args.manifest,
    ])
    signed = {
        "manifest": base64.b64encode(manifest).decode("ascii"),
        "signature": base64.b64encode(signature).decode("ascii"),
    }
    args.output.write_text(json.dumps(signed, indent=2) + "\n")


if __name__ == "__main__":
    main()
