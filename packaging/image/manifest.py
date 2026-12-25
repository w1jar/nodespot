#!/usr/bin/env python3
"""The Raspberry Pi Imager side of the SD card image (docs/IMAGE.md).

  manifest.py base OS_LIST
      print the official Raspberry Pi OS Lite (64-bit) image of Raspberry Pi's
      own list as shell variables, for build.sh
  manifest.py write OS_LIST IMAGE_JSON IMAGE_URL [--test] OUT
      write the repository file Imager reads: our image, and the boards it runs
      on as Raspberry Pi describes them
"""
import datetime
import json
import re
import shlex
import sys

BASE = "Raspberry Pi OS Lite (64-bit)"
SITE = "https://w1jar.github.io/nodespot"


def entries(items):
    for e in items:
        if "subitems" in e:
            yield from entries(e["subitems"])
        else:
            yield e


def base(os_list):
    found = [e for e in entries(os_list["os_list"]) if e.get("name") == BASE]
    if len(found) != 1:
        sys.exit(f"manifest: {len(found)} entries named {BASE!r} in the official list")
    e = found[0]
    if not re.fullmatch(r"https://downloads\.raspberrypi\.(com|org)/[A-Za-z0-9._/-]+\.img\.xz", e["url"]):
        sys.exit("manifest: unexpected download address in the official list")
    if not re.fullmatch(r"[0-9a-f]{64}", e["extract_sha256"]):
        sys.exit("manifest: unexpected checksum in the official list")
    return e


def write(os_list, image, url, test):
    b = base(os_list)
    devices = [d for d in os_list["imager"]["devices"] if set(d.get("tags", [])) & set(b["devices"])]
    if not devices:
        sys.exit("manifest: no boards for this image in the official list")
    entry = {
        "name": "nodespot (test image)" if test else "nodespot",
        "description": f"Multi-mode radio node, version {image['version']}, on Raspberry Pi OS Lite (64-bit)",
        "icon": SITE + "/favicon.svg",
        "website": SITE + "/",
        "url": url,
        "extract_size": image["extract_size"],
        "extract_sha256": image["extract_sha256"],
        "image_download_size": image["image_download_size"],
        "image_download_sha256": image["image_download_sha256"],
        "release_date": datetime.date.today().isoformat(),
        # How Imager stores the user, WiFi and SSH settings: as in the official image.
        "init_format": b["init_format"],
        # The Linux user signs in on the web page too: Imager writes no card without one.
        "capabilities": ["user_required"],
        "devices": b["devices"],
    }
    return {"imager": {"devices": devices}, "os_list": [entry]}


def main(a):
    if len(a) == 2 and a[0] == "base":
        e = base(json.load(open(a[1])))
        for k, v in (("BASE_URL", e["url"]), ("BASE_SIZE", e["extract_size"]), ("BASE_SHA256", e["extract_sha256"]),
                     ("BASE_DATE", e["release_date"]), ("BASE_XZ_SIZE", e["image_download_size"])):
            print(f"{k}={shlex.quote(str(v))}")
        return
    test = "--test" in a
    a = [x for x in a if x != "--test"]
    if len(a) != 5 or a[0] != "write":
        sys.exit(__doc__)
    m = write(json.load(open(a[1])), json.load(open(a[2])), a[3], test)
    with open(a[4], "w") as f:
        json.dump(m, f, indent=2)
        f.write("\n")


if __name__ == "__main__":
    main(sys.argv[1:])
