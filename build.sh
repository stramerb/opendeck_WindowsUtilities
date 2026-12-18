#!/bin/sh
# Cross-compiles winutils.exe into the plugin folder. Optional: regenerate icons/manifest with
#   go run ./tools/genicons com.stramerb.winutils.sdPlugin
set -e
go mod tidy
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" \
  -o com.stramerb.winutils.sdPlugin/winutils.exe ./plugin
echo "OK -> com.stramerb.winutils.sdPlugin/winutils.exe"
