$ErrorActionPreference='Stop'
Set-Location $PSScriptRoot
$root=Join-Path $env:LOCALAPPDATA 'KnowledgeBaseLocal'
try {
 $env:PGPASSWORD=[Net.NetworkCredential]::new('',(Get-Content "$root/secret"|ConvertTo-SecureString)).Password
 do {
   $p=[Net.NetworkCredential]::new('',(Read-Host 'Новый пароль для admin (от 12 символов)' -AsSecureString)).Password
   if ([regex]::Matches($p,'[\uD800-\uDBFF][\uDC00-\uDFFF]|[\s\S]').Count -lt 12 -or [Text.Encoding]::UTF8.GetByteCount($p) -gt 1024) {Write-Warning 'Нужно от 12 символов и не более 1024 байт.';continue}
   $again=[Net.NetworkCredential]::new('',(Read-Host 'Повторите пароль' -AsSecureString)).Password
   if ($p -ceq $again) {break}
   Write-Warning 'Введённые пароли различаются.'
 } while ($true)
 $env:KB_NEW_PASSWORD=$p
 go run ./cmd/local-password
 if($LASTEXITCODE){throw 'Сброс не выполнен.'}
 Write-Host 'Пароль изменён.'
 $url='http://127.0.0.1:18080'
 $null=Invoke-WebRequest "$url/login" -Method Post -Body @{login='admin';password=$p} -ContentType 'application/x-www-form-urlencoded; charset=utf-8' -UseBasicParsing -SessionVariable s
 $me=Invoke-RestMethod "$url/api/me" -WebSession $s
 if($me.role -ne 'admin'){throw 'Не удалось подтвердить вход.'}
 $null=Invoke-WebRequest "$url/logout" -Method Post -WebSession $s -UseBasicParsing
 Write-Host "Вход проверен. Откройте $url/login"
} finally {$env:PGPASSWORD=$env:KB_NEW_PASSWORD=$p=$again=$null}
