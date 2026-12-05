#Requires -Version 7.0
param(
    [string]$OutDir,
    [string]$Proxy,
    [switch]$SkipInstaller,
    [ValidateRange(1, 20)]
    [int]$KeepReleases = 1
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot
$revision = git -C $repo rev-parse HEAD
if ($LASTEXITCODE -ne 0) { throw 'Run from a Git checkout.' }
if (git -C $repo status --porcelain) { throw 'Commit the source before building a snapshot.' }
$managedOut = -not $OutDir
if ($managedOut) { $OutDir = Join-Path $repo "build.noindex/release-$($revision.Substring(0,12))" }
$OutDir = [IO.Path]::GetFullPath($OutDir)
$outExisted = Test-Path $OutDir
$succeeded = $false
$tempRoot = Join-Path $env:LOCALAPPDATA "Alma Go/temp/$(Get-Date -Format yyyy-MM-dd)"
$work = Join-Path $tempRoot "mydouyin-build-$([Guid]::NewGuid().ToString('N'))"
New-Item -ItemType Directory -Path $work -Force | Out-Null
$oldProxy = @($env:HTTP_PROXY, $env:HTTPS_PROXY, $env:ALL_PROXY)
try {
    git -C $repo archive --format=zip -o (Join-Path $work 'source.zip') $revision
    if ($LASTEXITCODE -ne 0) { throw 'Cannot archive the source commit.' }
    $source = Join-Path $work 'source'
    Expand-Archive (Join-Path $work 'source.zip') $source
    if (-not [string]::IsNullOrWhiteSpace($Proxy)) {
        $env:HTTP_PROXY = $Proxy
        $env:HTTPS_PROXY = $Proxy
        $env:ALL_PROXY = $Proxy
    }
    Push-Location $source
    try {
        $buildArgs = @('tool','mygo','build','-platform','windows/amd64','-o',$OutDir)
        if ($SkipInstaller) { $buildArgs += '-skip-installer' }
        & go @buildArgs
        if ($LASTEXITCODE -ne 0) { throw 'Windows build failed.' }
    } finally { Pop-Location }
    if (-not $SkipInstaller) {
        $checksums = Join-Path $OutDir 'SHA256SUMS'
        $appExe = Get-Item -LiteralPath (Join-Path $OutDir 'windows-amd64/MyDouyin.exe')
        $hash = (Get-FileHash -LiteralPath $appExe.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
        $lines = @(Get-Content -LiteralPath $checksums | Where-Object { $_ -notmatch '^[0-9a-f]{64} [ *]MyDouyin\.exe$' })
        $lines += "$hash  $($appExe.Name)"
        [IO.File]::WriteAllText($checksums, ($lines -join "`n") + "`n")
    }
    $succeeded = $true
    if ($managedOut) {
        $buildRoot = Join-Path $repo 'build.noindex'
        $oldReleases = Get-ChildItem -Path $buildRoot -Directory -Filter 'release-*' -ErrorAction SilentlyContinue |
            Where-Object { $_.FullName -ne $OutDir } |
            Sort-Object LastWriteTimeUtc -Descending |
            Select-Object -Skip ([Math]::Max(0, $KeepReleases - 1))
        foreach ($old in $oldReleases) {
            Remove-Item $old.FullName -Recurse -Force
        }
    }
    Write-Host "Source commit: $revision"
    Write-Host "Artifacts: $OutDir/windows-amd64"
} finally {
    $env:HTTP_PROXY, $env:HTTPS_PROXY, $env:ALL_PROXY = $oldProxy
    Remove-Item $work -Recurse -Force
    if (-not $succeeded -and $managedOut -and -not $outExisted -and (Test-Path $OutDir)) {
        Remove-Item $OutDir -Recurse -Force
    }
}
