# Local Android test APK. Run in a fresh PowerShell process.
# Reuses .mygo/android-work (patched MyGo module), .mygo/bin (CLI) and
# .mygo/android (Gradle) caches so repeated local builds stay incremental.
param(
    [ValidateSet('arm64', 'arm', 'amd64', 'universal')]
    [string]$Arch = 'arm64',
    [switch]$Uncompressed,
    [switch]$Install,
    [string]$Serial
)

$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath (Join-Path $PSScriptRoot '..')
$repo = (Get-Location).Path
$clock = [Diagnostics.Stopwatch]::StartNew()

$adb = if ($Install) { Get-Command adb -ErrorAction SilentlyContinue } else { $null }
if ($Install -and !$adb) { throw 'adb is required for -Install' }
if ($Install -and !$Serial) {
    $devices = @(& $adb.Source devices 2>$null | Select-Object -Skip 1 | ForEach-Object {
        if ($_ -match '^\s*(\S+)\s+device(?:\s|$)') { $Matches[1] }
    })
    if ($devices.Count -eq 0) { throw 'No online Android device; connect the phone or pass -Serial <serial>' }
    if ($devices.Count -gt 1) { throw "Multiple Android devices online ($($devices -join ', ')); pass -Serial <serial>" }
    $Serial = $devices[0]
}
if ($Install) {
    if ($Arch -ne 'universal') {
        $abi = @{ arm64 = 'arm64-v8a'; arm = 'armeabi-v7a'; amd64 = 'x86_64' }[$Arch]
        $deviceAbis = (& $adb.Source -s $Serial shell getprop ro.product.cpu.abilist 2>$null | Out-String).Trim()
        if ($deviceAbis -notmatch [regex]::Escape($abi)) {
            throw "Device $Serial supports $deviceAbis, not $abi; pass -Arch for the phone"
        }
    }
}

$env:CGO_ENABLED = '0'
$env:JAVA_HOME = 'C:/Program Files/Android/Android Studio/jbr'
$env:PATH = "$env:JAVA_HOME/bin;$env:PATH"
$sdk = if ($env:ANDROID_HOME) { $env:ANDROID_HOME } else { "$env:LOCALAPPDATA/Android/Sdk" }
$signer = Get-ChildItem "$sdk/build-tools/*/apksigner.bat" | Sort-Object FullName -Descending | Select-Object -First 1
if (!$signer) { throw 'Android build tools (apksigner) are required' }

$platform = if ($Arch -eq 'universal') { 'android' } else { "android/$Arch" }
$out = "build/android-$Arch"
if ($Uncompressed) { $out += '-uncompressed' }
# MyGo passes this Gradle property to AGP's jniLibs.useLegacyPackaging.
$env:ORG_GRADLE_PROJECT_mygoExtractNativeLibs = if ($Uncompressed) { 'false' } else { 'true' }

$previousGoWork = $env:GOWORK
try {
    $version = (& go list -m -f '{{.Version}}' github.com/egoist/mygo | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or !$version) { throw 'go list github.com/egoist/mygo failed' }
    $moduleDir = (& go list -m -f '{{.Dir}}' github.com/egoist/mygo | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or !(Test-Path -LiteralPath $moduleDir)) { throw 'MyGo module directory is missing' }

    # Keep one patched module copy per MyGo version instead of copying to a random temp path each build.
    # The stable path also lets Go and Gradle reuse their build caches between runs.
    $workRoot = Join-Path $repo '.mygo/android-work'
    $workDir = Join-Path $workRoot ("mygo-" + $version)
    $patched = Join-Path $workDir '.localink-patched'
    if (!(Test-Path -LiteralPath $patched)) {
        if (Test-Path -LiteralPath $workDir) { Remove-Item -LiteralPath $workDir -Recurse -Force }
        New-Item -ItemType Directory -Path $workRoot -Force | Out-Null
        Copy-Item -LiteralPath $moduleDir -Destination $workDir -Recurse
        $gradle = Join-Path $workDir 'plugins/sqlite/internal/sqlitecore/kotlin/build.gradle.kts'
        (Get-Item -LiteralPath $gradle).IsReadOnly = $false
        $path = 'layout.buildDirectory.dir("sqlite").get().asFile.path'
        [IO.File]::WriteAllText($gradle, [IO.File]::ReadAllText($gradle).Replace($path, ($path + ".replace('\\','/')")))
        [IO.File]::WriteAllText($patched, $version)
    }
    $goWork = Join-Path $workRoot 'go.work'
    $goWorkText = if (Test-Path -LiteralPath $goWork) { Get-Content -LiteralPath $goWork -Raw } else { '' }
    if (!$goWorkText.Contains($repo) -or !$goWorkText.Contains($workDir)) {
        Remove-Item -LiteralPath $goWork -Force -ErrorAction SilentlyContinue
        Push-Location -LiteralPath $workRoot
        try {
            & go work init $repo $workDir
            if ($LASTEXITCODE -ne 0) { throw 'go work init failed' }
        } finally { Pop-Location }
    }

    $binDir = Join-Path $repo '.mygo/bin'
    $cli = Join-Path $binDir ("mygo-" + $version + ".exe")
    if (!(Test-Path -LiteralPath $cli)) {
        New-Item -ItemType Directory -Path $binDir -Force | Out-Null
        $env:GOWORK = 'off'
        try {
            & go build -o $cli github.com/egoist/mygo/cmd/mygo
            if ($LASTEXITCODE -ne 0) { throw 'building the locked MyGo CLI failed' }
        } finally { $env:GOWORK = $previousGoWork }
    }

    $env:GOWORK = $goWork
    & $cli build -platform $platform -o $out
    if ($LASTEXITCODE -ne 0) { throw 'Android build failed' }
} finally {
    $env:GOWORK = $previousGoWork
}

$config = Get-Content -LiteralPath 'mygo.json' -Raw | ConvertFrom-Json
$apk = Join-Path $out "android/localink-$($config.version).apk"
if (!(Test-Path -LiteralPath $apk)) { throw "APK not found at $apk" }

# The phone's installed app is signed with the local release key. Prefer it so
# `adb install -r` keeps pairing and chat data; fall back to the debug key on
# machines without the release key.
$releaseKey = Join-Path $env:USERPROFILE '.localink/android-release.p12'
$releasePasswordFile = Join-Path $env:USERPROFILE '.localink/android-password.txt'
$previousKeyPassword = $env:ANDROID_KEYSTORE_PASSWORD
$signing = 'debug key'
try {
    $password = $env:ANDROID_KEYSTORE_PASSWORD
    if (!$password -and (Test-Path -LiteralPath $releasePasswordFile)) {
        $password = (Get-Content -LiteralPath $releasePasswordFile -Raw).Trim()
    }
    if ((Test-Path -LiteralPath $releaseKey) -and $password) {
        $signing = 'local release key'
        $env:ANDROID_KEYSTORE_PASSWORD = $password
        & $signer.FullName sign --ks $releaseKey --ks-key-alias localink --ks-pass env:ANDROID_KEYSTORE_PASSWORD --key-pass env:ANDROID_KEYSTORE_PASSWORD $apk
        if ($LASTEXITCODE) { throw 'APK signing failed' }
    } else {
        $keystore = Join-Path $env:USERPROFILE '.android/debug.keystore'
        if (!(Test-Path -LiteralPath $keystore)) { throw 'No release or debug signing key available' }
        & $signer.FullName sign --ks $keystore --ks-pass pass:android --key-pass pass:android --ks-key-alias androiddebugkey $apk
        if ($LASTEXITCODE) { throw 'APK signing failed' }
    }
    & $signer.FullName verify $apk | Out-Null
    if ($LASTEXITCODE) { throw 'APK verification failed' }
} finally {
    if ($null -eq $previousKeyPassword) {
        Remove-Item Env:ANDROID_KEYSTORE_PASSWORD -ErrorAction SilentlyContinue
    } else {
        $env:ANDROID_KEYSTORE_PASSWORD = $previousKeyPassword
    }
}

if ($Install) {
    & $adb.Source -s $Serial install -r $apk
    if ($LASTEXITCODE) { throw 'adb install failed' }
    Write-Host ("Installed on {0} in {1:n0}s (signed with {2})" -f $Serial, $clock.Elapsed.TotalSeconds, $signing)
}
Get-Item -LiteralPath $apk | Format-List FullName, Length
Write-Host ("Total {0:n0}s ({1})" -f $clock.Elapsed.TotalSeconds, $signing)
