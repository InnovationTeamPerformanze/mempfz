# Instalador de MemPFZ para Windows.
# Uso: irm https://mempfz.<dominio>/install.ps1 | iex
# Variables: MEMPFZ_VERSION, MEMPFZ_INSTALL_DIR, MEMPFZ_RELEASE_BASE_URL, MEMPFZ_DOWNLOAD_BASE_URL, MEMPFZ_NO_SETUP=1
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$defaultVersion = '0.1.1'
$repo = 'InnovationTeamPerformanze/mempfz'
$defaultServer = if ($env:MEMPFZ_INSTALL_SERVER) { $env:MEMPFZ_INSTALL_SERVER } else { '__MEMPFZ_DEFAULT_SERVER__' }

$version = if ($env:MEMPFZ_VERSION) { $env:MEMPFZ_VERSION } else { $defaultVersion }
$version = $version.TrimStart('v')
if ($version -notmatch '^[0-9A-Za-z.+_-]+$') { throw "Versión no válida: $version" }

$osArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
switch ($osArch) {
    'X64'   { $arch = 'amd64' }
    'Arm64' { $arch = 'arm64' }
    default { throw "Arquitectura no soportada: $osArch" }
}

if ($env:MEMPFZ_DOWNLOAD_BASE_URL) { $baseUrl = $env:MEMPFZ_DOWNLOAD_BASE_URL }
elseif ($env:MEMPFZ_RELEASE_BASE_URL) { $baseUrl = $env:MEMPFZ_RELEASE_BASE_URL }
else { $baseUrl = "https://github.com/$repo/releases/download/v$version" }
$baseUrl = $baseUrl.TrimEnd('/')

$archive = "mempfz_${version}_windows_${arch}.zip"
$tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("mempfz-" + [System.Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmp | Out-Null

try {
    Write-Host "Descargando MemPFZ $version (windows/$arch)..."
    Invoke-WebRequest -UseBasicParsing -Uri "$baseUrl/$archive" -OutFile (Join-Path $tmp $archive)
    Invoke-WebRequest -UseBasicParsing -Uri "$baseUrl/checksums.txt" -OutFile (Join-Path $tmp 'checksums.txt')

    $expected = $null
    foreach ($line in Get-Content (Join-Path $tmp 'checksums.txt')) {
        $parts = $line -split '\s+'
        if ($parts.Length -ge 2 -and $parts[1].TrimStart('*') -eq $archive) { $expected = $parts[0]; break }
    }
    if (-not $expected) { throw "checksums.txt no incluye $archive" }
    $actual = (Get-FileHash -Algorithm SHA256 -Path (Join-Path $tmp $archive)).Hash
    if ($actual.ToLowerInvariant() -ne $expected.ToLowerInvariant()) {
        throw "El SHA-256 no coincide (esperado $expected, obtenido $actual). Instalación abortada"
    }
    Write-Host 'SHA-256 verificado.'

    $extract = Join-Path $tmp 'extract'
    Expand-Archive -Path (Join-Path $tmp $archive) -DestinationPath $extract -Force
    $exe = Join-Path $extract 'mempfz.exe'
    if (-not (Test-Path $exe)) { throw 'El archivo no contiene mempfz.exe' }

    if ($env:MEMPFZ_INSTALL_DIR) { $dest = $env:MEMPFZ_INSTALL_DIR }
    else { $dest = Join-Path $env:LOCALAPPDATA 'Programs\mempfz' }
    New-Item -ItemType Directory -Path $dest -Force | Out-Null
    Copy-Item -Path $exe -Destination (Join-Path $dest 'mempfz.exe') -Force
    Write-Host "Instalado en $dest\mempfz.exe"

    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $entries = @()
    if ($userPath) { $entries = $userPath -split ';' | Where-Object { $_ } }
    if ($entries -notcontains $dest) {
        [Environment]::SetEnvironmentVariable('Path', (($entries + $dest) -join ';'), 'User')
        Write-Host 'Se añadió el directorio al PATH de usuario. Abre una terminal nueva para usarlo.'
    }

    $installServer = $defaultServer
    if ($installServer -like '__MEMPFZ_*') { $installServer = '' }
    if ($env:MEMPFZ_NO_SETUP -eq '1') {
        Write-Host "MEMPFZ_NO_SETUP=1: se omite 'mempfz install'."
    } else {
        if ($installServer) { $env:MEMPFZ_INSTALL_SERVER = $installServer }
        & (Join-Path $dest 'mempfz.exe') install --prompt-login
        if ($LASTEXITCODE -ne 0) { throw "mempfz install terminó con código $LASTEXITCODE" }
    }
    if ($installServer) {
        Write-Host "Listo. Si omitiste el token: echo '<TOKEN>' | mempfz login --server $installServer --username <usuario> --token-stdin"
    } else {
        Write-Host 'Listo. Siguiente paso: mempfz login --server https://mempfz.<dominio> --username <usuario> --token-stdin'
    }
}
finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
