#!/usr/bin/env python3
"""The Raspberry Pi Imager side of the SD card image (docs/IMAGE.md).

  manifest.py base OS_LIST arm64|armhf
      print the official Raspberry Pi OS Lite image of Raspberry Pi's own list
      as shell variables, for build.sh
  manifest.py write [--test] OS_LIST OUT IMAGE_JSON IMAGE_URL [IMAGE_JSON IMAGE_URL]
      write the repository file Imager reads: our images, and the boards they
      run on as Raspberry Pi describes them. Each board is offered one image: the
      64-bit one if it can run it.
"""
import datetime
import json
import re
import shlex
import sys

BASE = {"arm64": "Raspberry Pi OS Lite (64-bit)", "armhf": "Raspberry Pi OS Lite (32-bit)"}
SITE = "https://w1jar.github.io/nodespot"


def entries(items):
    for e in items:
        if "subitems" in e:
            yield from entries(e["subitems"])
        else:
            yield e


def base(os_list, arch):
    found = [e for e in entries(os_list["os_list"]) if e.get("name") == BASE[arch]]
    if len(found) != 1:
        sys.exit(f"manifest: {len(found)} entries named {BASE[arch]!r} in the official list")
    e = found[0]
    if not re.fullmatch(r"https://downloads\.raspberrypi\.(com|org)/[A-Za-z0-9._/-]+\.img\.xz", e["url"]):
        sys.exit("manifest: unexpected download address in the official list")
    if not re.fullmatch(r"[0-9a-f]{64}", e["extract_sha256"]):
        sys.exit("manifest: unexpected checksum in the official list")
    return e


def tags(os_list, arch):
    """The boards an image is offered for. The official 32-bit image runs on all
    of them, but nodespot has no vocoder and no radio audio there: it is only for
    boards that cannot run the 64-bit one."""
    official = base(os_list, arch)["devices"]
    if arch == "arm64":
        return official
    able = {t.removesuffix("-64bit") for t in base(os_list, "arm64")["devices"]}
    return [t for t in official if t.removesuffix("-32bit") not in able]


def entry(os_list, image, url, test):
    arch = image["arch"]
    bits = "64-bit" if arch == "arm64" else "32-bit"
    name = "nodespot" if arch == "arm64" else "nodespot (32-bit)"
    note = "" if arch == "arm64" else ". Hotspot and network node: no AMBE vocoder, no analog radio audio"
    return {
        "name": name + (" (test image)" if test else ""),
        "description": f"Multi-mode radio node, version {image['version']}, on Raspberry Pi OS Lite ({bits}){note}",
        "icon": SITE + "/favicon.svg",
        "website": SITE + "/",
        "url": url,
        "extract_size": image["extract_size"],
        "extract_sha256": image["extract_sha256"],
        "image_download_size": image["image_download_size"],
        "image_download_sha256": image["image_download_sha256"],
        "release_date": datetime.date.today().isoformat(),
        # How Imager stores the user, WiFi and SSH settings: as in the official image.
        "init_format": base(os_list, arch)["init_format"],
        # The Linux user signs in on the web page too: Imager writes no card without one.
        "capabilities": ["user_required"],
        "devices": tags(os_list, arch),
    }


def write(os_list, images, test):
    images = sorted(images, key=lambda i: i[0]["arch"] != "arm64")
    if len({i["arch"] for i, _ in images}) != len(images):
        sys.exit("manifest: two images for the same architecture")
    os = [entry(os_list, image, url, test) for image, url in images]
    devices = []
    for e in os:
        found = [d for d in os_list["imager"]["devices"] if set(d.get("tags", [])) & set(e["devices"])]
        if not found:
            sys.exit(f"manifest: no boards for {e['name']} in the official list")
        devices += [d for d in found if d not in devices]
    order = os_list["imager"]["devices"]
    return {"imager": {"devices": sorted(devices, key=order.index)}, "os_list": os}


def main(a):
    if len(a) == 3 and a[0] == "base" and a[2] in BASE:
        e = base(json.load(open(a[1])), a[2])
        for k, v in (("BASE_URL", e["url"]), ("BASE_SIZE", e["extract_size"]), ("BASE_SHA256", e["extract_sha256"]),
                     ("BASE_DATE", e["release_date"]), ("BASE_XZ_SIZE", e["image_download_size"])):
            print(f"{k}={shlex.quote(str(v))}")
        return
    test = "--test" in a
    a = [x for x in a if x != "--test"]
    if len(a) < 5 or len(a) % 2 == 0 or a[0] != "write":
        sys.exit(__doc__)
    images = [(json.load(open(a[i])), a[i + 1]) for i in range(3, len(a), 2)]
    m = write(json.load(open(a[1])), images, test)
    with open(a[2], "w") as f:
        json.dump(m, f, indent=2)
        f.write("\n")


if __name__ == "__main__":
    main(sys.argv[1:])
