# Opens the built whynet.exe, types a site like a person, closes the window while its hidden browser
# works and fails if the process, that browser or its profile folder is still there afterwards.
param([string]$Exe)
$ErrorActionPreference = 'Stop'

function Wait-For([string]$What, [int]$Seconds, [scriptblock]$Probe) {
    $end = (Get-Date).AddSeconds($Seconds)
    while ((Get-Date) -lt $end) {
        $got = & $Probe
        if ($got) { return $got }
        Start-Sleep -Milliseconds 300
    }
    throw "${What}: not within $Seconds s"
}
function Get-Browsers { @(Get-CimInstance Win32_Process -Filter "Name='msedge.exe'" | Where-Object CommandLine -Match 'whynet-browser-').Count }

$app = Start-Process (Resolve-Path $Exe) -PassThru
try {
    $null = Wait-For 'the window' 60 { $app.Refresh(); $app.MainWindowHandle -ne 0 }
    "window: '$($app.MainWindowTitle)'"
    Start-Sleep 5 # the page loads and puts the cursor into the address field
    $shell = New-Object -ComObject WScript.Shell
    if (-not $shell.AppActivate($app.Id)) { throw 'the window did not come to the front' }
    $shell.SendKeys('github.com{ENTER}')
    "browser processes during the check: $(Wait-For 'the hidden browser' 60 { Get-Browsers })"
    $null = $app.CloseMainWindow()
    if (-not $app.WaitForExit(20000)) { throw 'still running 20 s after the window was closed' }
    Start-Sleep 1
    $left = Get-Browsers
    $folders = @(Get-ChildItem $env:TEMP -Directory -Filter 'whynet-browser-*').Count
    "exit code: $($app.ExitCode), browser processes left: $left, profile folders left: $folders"
    if ($left -or $folders -or $app.ExitCode) { throw 'something outlived the window' }
} finally {
    if (-not $app.HasExited) { $app.Kill() }
}
