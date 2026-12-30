param([Parameter(Mandatory=$true)][string]$Repo)
$ErrorActionPreference = 'Stop'
$arch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
if ($arch -eq 'X64') { $arch = 'amd64' }
elseif ($arch -eq 'Arm64') { $arch = 'arm64' }
else { throw 'Unsupported CPU' }
$file = "0pass-windows-$arch.exe"
$url = "https://github.com/$Repo/releases/latest/download"
$dir = Join-Path $HOME '.local\bin'
New-Item -ItemType Directory -Force -Path $dir | Out-Null
$tmp = New-TemporaryFile
try {
    Invoke-WebRequest "$url/$file" -OutFile $tmp.FullName -UseBasicParsing
    $sums = Invoke-RestMethod "$url/SHA256SUMS"
    $hash = (Get-FileHash $tmp.FullName -Algorithm SHA256).Hash
    if (($sums -split '\r?\n') -notcontains "$hash  $file") { throw 'Checksum mismatch' }
    Move-Item $tmp.FullName (Join-Path $dir '0pass.exe') -Force
} finally {
    Remove-Item $tmp.FullName -ErrorAction SilentlyContinue
}
$path = [Environment]::GetEnvironmentVariable('Path','User')
if (($path -split ';') -notcontains $dir) {
    [Environment]::SetEnvironmentVariable('Path',"$dir;$path",'User')
}
$env:Path += ";$dir"
