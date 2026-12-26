# Nabu Chrome Pilot

Last updated 2026-12-27 · Unpacked test release 0.9.0

## Store listing
Productivity · English and Persian

Search, organize and control web tabs across Chrome windows. Optionally connect local Nabu Pilot voice or MCP.

Filter tabs by site or title, switch windows, mute and pin selections, and work with page controls in a chosen tab. Share one page or all regular web tabs with a local client only when you connect.

## Graphics and assets
The icons folder contains the 16, 32, 48 and 128 px assets. Capture the permission prompt, tab manager and action review on synthetic pages before submission.

## Permissions justification
- activeTab grants temporary access to the invoked web page in single-tab mode.
- scripting runs the packaged page tools in the isolated main document.
- storage holds language preference locally and session and pending review state in session storage.
- nativeMessaging connects to the user's installed Nabu Pilot helper.
- Optional HTTP and HTTPS host access allows listing titles and sites and acting on selected background tabs across regular windows. The user requests this in All tabs and can revoke it in the same panel.

## Privacy and data use
Tab titles, hostnames, visible website content and user-entered values can reach local MCP clients during a user-initiated connection. No extension-operated analytics or external endpoint. A client may use external services. Review the final disclosures and publish an appropriate privacy policy before store submission.

## Distribution and developer info
Unpacked desktop builds for Windows and Mac. Developer contact, store distribution and verification remain pending.

## Version history
0.9.0 adds multi-window inventory, batch actions, tab IDs, explicit grants and document-bound review. 0.8.0 supported one foreground tab.

## Review notes
Follow README.md using two ordinary windows. Test switching after selecting a row, cancelling a bulk close and revoking access. Browser internals, incognito and restricted inputs are excluded. No store submission performed.
