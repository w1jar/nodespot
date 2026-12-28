# The SD card images

People who start with an empty SD card can install nodespot from Raspberry Pi Imager: they give Imager the address of nodespot's repository, choose the board and "nodespot", and set the user, WiFi and time zone there, as for Raspberry Pi OS.

| | Address for Imager | GitHub release that holds the images |
|---|---|---|
| Live | `https://w1jar.github.io/nodespot/imager.json` | `pi-image` |
| Test | `https://w1jar.github.io/nodespot/imager-test.json` | `pi-image-test` |

There are two images, each the official Raspberry Pi OS Lite with nodespot installed:

| In Imager | System | Offered for |
|---|---|---|
| nodespot | 64-bit | Pi 3, 4, 5 and Zero 2 W |
| nodespot (32-bit) | 32-bit | Pi Zero (W), 1 and 2 |

Both are behind the same address: Imager shows the one for the board that was chosen. The 32-bit system would also run on the newer boards, but nodespot has no software vocoder and no analog radio audio there, so it is only offered for boards that cannot run the 64-bit one. The two are made and work the same way.

What is different in them from Raspberry Pi OS plus the installer:

- nodespot's web page is on port 80, with HTTPS on 443 (the installer's default is 8080 and 8443). It uses the same settings and files as Settings, System, Web port, so "Move back" works there too.
- `/var/lib/nodespot-firstrun/image.json` marks the install as made from an image and records what was in it.
- On the first start it updates itself and prepares the Pi for an MMDVM hat before setup opens. Bluetooth is off after that.

The same image also makes a computer that is only an AMBE server: after the first sign-in, click **This computer is only an AMBE server** on the setup page. The 64-bit one is needed for the software vocoder; the 32-bit one can serve USB sticks.

The host name is the one set in Imager. With `nodespot` as host name the page is `http://nodespot.local`.

## Making the images

Actions > Build image > Run workflow. It takes:

- **target**: `test` or `live`. Live images are always made with the stable version.
- **nodespot**: `stable`, `beta`, or `branch` (a build of the branch the workflow runs on). `branch` images get their updates from beta.

Each run makes both images and replaces the pair before it, so there is never more than one live and one test pair, about 1.1 GB each. The old pair is deleted only after the website has the new list. The images are release assets, not files in the repository; only the small list is on the `gh-pages` branch.

New images do not have to be made for each release, because nodes update themselves on the first start. Make them now and then, for example for a new minor version, so that the first update does not take too long; that matters most on the single core of a Pi Zero W.

The website (`website/index.html`) offers the new SD card only while `imager.json` exists, so its button appears by itself with the first live images.

The parts:

- `packaging/image/build.sh` downloads the official image, checks its checksum against Raspberry Pi's own list, installs the package in it and packs it again. It refuses to finish if the image has anything that must be different on each card (machine ID, SSH host keys, nodespot database). `--arch armhf` makes the 32-bit one. To run it by hand see the comment at its top.
- `packaging/image/manifest.py` writes the list for Imager. The boards and the way Imager stores the user's settings are copied from the entry of the official image; for the 32-bit image, only the boards that the 64-bit one does not cover.
- `.github/workflows/image.yml` runs both and publishes the result. The 64-bit image is made on an ARM runner, the 32-bit one on a PC with qemu-user.

## The first start

`nodespot-firstrun.service` runs `nodespot-helper first-run` for as long as `/var/lib/nodespot-firstrun/pending` exists. The web page is up meanwhile and shows how far it is.

1. Wait for cloud-init (it applies the settings from Imager), for up to 3 minutes, and for a connection. It also waits up to 2 minutes for the clock to be set.
2. Repair an interrupted package installation, if there was one.
3. Update nodespot. The new version then does the rest, so a fix in the first start also reaches images that are already out.
4. Update the whole system, kernel included.
5. Prepare the Pi for an MMDVM hat and its small display, as the buttons in the settings do: the serial console off, Bluetooth off the serial port, the I2C bus on ([MMDVM.md](MMDVM.md), [DISPLAY.md](DISPLAY.md)). This is also done when the updates are skipped.
6. Restart the Pi if step 5 changed something (it does on a new card), or if a kernel, firmware or a basic library was updated.
7. Open sign-in.

Until then `POST /api/login` answers `409 first_run`.

- **No connection** for 3 minutes: the page says so and offers "Continue without updating". It goes on by itself when the connection comes.
- **An update fails** three times: the page shows the error, with "Try again" and "Continue without updating".
- **The power goes** in the middle: it starts again at the step it was at.
- Progress is in `/run/nodespot-firstrun/state.json`, the log in `journalctl -u nodespot-firstrun`.

If WiFi was not set up in Imager, Raspberry Pi OS keeps WiFi switched off, so the setup hotspot cannot start either: connect a network cable. With a wrong WiFi password the hotspot does start.

## Signing in

With the user name and password set in Raspberry Pi Imager, as on every new node ([API.md](API.md), "Setup and session"). The list for Imager says `user_required`, so Imager writes no card without them; with an SSH key they are still needed for the web page and for `sudo`.

`sudo` on the card does not ask for the password: `/etc/sudoers.d/010_nodespot-nopasswd` allows it for the group `sudo`, which the user from Imager is in. Raspberry Pi OS itself asks. Anyone who gets into that user's session or has its SSH key is therefore root; to have `sudo` ask again, delete the file (`sudo rm /etc/sudoers.d/010_nodespot-nopasswd`). The shell installer changes nothing about `sudo`.

A card written another way, without a user, has nobody who can sign in, and the page says so. Write it again with a user.
