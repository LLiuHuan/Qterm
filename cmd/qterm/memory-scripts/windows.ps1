[CmdletBinding()]
param(
    [Parameter()]
    [string] $CliPath = "",
    [Parameter()]
    [string] $HandshakePath = ""
)

if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) {
    [Console]::Error.WriteLine("qterm memory maintenance: this script is for Windows only")
    exit 1
}

if ([string]::IsNullOrWhiteSpace($CliPath)) {
    $CliPath = Join-Path -Path $PSScriptRoot -ChildPath "qterm-cli.exe"
}
if (-not (Test-Path -LiteralPath $CliPath -PathType Leaf)) {
    [Console]::Error.WriteLine("qterm memory maintenance: qterm-cli was not found: $CliPath")
    exit 2
}

$cliArguments = @("--json")
if (-not [string]::IsNullOrWhiteSpace($HandshakePath)) {
    $cliArguments += @("--handshake", $HandshakePath)
}
$cliArguments += @("memory", "collect")

# 使用参数数组传递路径，保留空格并避免 shell eval；不读取或打印握手文件内容。
& $CliPath @cliArguments
$exitCode = $LASTEXITCODE
if ($null -eq $exitCode) {
    $exitCode = 0
}
exit $exitCode
