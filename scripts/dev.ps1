<#
.SYNOPSIS
  ローカル動作チェック用: API(Go) と web(Astro) をまとめて起動する。

.EXAMPLE
  .\scripts\dev.ps1              # API + web を起動(Ctrl+C で両方停止)
  .\scripts\dev.ps1 -ApiOnly     # API だけ起動
  .\scripts\dev.ps1 -WebOnly     # web だけ起動(API は別途起動しておく)
  .\scripts\dev.ps1 -ResetSecrets
                                 # .env.local を作り直す(管理者パスワードが変わる)
  .\scripts\dev.ps1 -ApiPort 18080 -WebPort 14321

  前提: go / node / pnpm が PATH にあること。
  実行ポリシーで止まる場合は次で起動する:
    powershell -ExecutionPolicy Bypass -File .\scripts\dev.ps1
#>
[CmdletBinding()]
param(
    [switch]$ApiOnly,
    [switch]$WebOnly,
    [switch]$ResetSecrets,
    [int]$ApiPort = 8080,
    [int]$WebPort = 4321
)

$ErrorActionPreference = 'Stop'
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root
$EnvFile = Join-Path $Root '.env.local'
$StartApi = -not $WebOnly
$StartWeb = -not $ApiOnly

function Fail([string]$Message) {
    Write-Host "エラー: $Message" -ForegroundColor Red
    exit 1
}

function Require-Command([string]$Name, [string]$Hint) {
    $cmd = Get-Command $Name -ErrorAction SilentlyContinue
    if (-not $cmd) { Fail "$Name が見つかりません。$Hint" }
    return $cmd.Source
}

function Test-PortInUse([int]$Port) {
    $client = [System.Net.Sockets.TcpClient]::new()
    try {
        $client.Connect('127.0.0.1', $Port)
        return $true
    } catch {
        return $false
    } finally {
        $client.Dispose()
    }
}

# --- 前提チェック -----------------------------------------------------------
$Go = $null
$Pnpm = $null
if ($StartApi) {
    $Go = Require-Command 'go' 'Go をインストールして PATH を通してください。'
    if (Test-PortInUse $ApiPort) {
        Fail "ポート $ApiPort は使用中です。既に API が起動していないか確認するか、-ApiPort を変えてください。"
    }
}
if ($StartWeb) {
    [void](Require-Command 'node' 'Node.js をインストールして PATH を通してください。')
    # Start-Process で直接起動できるよう .cmd を優先する(.ps1 シムだと起動できない)。
    $pnpmCmd = Get-Command 'pnpm.cmd' -ErrorAction SilentlyContinue
    if (-not $pnpmCmd) { $pnpmCmd = Get-Command 'pnpm' -ErrorAction SilentlyContinue }
    if ($pnpmCmd) {
        $Pnpm = $pnpmCmd.Source
    } elseif (Get-Command 'corepack' -ErrorAction SilentlyContinue) {
        $Pnpm = 'corepack'
    } else {
        Fail 'pnpm が見つかりません。corepack enable するか pnpm をインストールしてください。'
    }
    if (Test-PortInUse $WebPort) {
        Fail "ポート $WebPort は使用中です。既に web が起動していないか確認するか、-WebPort を変えてください。"
    }
    if (-not (Test-Path (Join-Path $Root 'node_modules'))) {
        Write-Host '依存をインストールします(pnpm install)...'
        if ($Pnpm -eq 'corepack') { & corepack pnpm install } else { & $Pnpm install }
        if ($LASTEXITCODE -ne 0) { Fail 'pnpm install に失敗しました。' }
    }
}

# --- ローカル用シークレット(.env.local、gitignore 済み) --------------------
# 初回だけ自動生成する。管理者パスワードは後から見返せるよう、
# ローカル専用ファイルの中にコメントとして残す(本番の資格情報には使わない)。
$AdminPassword = ''
if ($StartApi) {
    if ($ResetSecrets -and (Test-Path $EnvFile)) {
        $backup = "$EnvFile.bak.$(Get-Date -Format 'yyyyMMddHHmmss')"
        Move-Item $EnvFile $backup
        Write-Host '.env.local を退避しました。新しい管理者パスワードを生成します。'
    }
    if (-not (Test-Path $EnvFile)) {
        Write-Host 'ローカル確認用の資格情報を生成します(.env.local)...'
        $tmpOut = [System.IO.Path]::GetTempFileName()
        $tmpErr = [System.IO.Path]::GetTempFileName()
        try {
            Push-Location (Join-Path $Root 'apps/api')
            try {
                & $Go run ./cmd/alsace-api secrets init -format env 1> $tmpOut 2> $tmpErr
                if ($LASTEXITCODE -ne 0) { Fail '資格情報の生成に失敗しました。' }
            } finally {
                Pop-Location
            }
            $errText = Get-Content $tmpErr -Raw -Encoding utf8
            if ($errText -match '管理者パスワード : (\S+)') { $AdminPassword = $Matches[1] }
            Copy-Item $tmpOut $EnvFile
            if ($AdminPassword) {
                Add-Content -Path $EnvFile -Encoding utf8 `
                    -Value "# ローカル確認用の管理者パスワード(このファイルは gitignore 済み。本番には使わない): $AdminPassword"
            }
        } finally {
            Remove-Item $tmpOut, $tmpErr -ErrorAction SilentlyContinue
        }
    }

    # .env.local を読み込む。パスワードハッシュに $ が含まれるため、
    # KEY=VALUE をそのまま環境変数に入れる(シェル展開させない)。
    foreach ($line in Get-Content $EnvFile -Encoding utf8) {
        if ($line -match '^# ローカル確認用の管理者パスワード.*: (\S+)\s*$') {
            $AdminPassword = $Matches[1]
            continue
        }
        if ($line -match '^([A-Za-z_][A-Za-z0-9_]*)=(.*)$') {
            Set-Item -Path "Env:$($Matches[1])" -Value $Matches[2]
        }
    }
}

$env:ADDR = ":$ApiPort"
if (-not $env:DB_PATH) { $env:DB_PATH = Join-Path $Root 'data/alsace.db' }
# localhost は ::1 に解決されて待ち受け(IPv4)と食い違う環境があるため、
# 待ち受け・起動確認・表示URLはすべて 127.0.0.1 に統一する。
$env:API_BASE_URL = "http://127.0.0.1:$ApiPort"
New-Item -ItemType Directory -Force (Split-Path -Parent $env:DB_PATH) | Out-Null

# --- 起動 -------------------------------------------------------------------
$processes = @()

function Stop-DevProcesses {
    foreach ($p in $script:processes) {
        if ($p -and -not $p.HasExited) {
            # go run / pnpm の子プロセスごと止める。
            if ($IsWindows -or $env:OS -eq 'Windows_NT') {
                & taskkill /PID $p.Id /T /F 2>$null | Out-Null
            } else {
                Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue
            }
        }
    }
}

function Wait-Http([string]$Url, [string]$Name, $Process) {
    $lastError = '応答なし'
    $deadline = (Get-Date).AddSeconds(60)
    while ((Get-Date) -lt $deadline) {
        try {
            # 1回ごとの確認にもタイムアウトを付け、失敗理由を残す。
            $res = Invoke-WebRequest -Uri $Url -UseBasicParsing -TimeoutSec 2
            if ($res.StatusCode -ge 200 -and $res.StatusCode -lt 400) { return }
            $lastError = "HTTP $($res.StatusCode)"
        } catch {
            # まだ起動していない。理由を残してプロセスが死んでいないか確認する。
            $lastError = $_.Exception.Message
        }
        if ($Process.HasExited) {
            Stop-DevProcesses
            Fail "$Name が起動に失敗しました($Url`: $lastError)。上のログを確認してください。"
        }
        Start-Sleep -Milliseconds 500
    }
    Stop-DevProcesses
    Fail "$Name が 60 秒以内に応答しませんでした($Url`: $lastError)。"
}

try {
    if ($StartApi) {
        Write-Host "API を起動します(http://127.0.0.1:$ApiPort)..."
        $api = Start-Process -FilePath $Go -ArgumentList @('run', './cmd/alsace-api') `
            -WorkingDirectory (Join-Path $Root 'apps/api') -NoNewWindow -PassThru
        $processes += $api
        Wait-Http "http://127.0.0.1:$ApiPort/healthz" 'API' $api
    }

    if ($StartWeb) {
        Write-Host "web を起動します(http://127.0.0.1:$WebPort)..."
        if ($Pnpm -eq 'corepack') {
            $webArgs = @('pnpm', '--filter', 'web', 'exec', 'astro', 'dev', '--port', "$WebPort", '--host', '127.0.0.1')
        } else {
            $webArgs = @('--filter', 'web', 'exec', 'astro', 'dev', '--port', "$WebPort", '--host', '127.0.0.1')
        }
        $web = Start-Process -FilePath $Pnpm -ArgumentList $webArgs `
            -WorkingDirectory $Root -NoNewWindow -PassThru
        $processes += $web
        Wait-Http "http://127.0.0.1:$WebPort/" 'web' $web
    }

    Write-Host ''
    Write-Host '起動しました。Ctrl+C で停止します。'
    if ($StartWeb) { Write-Host "  公開サイト : http://127.0.0.1:$WebPort/" }
    if ($StartApi) {
        Write-Host "  管理画面   : http://127.0.0.1:$ApiPort/admin/"
        if ($AdminPassword) {
            Write-Host "  管理者パスワード: $AdminPassword"
        } else {
            Write-Host '  管理者パスワード: .env.local 生成時に表示されたもの(不明なら -ResetSecrets で作り直し)'
        }
        Write-Host "  API        : http://127.0.0.1:$ApiPort/api/v1/ (health: /healthz)"
    }
    Write-Host ''

    # どちらかが落ちたら、もう一方も止めて終了する。
    while ($true) {
        foreach ($p in $processes) {
            if ($p.HasExited) {
                Write-Host "プロセスが終了しました(exit=$($p.ExitCode))。残りを停止します。"
                exit $p.ExitCode
            }
        }
        Start-Sleep -Milliseconds 500
    }
} finally {
    Stop-DevProcesses
}
