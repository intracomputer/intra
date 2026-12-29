#!/bin/sh
# app-exe.sh <app>: prints the program an app starts (its Info.plist names it), when it is there to run. The browser's
# build names it after the product, so no script writes that name out.
name=$(plutil -extract CFBundleExecutable raw "${1:?usage: app-exe.sh <app>}/Contents/Info.plist" 2>/dev/null) || exit 1
[ -x "$1/Contents/MacOS/$name" ] && printf '%s\n' "$1/Contents/MacOS/$name"
