$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$bin = (Get-ChildItem "$env:ProgramFiles/PostgreSQL/*/bin/initdb.exe" | Select-Object -Last 1).DirectoryName
if (!$bin) { throw 'Установите PostgreSQL или используйте Docker.' }
$root = Join-Path $env:LOCALAPPDATA 'KnowledgeBaseLocal'
New-Item -ItemType Directory -Force $root | Out-Null
$db = "$root/db"
if (!(Test-Path "$db/PG_VERSION")) {
    $secret = [guid]::NewGuid().ToString('N') + [guid]::NewGuid().ToString('N')
    ConvertTo-SecureString $secret -AsPlainText -Force | ConvertFrom-SecureString | Set-Content "$root/secret"
    try {
        Set-Content "$root/init" $secret -Encoding ascii
        & "$bin/initdb.exe" -D $db -U kb -A scram-sha-256 "--pwfile=$root/init" --locale=C -E UTF8
        if ($LASTEXITCODE) { throw 'Ошибка создания базы.' }
    } finally { Remove-Item -LiteralPath "$root/init" }
}
$secret = [Net.NetworkCredential]::new('', (Get-Content "$root/secret" | ConvertTo-SecureString)).Password
$env:DATABASE_URL = "postgres://kb:${secret}@127.0.0.1:15442/postgres?sslmode=disable"
$env:KB_FILES = "$root/files"
$env:KB_LOCAL_HTTP = '1'
$env:ADDR = '127.0.0.1:18080'
$started = $false
try {
    & "$bin/pg_ctl.exe" status -D $db
    if ($LASTEXITCODE) {
        & "$bin/pg_ctl.exe" start -D $db -l "$root/postgres.log" -o "-p 15442 -h 127.0.0.1" -w
        if ($LASTEXITCODE) { throw 'Не удалось запустить PostgreSQL.' }
        $started = $true
    }
    $env:PGPASSWORD = $secret
    $exists = & "$bin/psql.exe" -XAt -h 127.0.0.1 -p 15442 -U kb -d postgres -c "select to_regclass('users') is not null"
    if ($LASTEXITCODE) { throw 'Ошибка подключения.' }
    if ($exists -eq 't') { $exists = & "$bin/psql.exe" -XAt -h 127.0.0.1 -p 15442 -U kb -d postgres -c "select exists(select from users)" }
    if ($exists -ne 't') {
        while ($true) {
            $p = [string]$env:KB_ADMIN_PASSWORD
            if (([regex]::Matches($p, '[\uD800-\uDBFF][\uDC00-\uDFFF]|[\s\S]').Count -ge 12) -and ([Text.Encoding]::UTF8.GetByteCount($p) -le 1024)) { break }
            if ($p) { Write-Warning 'Пароль не подходит. Нужно минимум 12 символов и не более 1024 байт UTF-8. Попробуйте ещё раз.' }
            $env:KB_ADMIN_PASSWORD = [Net.NetworkCredential]::new('', (Read-Host 'Задайте пароль admin от 12 символов' -AsSecureString)).Password
        }
        $p = $null
    }
    Write-Host 'Откройте http://127.0.0.1:18080 после запуска. Для остановки нажмите Ctrl+C.'
    go run ./cmd/server
} finally {
    if ($started) { & "$bin/pg_ctl.exe" stop -D $db -m fast -w }
    $env:PGPASSWORD = $env:KB_ADMIN_PASSWORD = $env:DATABASE_URL = $env:KB_LOCAL_HTTP = $env:KB_FILES = $env:ADDR = $null
}