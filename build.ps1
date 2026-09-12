<#
.SYNOPSIS
    Builds termux-panel into a single static arm64 binary.

.DESCRIPTION
    Runs the Vite build first, because //go:embed reads web/dist at compile
    time — reverse the order and you ship the previous frontend, or fail to
    compile if it was never built.

    CGO_ENABLED=0 is what makes the cross-compile work without an arm64 C
    toolchain, and what makes the result a truly static binary that needs no
    runtime on the phone.

.EXAMPLE
    .\build.ps1

.EXAMPLE
    .\build.ps1 -Version 0.2.0 -DeployTo 'u0_a123@192.168.1.100:/data/data/com.termux/files/home/'
#>
[CmdletBinding()]
param(
    [string]$Version = '0.1.0',

    [ValidateSet('arm64', 'arm', 'amd64')]
    [string]$Arch = 'arm64',

    # Skip the frontend build and reuse whatever is already in web/dist.
    [switch]$SkipFrontend,

    # Optional scp destination, e.g. 'user@192.168.1.100:/path/to/home/'.
    [string]$DeployTo
)

$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot

$output = "panel-linux-$Arch"

if (-not $SkipFrontend) {
    Write-Host '==> Building frontend' -ForegroundColor Cyan
    Push-Location web
    try {
        if (-not (Test-Path node_modules)) {
            pnpm install
            if ($LASTEXITCODE -ne 0) { throw 'pnpm install failed' }
        }
        pnpm run build
        if ($LASTEXITCODE -ne 0) { throw 'frontend build failed' }
    }
    finally {
        Pop-Location
    }
}

if (-not (Test-Path 'web/dist/index.html')) {
    throw 'web/dist/index.html is missing — //go:embed has nothing to embed'
}

Write-Host "==> Cross-compiling for linux/$Arch" -ForegroundColor Cyan
$saved = @{
    GOOS        = $env:GOOS
    GOARCH      = $env:GOARCH
    CGO_ENABLED = $env:CGO_ENABLED
}
try {
    $env:GOOS = 'linux'
    $env:GOARCH = $Arch
    $env:CGO_ENABLED = '0'

    go build -trimpath -ldflags "-s -w -X main.version=$Version" -o $output .
    if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
}
finally {
    # Leaving GOOS set would silently break the next Windows build in this shell.
    $env:GOOS = $saved.GOOS
    $env:GOARCH = $saved.GOARCH
    $env:CGO_ENABLED = $saved.CGO_ENABLED
}

$size = (Get-Item $output).Length / 1MB
Write-Host ("==> {0}  ({1:N2} MB)" -f $output, $size) -ForegroundColor Green

if ($DeployTo) {
    Write-Host "==> Copying to $DeployTo" -ForegroundColor Cyan
    scp $output $DeployTo
    if ($LASTEXITCODE -ne 0) { throw 'scp failed' }
    Write-Host '==> Copied. On the phone: chmod +x and restart the panel.' -ForegroundColor Green
}
else {
    Write-Host ''
    Write-Host 'Next, on the phone:' -ForegroundColor Yellow
    Write-Host "  mv /sdcard/Download/$output ~/panel"
    Write-Host '  chmod +x ~/panel'
    Write-Host '  cp panel.yaml.example panel.yaml   # first run only, before -set-password'
    Write-Host '  ~/panel -set-password              # writes the hash into panel.yaml'
    Write-Host '  ~/panel -diag                      # what this device can actually measure'
    Write-Host '  ~/panel'
}
