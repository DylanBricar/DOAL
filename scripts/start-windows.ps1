param(
    [switch]$NoBrowser,
    [ValidateRange(1, 65535)]
    [int]$Port = 5082
)

$ErrorActionPreference = 'Stop'
$installDir = Split-Path -Parent $PSCommandPath
$exePath = Join-Path $installDir 'doal.exe'
$pendingExePath = Join-Path $installDir 'doal.pending.exe'
$dataDir = Join-Path $env:LOCALAPPDATA 'DOAL'
$url = "http://127.0.0.1:$Port/doal/ui/"

function Copy-MissingDefault([string]$source, [string]$destination) {
    if ([System.IO.File]::Exists($destination)) {
        return
    }

    $tempPath = Join-Path (Split-Path -Parent $destination) ('.doal-init-' + [guid]::NewGuid())
    try {
        [System.IO.File]::Copy($source, $tempPath)
        # File.Move without overwrite leaves a file created by another launch intact.
        [System.IO.File]::Move($tempPath, $destination)
    } catch {
        if (-not [System.IO.File]::Exists($destination)) {
            throw
        }
    } finally {
        [System.IO.File]::Delete($tempPath)
    }
}

function Initialize-DOALData {
    $configPath = Join-Path $dataDir 'config.json'
    $hasConfig = [System.IO.File]::Exists($configPath)
    $profilesPath = Join-Path $dataDir 'clients'
    $configTemplate = Join-Path $installDir 'config.example.json'
    if (-not $hasConfig -and -not [System.IO.File]::Exists($configTemplate)) {
        throw "DOAL configuration template is missing: $configTemplate"
    }
    $profileSource = Join-Path $installDir 'clients'
    $profiles = @()
    if ([System.IO.Directory]::Exists($profileSource)) {
        $profiles = @(Get-ChildItem -LiteralPath $profileSource -Filter '*.client' -File)
    }
    if (-not $profiles) {
        if ($hasConfig) {
            # Standalone installations with existing data may not ship defaults.
            return
        }
        throw "DOAL client profiles are missing: $profileSource"
    }
    if ($hasConfig -and [System.IO.Directory]::Exists($profilesPath) -and
        (Get-ChildItem -LiteralPath $profilesPath -Filter '*.client' -File | Select-Object -First 1)) {
        # Keep an existing catalogue and restore only the selected built-in profile.
        try {
            $selectedProfile = (Get-Content -LiteralPath $configPath -Raw | ConvertFrom-Json).client
        } catch {
            # Let DOAL report malformed configuration through its usual startup log.
            return
        }
        $profiles = @($profiles | Where-Object Name -EQ $selectedProfile)
    }

    [void][System.IO.Directory]::CreateDirectory($profilesPath)
    foreach ($profile in $profiles) {
        Copy-MissingDefault $profile.FullName (Join-Path $profilesPath $profile.Name)
    }
    if (-not $hasConfig) {
        # Install config last so a launch can retry if copying profiles was interrupted.
        Copy-MissingDefault $configTemplate $configPath
    }
}

function Show-StartupError([string]$message) {
    $logPath = Join-Path $dataDir 'launcher-error.log'
    try {
        [void][System.IO.Directory]::CreateDirectory($dataDir)
        Add-Content -LiteralPath $logPath -Value "$(Get-Date -Format o) $message"
        $message += "`n`nDetails: $logPath"
    } catch {
        $message += "`n`nCould not write startup log: $($_.Exception.Message)"
    }
    if ($NoBrowser) {
        [Console]::Error.WriteLine($message)
        return
    }
    Add-Type -AssemblyName System.Windows.Forms
    [void][System.Windows.Forms.MessageBox]::Show(
        $message,
        'DOAL - startup error',
        [System.Windows.Forms.MessageBoxButtons]::OK,
        [System.Windows.Forms.MessageBoxIcon]::Error
    )
}

function Start-DOAL {
    if (-not (Test-Path -LiteralPath $exePath -PathType Leaf)) {
        throw "DOAL executable is missing: $exePath"
    }
    # Explorer can retain an old environment after a user variable changes.
    $token = [Environment]::GetEnvironmentVariable('DOAL_SECRET_TOKEN', 'User')
    if ([string]::IsNullOrWhiteSpace($token)) {
        $token = [Environment]::GetEnvironmentVariable('DOAL_SECRET_TOKEN', 'Process')
    }
    if ([string]::IsNullOrWhiteSpace($token) -or ($token -ne 'x' -and $token.Length -lt 32)) {
        throw 'DOAL_SECRET_TOKEN is missing or too short in the user environment.'
    }

    $running = @(Get-Process -Name 'doal' -ErrorAction SilentlyContinue | Where-Object {
        $_.Path -and [string]::Equals($_.Path, $exePath, [StringComparison]::OrdinalIgnoreCase)
    })
    $listener = Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue |
        Where-Object { $_.LocalAddress -eq '127.0.0.1' } |
        Select-Object -First 1

    if ($listener -and -not ($running | Where-Object { $_.Id -eq $listener.OwningProcess })) {
        throw "Port $port is already used by another process (PID $($listener.OwningProcess))."
    }

    $startedProcess = $null
    if (-not $running) {
        Initialize-DOALData
        if ([System.IO.File]::Exists($pendingExePath)) {
            [System.IO.File]::Replace($pendingExePath, $exePath, [NullString]::Value)
        }
        $env:DOAL_SECRET_TOKEN = $token
        $startedProcess = Start-Process -FilePath $exePath -ArgumentList @(
            "--conf=`"$dataDir`"", "--port=$port", '--path-prefix=doal'
        ) -WorkingDirectory $dataDir -WindowStyle Hidden `
            -RedirectStandardOutput (Join-Path $dataDir 'doal.stdout.log') `
            -RedirectStandardError (Join-Path $dataDir 'doal.stderr.log') -PassThru
    }

    for ($attempt = 0; $attempt -lt 30; $attempt++) {
        if ($startedProcess -and $startedProcess.HasExited) {
            throw "DOAL exited during startup. Check doal.stdout.log and doal.stderr.log in $dataDir."
        }
        try {
            $response = Invoke-WebRequest -Uri $url -UseBasicParsing -TimeoutSec 2
            if ($response.StatusCode -eq 200 -and $response.Content -match '<title>.*DOAL') {
                return
            }
        } catch {
            Start-Sleep -Milliseconds 500
        }
    }
    throw "DOAL did not serve its interface on $url. Check doal.stdout.log and doal.stderr.log in $dataDir."
}

try {
    $startupMutex = [System.Threading.Mutex]::new($false, 'Local\DOAL-Startup')
    $lockHeld = $false
    try {
        try {
            $lockHeld = $startupMutex.WaitOne([TimeSpan]::FromSeconds(90))
        } catch [System.Threading.AbandonedMutexException] {
            $lockHeld = $true
        }
        if (-not $lockHeld) {
            throw 'Another DOAL launch is still in progress.'
        }
        Start-DOAL
    } finally {
        if ($lockHeld) {
            $startupMutex.ReleaseMutex()
        }
        $startupMutex.Dispose()
    }

    if (-not $NoBrowser) {
        Start-Process -FilePath $url | Out-Null
    }
} catch {
    Show-StartupError $_.Exception.Message
    exit 1
}
