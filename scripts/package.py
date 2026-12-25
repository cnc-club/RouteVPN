"""Build release files from a fresh staging directory on macOS."""

import argparse
import errno
import hashlib
import os
from pathlib import Path
import plistlib
import shutil
import subprocess
import tempfile
import time
from xml.etree import ElementTree

import dmgbuild


SCRIPTS = Path(__file__).resolve().parent
ROOT = SCRIPTS.parent
INFO = plistlib.loads((SCRIPTS / "Info.plist").read_bytes())
VERSION = INFO["CFBundleShortVersionString"]
PREFIX = f"RouteVPN-{VERSION}"
MIN_OS = INFO["LSMinimumSystemVersion"]
MAC_PREFIX = f"{PREFIX}-macOS-{MIN_OS}-universal"


def run(*args, **kwargs):
    subprocess.run(args, check=True, cwd=ROOT, **kwargs)


def check_mac(app):
    run("codesign", "--verify", "--all-architectures", "--deep", "--strict", app)
    for name in ("RouteVPN", "route-agent", "sing-box"):
        binary = app / "Contents/MacOS" / name
        run("lipo", binary, "-verify_arch", "arm64", "x86_64")
    info = plistlib.loads((app / "Contents/Info.plist").read_bytes())
    label = subprocess.check_output([app / "Contents/MacOS/RouteVPN", "--version"], text=True).strip()
    if info["CFBundleShortVersionString"] != VERSION or label != f"RouteVPN {VERSION} {info['RouteVPNBuildDate']}":
        raise ValueError("Application version or build date differs from Info.plist")


def mac_installer(stage, app, output):
    requirements = stage / "requirements.plist"
    requirements.write_bytes(plistlib.dumps({"os": [MIN_OS], "arch": ["arm64", "x86_64"]}))
    run("productbuild", "--product", requirements, "--component", app, "/Applications",
        "--identifier", "local.routevpn.installer", "--version", VERSION, output)
    expanded = stage / "expanded"
    run("pkgutil", "--expand-full", output, expanded)
    distribution = ElementTree.parse(expanded / "Distribution")
    if distribution.find(".//os-version").get("min") != MIN_OS:
        raise ValueError("Unexpected minimum version in installer")
    component = expanded / (INFO["CFBundleIdentifier"] + ".pkg")
    check_mac(component / "Payload/RouteVPN.app")
    run("diff", "-qr", app, component / "Payload/RouteVPN.app")


def detach_disk(mount):
    # Spotlight or a recent signature check can briefly hold the read-only
    # volume open. Unmount before TemporaryDirectory tries to clean its tree.
    for attempt in range(5):
        try:
            run("hdiutil", "detach", "-quiet", mount)
            return
        except subprocess.CalledProcessError as error:
            if error.returncode != errno.EBUSY or attempt == 4:
                raise
            time.sleep(1)


def mac_disk(stage, app, output):
    for scale, suffix in ((1, ""), (2, "@2x")):
        run("rsvg-convert", "-w", str(640 * scale), "-o", stage / f"background{suffix}.png",
            SCRIPTS / "dmg-background.svg")
    dmgbuild.build_dmg(str(output), f"RouteVPN {VERSION}", settings={
        "files": [str(app)],
        "symlinks": {"Applications": "/Applications"},
        "icon": str(app / "Contents/Resources/RouteVPN.icns"),
        "background": str(stage / "background.png"),
        "window_rect": ((200, 160), (640, 328)),
        "icon_locations": {"RouteVPN.app": (154, 190), "Applications": (486, 190)},
        "icon_size": 112,
        "text_size": 14,
        "format": "UDZO",
    })
    run("hdiutil", "verify", output)
    # Finder flags (including hiding .app) can invalidate an otherwise signed bundle.
    mount = stage / "mounted"
    mount.mkdir()
    run("hdiutil", "attach", "-readonly", "-quiet", "-nobrowse", "-mountpoint", mount, output)
    try:
        check_mac(mount / "RouteVPN.app")
        run("diff", "-qr", app, mount / "RouteVPN.app")
        if os.readlink(mount / "Applications") != "/Applications":
            raise ValueError("Incorrect Applications link on the disk image")
    finally:
        detach_disk(mount)


def windows_setup(stage, output):
    icon = ROOT / ".build/icon.iconset/icon_256x256.png"
    banner = stage / "banner.bmp"
    run("magick", "-size", "164x314", "gradient:#edf5ff-#d9f6f0",
        "(", icon, "-resize", "116x116", ")", "-gravity", "center", "-composite",
        "-alpha", "off", "-type", "TrueColor", f"BMP3:{banner}")
    version = VERSION.split(".")
    fileversion = ".".join(version + ["0"] * (3 - len(version)) + [INFO["CFBundleVersion"]])
    run("makensis", "-V2", "-WX", "-INPUTCHARSET", "UTF8", f"-DVERSION={VERSION}",
        f"-DFILEVERSION={fileversion}", f"-DINPUT={stage / 'RouteVPN'}",
        f"-DICON={ROOT / '.build/icon.ico'}", f"-DBANNER={banner}",
        f"-DOUTPUT={output}", SCRIPTS / "windows.nsi")
    # Check that the installer's three executables, docs and licenses match the ZIP.
    run("7zz", "x", "-bd", "-bso0", f"-o{stage / 'setup'}", output)
    run("unzip", "-q", stage / "RouteVPN-Windows-x64.zip", "-d", stage / "portable")
    for item in (stage / "RouteVPN").iterdir():
        for folder in (stage / "setup", stage / "portable/RouteVPN"):
            run("cmp", item, folder / item.name)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--mac-only", action="store_true", help="Build only macOS PKG and DMG")
    args = parser.parse_args()
    for tool in (() if args.mac_only else ("makensis", "7zz")):
        if not shutil.which(tool):
            raise SystemExit(f"Missing build tool: {tool}")
    cache = ROOT / ".build"
    cache.mkdir(exist_ok=True)
    target = ROOT / "dist" / PREFIX
    with tempfile.TemporaryDirectory(dir=cache) as tmp:
        stage = Path(tmp)
        env = dict(os.environ, ROUTEVPN_STAGE=tmp)
        env.pop("ROUTEVPN_DIST", None)
        flags = ["--mac-only"] if args.mac_only else []
        run("bash", SCRIPTS / "build.sh", *flags, env=env)
        out = stage / "packages"
        out.mkdir()
        zip_mac = stage / "RouteVPN-macOS-universal.zip"
        run("ditto", "-x", "-k", zip_mac, stage / "mac")
        app = stage / "mac/RouteVPN.app"
        check_mac(app)
        mac_installer(stage, app, out / f"{MAC_PREFIX}.pkg")
        mac_disk(stage, app, out / f"{MAC_PREFIX}.dmg")
        if not args.mac_only:
            windows_setup(stage, out / f"{PREFIX}-Windows-x64-Setup.exe")
            (stage / "RouteVPN-Windows-x64.zip").rename(out / f"{PREFIX}-Windows-x64.zip")
            zip_mac.rename(out / f"{MAC_PREFIX}.zip")
        with (out / "SHA256SUMS.txt").open("w", encoding="ascii") as sums:
            for artifact in sorted(out.glob(f"{PREFIX}-*")):
                with artifact.open("rb") as handle:
                    digest = hashlib.file_digest(handle, "sha256").hexdigest()
                sums.write(f"{digest}  {artifact.name}\n")
        target.mkdir(parents=True, exist_ok=True)
        for item in out.iterdir():
            item.replace(target / item.name)
    print(target)


if __name__ == "__main__":
    main()
