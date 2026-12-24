#!/usr/bin/env bash
# Sourced once per build, so both architectures and the installer agree.
# Read the same version on Linux, where Apple's plutil is unavailable.
app_version=$(sed -n 's|.*<key>CFBundleShortVersionString</key><string>\([0-9.]*\)</string>.*|\1|p' scripts/Info.plist)
if [[ ! "$app_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo 'Missing desktop version in scripts/Info.plist' >&2
    exit 1
fi
build_date=$(date -u '+%d.%m.%Y')
desktop_flags="-X main.appVersion=$app_version -X main.buildDate=$build_date"
