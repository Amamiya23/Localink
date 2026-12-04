$ErrorActionPreference = 'Stop'
$target = [IO.Path]::GetFullPath($env:LOCALINK_INSTALL_EXE)
$running = @(Get-Process -Name Localink -ErrorAction SilentlyContinue | Where-Object {
    $_.Path -and [string]::Equals($_.Path, $target, [StringComparison]::OrdinalIgnoreCase)
})

foreach ($process in $running) {
    if (-not $process.HasExited) {
        [void]$process.CloseMainWindow()
        if (-not $process.WaitForExit(2000)) {
            Stop-Process -Id $process.Id -Force -ErrorAction Stop
            if (-not $process.WaitForExit(10000)) { exit 1 }
        }
    }
}
