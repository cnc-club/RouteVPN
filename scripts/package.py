"""Build release files from a fresh staging directory on macOS."""

import hashlib
import os
from pathlib import Path
import plistlib
import shutil
import subprocess
import tempfile

import dmgbuild


SCRIPTS = Path(__file__).resolve().parent
ROOT = SCRIPTS.parent
INFO = plistlib.loads((SCRIPTS / "Info.plist").read_bytes())
VERSION = INFO["CFBundleShortVersionString"]
PREFIX = f"RouteVPN-{VERSION}"


def run(*args, **kwargs):
    subprocess.run(args, check=True, cwd=ROOT, **kwargs)


def mac_disk(stage, output):
    # Use the ZIP payload so that both distribution formats contain the same app.
    run("ditto", "-x", "-k", stage / "RouteVPN-macOS-arm64.zip", stage / "mac")
    app = stage / "mac" / "RouteVPN.app"
    run("codesign", "--verify", "--deep", "--strict", app)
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
        run("codesign", "--verify", "--deep", "--strict", mount / "RouteVPN.app")
        if os.readlink(mount / "Applications") != "/Applications":
            raise ValueError("Incorrect Applications link on the disk image")
    finally:
        run("hdiutil", "detach", "-quiet", mount)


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
    for tool in ("makensis", "7zz"):
        if not shutil.which(tool):
            raise SystemExit(f"Missing build tool: {tool}")
    cache = ROOT / ".build"
    cache.mkdir(exist_ok=True)
    target = ROOT / "dist" / PREFIX
    with tempfile.TemporaryDirectory(dir=cache) as tmp:
        stage = Path(tmp)
        env = dict(os.environ, ROUTEVPN_STAGE=tmp)
        env.pop("ROUTEVPN_DIST", None)
        run("bash", SCRIPTS / "build.sh", env=env)
        out = stage / "packages"
        out.mkdir()
        windows_setup(stage, out / f"{PREFIX}-Windows-x64-Setup.exe")
        mac_disk(stage, out / f"{PREFIX}-macOS-arm64.dmg")
        for arch in ("macOS-arm64", "Windows-x64"):
            (stage / f"RouteVPN-{arch}.zip").rename(out / f"{PREFIX}-{arch}.zip")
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
