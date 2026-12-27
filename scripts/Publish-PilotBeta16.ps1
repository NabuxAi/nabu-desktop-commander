#requires -Version 7.2
<#
  Publish the tested Pilot beta 16 asset for the beta 15 runtime.
  Without -Publish, this script checks only the adjacent local ZIP.
  -EnableImmutableReleases is separate because it changes future releases in this repository.
  Sign in to GitHub CLI using your own account. This script never asks for credentials.
#>
[CmdletBinding()]
param([switch]$Publish,[switch]$EnableImmutableReleases)
Set-StrictMode -Version Latest
$PSNativeCommandUseErrorActionPreference=$false
$ErrorActionPreference='Stop'
$repository='NabuxAi/nabu-desktop-commander'
$endpoint="repos/$repository"
$commit='fc02edfe97bf52ee1c1c5eee3bbca439762fb5a9fa353587450bbfcb3387bc42'
$version='0.7.0-beta.16'
$tag="pilot-v$version"
$filename="Nabu-Pilot-Desktop-$version.zip"
$branch='release/ink-0.7.0-beta.16'
$expected='3a7017cb0d791277ae5b8ce79e0f118b78a600aa13fb7a4943a15e9050a1bf3e'
$releaseURL="https://github.com/$repository/releases/tag/$tag"
$path=Join-Path $PSScriptRoot $filename
$size=(Get-Item -LiteralPath $path).Length
if ($size -ne 90669 -or (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash -ne $expected) {
    throw 'The local package does not match the tested beta 16 ZIP. No changes were made.'
}
Write-Output "Verified $filename SHA256 $expected"
if (!$Publish) { return }
$client=(Get-Command gh -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
function Invoke-PilotGitHub {
    param([string[]]$Arguments)
    $response = & $client @Arguments
    if ($LASTEXITCODE -ne 0) { throw "GitHub CLI failed. Review the error above before retrying." }
    return $response
}
function Read-PilotEndpoint([string]$Resource) {
    $out=Invoke-PilotGitHub -Arguments @('api','--hostname','github.com',$Resource)
    return ($out -join [Environment]::NewLine | ConvertFrom-Json)
}
function Test-PilotImmutability {
    $prefs= & $client api --hostname github.com "$endpoint/immutable-releases" 2>&1
    if ($LASTEXITCODE -ne 0) {
        if (($prefs -join ' ') -match 'HTTP 404') {return $false}
        throw 'Cannot read the repository release protection settings. Administrator read access is required.'
    }
    return (($prefs -join [Environment]::NewLine | ConvertFrom-Json).enabled -eq $true)
}
function Assert-PilotAsset([object]$Release) {
    if ($Release.tag_name -cne $tag -or $Release.prerelease -ne $true -or @($Release.assets).Count -ne 1) {
        throw 'Unexpected release metadata or number of assets.'
    }
    $asset=$Release.assets[0]
    if ($asset.name -cne $filename -or $asset.state -ne 'uploaded' -or $asset.size -ne $size -or $asset.digest -cne "sha256:$expected") {
        throw 'Published or staged asset identity does not match the verified ZIP.'
    }
}
function Assert-PilotPublished {
    $published=Read-PilotEndpoint "$endpoint/releases/tags/$tag"
    Assert-PilotAsset $published
    $url="https://github.com/$repository/releases/download/$tag/$filename"
    if ($published.draft -ne $false -or $published.immutable -ne $true -or $published.assets[0].browser_download_url -cne $url -or (Read-PilotEndpoint "$endpoint/commits/$tag").sha -cne $commit) {
        throw 'The release is not confirmed as immutable and compatible. Inspect the release in GitHub.'
    }
    $check=Join-Path ([IO.Path]::GetTempPath()) ([IO.Path]::GetRandomFileName())
    try {
        Invoke-WebRequest -Uri $url -OutFile $check -MaximumRedirection 5 -TimeoutSec 60
        if ((Get-FileHash -LiteralPath $check -Algorithm SHA256).Hash -ne $expected) { throw 'Downloaded release digest differs.' }
    } finally { if(Test-Path -LiteralPath $check){Remove-Item -LiteralPath $check -Force} }
    Write-Output "Verified $releaseURL"
}
$details=Read-PilotEndpoint $endpoint
if (!$details.permissions.push -or $details.full_name -ne $repository) {throw 'Write access to the expected repository is required.'}
if ((Read-PilotEndpoint "$endpoint/commits/$branch").sha -cne $commit) {throw 'The release branch has changed since testing.'}
$existing=@(Read-PilotEndpoint "$endpoint/releases?per_page=100" | Where-Object tag_name -CEQ $tag)
if ($existing.Count -gt 1) {throw 'Ambiguous release. Nothing was changed.'}
if ($existing.Count -and !$existing[0].draft) {Assert-PilotPublished; return}
$refs=@(Read-PilotEndpoint "$endpoint/git/matching-refs/tags/$tag" | Where-Object ref -CEQ "refs/tags/$tag")
if ($refs.Count -and (Read-PilotEndpoint "$endpoint/commits/$tag").sha -cne $commit) {throw 'The existing tag targets a different commit.'}
if (!(Test-PilotImmutability)) {
    if (!$EnableImmutableReleases -or !$details.permissions.admin) {
        throw 'The repository needs immutable releases. Enable them only with explicit repository administrator approval.'
    }
    Invoke-PilotGitHub -Arguments @('api','--hostname','github.com','--method','PUT',"$endpoint/immutable-releases")
    if (!(Test-PilotImmutability)) {throw 'Immutable releases could not be verified.'}
}
$fullRepo="github.com/$repository"
if (!$existing.Count) {
    $notes="Application update for Nabu Pilot 0.7.0-beta.15 on Windows and macOS. Adds automatic update status, UTC check time and result to Update report. Quit and reopen Pilot after staging. SHA-256 $expected"
    Invoke-PilotGitHub -Arguments @('release','create',$tag,'--repo',$fullRepo,'--draft','--prerelease','--latest=false','--target',$commit,'--title',"Nabu Pilot $version",'--notes',$notes)
}
$rows=@(Read-PilotEndpoint "$endpoint/releases?per_page=100" | Where-Object tag_name -CEQ $tag)
if ($rows.Count -ne 1 -or $rows[0].draft -ne $true -or $rows[0].prerelease -ne $true -or $rows[0].target_commitish -cne $commit) { throw 'Draft target mismatch. No release published.' }
$draft=$rows[0]
if (@($draft.assets).Count -eq 0) {
    Invoke-PilotGitHub -Arguments @('release','upload',$tag,$path,'--repo',$fullRepo)
}
$verified=Read-PilotEndpoint "$endpoint/releases/$($draft.id)"
Assert-PilotAsset $verified
if ($verified.draft -ne $true -or $verified.target_commitish -cne $commit -or !(Test-PilotImmutability)) { throw 'Draft or repository protection changed. No release published.' }
Invoke-PilotGitHub -Arguments @('release','edit',$tag,'--repo',$fullRepo,'--draft=false','--latest=false')
Assert-PilotPublished
