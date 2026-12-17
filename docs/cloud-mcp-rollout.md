# Cloud MCP rollout (draft; do not deploy before review)

This branch adds a candidate cloud MCP adapter to the existing Go gateway, not a new plugin. The old static read-only token remains supported. OAuth uses NabuAuth introspection over HTTPS and rejects other client IDs, audiences, ID tokens and expired tokens. Device access is denied unless an operator explicitly grants a subject access to specific enrolled device IDs.

Required deployment configuration (server-side secrets only):
- Register the public OAuth client nabu-commander-chatgpt with the exact callback URL supplied by the ChatGPT developer console, PKCE S256 and token endpoint authentication none.
- Register a distinct confidential introspection client and inject its ID and secret as NABU_MCP_INTROSPECTION_CLIENT_ID and NABU_MCP_INTROSPECTION_CLIENT_SECRET.
- Configure NABU_MCP_SUBJECT_GRANTS as JSON mapping each verified NabuAuth subject to {"devices":["enrolled-device-id"],"allow_mute":false}. Grant mute only after explicit device authorization and local policy verification.
- Route HTTPS POST /mcp and GET /.well-known/oauth-protected-resource/mcp (also root metadata path) to the gateway.
- Depends on NabuAuth PR #33 for a dedicated resource-bound access token and issuer identification. Deploy issuer and gateway together after CI and OAuth integration checks. Confirm the exact stable callback URL is actually assigned in OpenAI's developer console.
- Enable the commander:control scope in NabuAuth and the OAuth client only after review; request it in the existing plugin configuration only then. Read-only tools work independently.
- The fixed mute action supports macOS only and requires the existing agent's local execution policy to allow /usr/bin/osascript. No raw commands or policy bypass. A queued request is not a verified execution; only a successful result with true confirms mute. Windows/Linux and other actions are not implemented by this draft.

Acceptance: run gofmt and go test -race ./... and go vet ./...; test OAuth discovery and PKCE with the real callback; verify token resource binding, cross-account denial, unlinked devices, revoked/expired credentials, tool discovery, request history, and local policy denial. Deploy only after review. Reconnect the existing cloud plugin on iPhone; verify device_status and a user-requested mute via request_result, with no alternative connector.

## ChatGPT registration after successful server deployment

Use the existing Nabu Commander Cloud identity. Change its remote server authentication mode to mixed (anonymous initialize and tools/list only; all tools declare OAuth securitySchemes). Set authorizationUrl to https://auth.nabuxai.com/oauth/authorize and tokenUrl to https://auth.nabuxai.com/oauth/token after confirming live issuer metadata. Retain the provided client ID nabu-commander-chatgpt and token endpoint authentication none. Request read scopes openid and profile by default; request commander:control only with explicit consent. Never allow anonymous tools/call. Verify that each tool appears in the management page tool scan, then connect the existing plugin and retest in a new mobile conversation.

Acceptance tests: anonymous initialize and tools/list return only static schemas; anonymous tools/call returns 401; an authenticated read-only token cannot call desktop_action; a control token still requires a configured subject/device grant. No alternative connector is used. CI artifacts are uploaded even when tests fail, and matrix fail-fast is disabled.
