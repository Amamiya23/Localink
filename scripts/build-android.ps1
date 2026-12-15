# Local test APK, signed with the Android SDK debug key. Run in a fresh PowerShell process.
param(
    [ValidateSet('arm64', 'arm', 'amd64', 'universal')]
    [string]$Arch = 'arm64',
    [switch]$Uncompressed
)

$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath (Join-Path $PSScriptRoot '..')
$env:CGO_ENABLED = '0'
$env:JAVA_HOME = 'C:/Program Files/Android/Android Studio/jbr'
$env:PATH = "$env:JAVA_HOME/bin;$env:PATH"
$keystore = Join-Path $env:USERPROFILE '.android/debug.keystore'
$sdk = if ($env:ANDROID_HOME) { $env:ANDROID_HOME } else { "$env:LOCALAPPDATA/Android/Sdk" }
$signer = Get-ChildItem "$sdk/build-tools/*/apksigner.bat" | Sort-Object FullName -Descending | Select-Object -First 1
if (!$signer -or !(Test-Path -LiteralPath $keystore)) { throw 'Android build tools and debug.keystore are required' }

$platform = if ($Arch -eq 'universal') { 'android' } else { "android/$Arch" }
$out = "build/android-$Arch"
if ($Uncompressed) { $out += '-uncompressed' }
# MyGo passes this Gradle property to AGP's jniLibs.useLegacyPackaging.
$env:ORG_GRADLE_PROJECT_mygoExtractNativeLibs = if ($Uncompressed) { 'false' } else { 'true' }

# Work around Windows paths in MyGo SQLite's CMake arguments without editing the module cache.
$repo = (Get-Location).Path
$tempRoot = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
$tempWork = Join-Path $tempRoot ('localink-mygo-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tempWork | Out-Null
$previousGoWork = $env:GOWORK
try {
    $copy = Join-Path $tempWork 'mygo'
    Copy-Item -LiteralPath (go list -m -f '{{.Dir}}' github.com/egoist/mygo) -Destination $copy -Recurse
    $gradle = Join-Path $copy 'plugins/sqlite/internal/sqlitecore/kotlin/build.gradle.kts'
    (Get-Item -LiteralPath $gradle).IsReadOnly = $false
    $path = 'layout.buildDirectory.dir("sqlite").get().asFile.path'
    [IO.File]::WriteAllText($gradle, [IO.File]::ReadAllText($gradle).Replace($path, ($path + ".replace('\\','/')")))
    Push-Location -LiteralPath $tempWork
    try {
        go work init $repo $copy
        if ($LASTEXITCODE -ne 0) { throw 'go work init failed' }
    } finally { Pop-Location }
    $env:GOWORK = Join-Path $tempWork 'go.work'
    go run github.com/egoist/mygo/cmd/mygo build -platform $platform -o $out
    if ($LASTEXITCODE -ne 0) { throw 'Android build failed' }
} finally {
    $env:GOWORK = $previousGoWork
    $resolved = (Resolve-Path -LiteralPath $tempWork).Path
    if ([IO.Path]::GetDirectoryName($resolved) -eq $tempRoot.TrimEnd('\') -and
        [IO.Path]::GetFileName($resolved) -match '^localink-mygo-[0-9a-f]{32}$') {
        Remove-Item -LiteralPath $resolved -Recurse -Force
    }
}

$config = Get-Content -LiteralPath 'mygo.json' -Raw | ConvertFrom-Json
$apk = Join-Path $out "android/localink-$($config.version).apk"
& $signer.FullName sign --ks $keystore --ks-pass pass:android --key-pass pass:android --ks-key-alias androiddebugkey $apk
if ($LASTEXITCODE) { throw 'APK signing failed' }
& $signer.FullName verify $apk
if ($LASTEXITCODE) { throw 'APK verification failed' }
Get-Item -LiteralPath $apk | Format-List FullName, Length
