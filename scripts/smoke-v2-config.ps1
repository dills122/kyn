# Check that an installed kyn rejects a version 2 config with the documented
# exit code and message: scripts/smoke-v2-config.sh for Windows PowerShell 5.1
# and later. docs/release.md runs it on the Windows release channels.
#
#   powershell -ExecutionPolicy Bypass -File scripts\smoke-v2-config.ps1 kyn
param([Parameter(Mandatory = $true)][string]$Kyn)
$ErrorActionPreference = 'Stop'

$want = 'invalid config: kyn.config.yaml:1:1: this kyn reads config version 3; the file says 2; run a kyn release that reads version 2'

$command = (Get-Command -Name $Kyn -CommandType Application | Select-Object -First 1).Source
$temp = Join-Path ([IO.Path]::GetTempPath()) "kyn-smoke-$([Guid]::NewGuid())"
$work = Join-Path $temp 'work'
$stdoutFile = Join-Path $temp 'stdout'
$stderrFile = Join-Path $temp 'stderr'
New-Item -ItemType Directory -Path $work | Out-Null
try {
    # A config that v0.1.3 accepts.
    Set-Content -Encoding Ascii -Path (Join-Path $work 'kyn.config.yaml') -Value @'
version: 2

families:
  - id: go-handler
    groups:
      source:
        include:
          - "internal/**/*_handler.go"
    kin:
      test: "{dir}/{name}_test.go"

rules:
  - id: handler-tests-sync
    family: go-handler
    severity: error
    if:
      changedAny: [source]
    assert:
      kinChanged: [test]
    message: "Handler changed but its test did not."
'@

    # Start-Process, because Windows PowerShell rewrites what a native command
    # sends to a redirected stderr.
    $process = Start-Process -FilePath $command -WorkingDirectory $work -Wait -PassThru -NoNewWindow `
        -ArgumentList 'check', '-c', 'kyn.config.yaml', '--files', 'internal/order/order_handler.go' `
        -RedirectStandardOutput $stdoutFile -RedirectStandardError $stderrFile
    $code = $process.ExitCode
    $stdout = [IO.File]::ReadAllText($stdoutFile)
    $stderr = [IO.File]::ReadAllText($stderrFile)
}
finally {
    Remove-Item -Recurse -Force -LiteralPath $temp
}

if ($code -ne 2 -or $stdout -ne '' -or $stderr.TrimEnd() -cne $want) {
    Write-Host "FAILED: $command does not reject a version 2 config as documented"
    Write-Host "want exit 2, empty stdout, and on stderr:`n$want"
    Write-Host "got exit $code`n--- stdout ---`n$stdout`n--- stderr ---`n$stderr"
    exit 1
}
Write-Host "ok: $command rejects a version 2 config with exit 2"
