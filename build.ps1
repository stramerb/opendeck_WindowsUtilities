# Builds winutils.exe into the plugin folder (Windows, Go >= 1.22)
$ErrorActionPreference = "Stop"
go mod tidy
$env:GOOS = "windows"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
go build -trimpath -ldflags "-s -w -H windowsgui" -o com.stramerb.winutils.sdPlugin\winutils.exe .\plugin
Write-Host "OK -> com.stramerb.winutils.sdPlugin\winutils.exe"
