# Nabu desktop downloads

[Source snapshot](https://github.com/NabuxAi/nabu-desktop-commander/commit/b0da7c6e5e3ba662b4c7cf4a0b24cc68ed8e7428852524f3fc4207d0f6453aa0) · [SHA-256 checksums](SHA256SUMS)

These are public, cross-compiled preview packages. They have no Windows publisher signature or Apple notarization. They do not enroll a computer or grant access without local setup. Verify the ZIP against SHA256SUMS and extract the entire archive before installation. Choose one of the following.

| Package | Windows | Mac |
| --- | --- | --- |
| Pilot 0.7.0-beta.19 with panel and bundled agent | [x64](Nabu-Pilot-Windows-0.7.0-beta.19.zip) | [Apple Silicon and Intel](Nabu-Pilot-Mac-0.7.0-beta.19.zip) |
| Standalone Commander 0.6.0 agent | [x64 and ARM64](Nabu-Commander-Windows-0.6.0.zip) | [Apple Silicon and Intel](Nabu-Commander-Mac-0.6.0.zip) |

**Pilot** needs Python 3.12 or uv and internet for setup. Save work and quit the old Pilot before installing. Run `Pilot/Install-Windows.cmd` or `Pilot/Install-Mac.command`. This is a full installation. It omits the private Windows Access site and optional offline speech models.

**Standalone Commander** requires your enrolled agent profile. Use `installers/install-windows.ps1` or `installers/install-macos.command`. Installation sets up startup at login after local confirmation. No stable OTA key is embedded in these development builds. Avoid running a second agent for the same device.

Built with Go 1.25.5 and Python 3.12. Automated checks ran on Linux. Native Windows and macOS installation was not tested. These files are independent of the signed update channels.
