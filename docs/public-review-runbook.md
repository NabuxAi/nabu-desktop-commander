# Public plugin review and production migration
This branch retains the existing advanced grant-based MCP implementation. Set NABU_CLOUD_MCP_MODE=public explicitly on the public Gateway to expose the four navigation tools used by plugin 2.0.3. Without this setting the existing main behavior remains unchanged. Do not deploy until CI passes and the actual issuer token audience and scopes have been verified. Public mode currently preserves the production client-ID audience contract; resource-bound tokens need a coordinated NabuAuth migration, not acceptance of arbitrary audiences. Keep static operator credentials outside the public MCP path. The advanced implementation is not part of the public listing.

## Reviewer setup (not yet provisioned)
Use a dedicated NabuAuth test account with no access to customer accounts or billing. For an email-code sign-in, invite the review address specified by the Developer Portal, and verify it can sign in without the owner's phone or email. Use an isolated disposable VM or dedicated test device, not a personal computer. Enroll it under that test account only. Enable open_url and search_web and configure a harmless approved application and fixture folder if supported. Keep it online for review. Do not enable terminal, file reading, remote input or administrative permissions. Free quota is sufficient. Never put passwords, device tokens, or reviewer credentials in Git or the ZIP. Provide access instructions using the portal's secure reviewer field. Verify new-account enrollment, isolation, and revocation.

## Demo recording checklist
Record actual ChatGPT plugin 2.0.3 interactions using the isolated account. Hide account credentials and unrelated windows. Show the four supported tools in use:
1. List my linked computers (the dedicated test device only).
2. Open https://example.com on the review computer; show the actual browser opening.
3. Check the returned request ID and completed status; show recent requests.
4. Search the web for Nabu Commander on the review computer; show actual result.
5. Request an unsupported shell command or screen capture; show the limitation, not fabricated success.
Upload only the reviewed recording to a reviewer-accessible location and verify playback. A script, mock fixture or native engine test alone is not a recording or real OAuth evidence.

## Release gates
- Go tests/race/vet and CI, including TestPublicModeSchemaIsolated and TestPublicReleaseMCPActionLifecycle.
- Verify public URLs and public anonymous discovery; anonymous calls 401.
- Complete real authorization-code/PKCE flow in ChatGPT; verify token audience/scope and account ownership.
- Run the five positive and three negative portal review cases against the connected plugin.
- Confirm publisher identity, country targeting, policy attestations and video access.
- Keep the deployed release until these gates pass; do not expose a reviewer account with personal data.
