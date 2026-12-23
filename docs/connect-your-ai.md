# Connect your AI

Nabu Commander has one address for every AI client:

```
https://link.nabuxai.com/mcp
```

The client signs in as you. It sees the computers you linked yourself and nothing else.

## Has anybody tried it?

This page describes the server in this repository. On 2026-12-23 **Claude Code** worked with it through a personal token, from finding the computer to clicking and typing, on a computer that existed only in memory. The official MCP client library did the same. **Nobody has connected the other clients to this version yet**: not ChatGPT, Claude on the web or phone, Gemini CLI, Codex or Cursor. Their settings come from the documentation of each client. When a step differs from what you see, trust the client and tell us. The current state is in [CAPABILITIES.md](CAPABILITIES.md).

## Two ways to sign in

**With your Nabu account.** The client opens the Nabu sign-in page in a browser. You need nothing else. This works only for clients whose return address NabuAuth knows.

**With a personal token.** For every client that can send a header. In your workspace open "Connect your AI" and create a token. It looks like `nbc_` followed by letters and digits, and it is shown once.

- Give each client its own token, with a name you recognise. You can have 10.
- Choose what it may do:
  - *See your devices and results* is always included.
  - *Ask your devices to do things* covers opening a web page, an app or a folder.
  - *Remote control* is offered only when the server has it switched on. Each computer must allow it as well, in its own settings. For macOS, Linux, Android and iPhone it is in preparation.
- Set an end date if you can.
- Revoke a token when you stop using a client or think somebody saw the token. It stops working at its next request.

A token is as good as a password for your computers. Do not put it into a chat, a repository or a screenshot. The server keeps only a fingerprint of it and cannot show it again.

## ChatGPT

Add a custom MCP server with the address above and choose OAuth. ChatGPT asks you to sign in to Nabu the first time it uses a tool.

## Claude (web, desktop, phone)

1. Add a custom connector with the URL `https://link.nabuxai.com/mcp`.
2. Choose to use your own OAuth client. Client ID: `nabu-commander-chatgpt`. Leave the secret empty. The name is historical; it is the right one for Claude too.
3. Sign in to Nabu when Claude asks.

If your Claude lets you set a request header instead, a personal token works as well: header `Authorization`, value `Bearer nbc_YOUR_TOKEN`. Use a token only on a personal plan. On a shared plan, everybody who uses the connector would act on your computers as you.

## Claude Code

```
claude mcp add --transport http nabu-commander https://link.nabuxai.com/mcp --header "Authorization: Bearer nbc_YOUR_TOKEN"
```

## Gemini CLI

```
gemini mcp add --transport http --header "Authorization: Bearer nbc_YOUR_TOKEN" nabu-commander https://link.nabuxai.com/mcp
```

The token is written into a settings file as it is. Without `--scope user` that file lies in the current project folder, so do not commit it.

## Codex

Put the token into the environment variable `NABU_COMMANDER_TOKEN`, then add to `~/.codex/config.toml`:

```toml
[mcp_servers.nabu-commander]
url = "https://link.nabuxai.com/mcp"
bearer_token_env_var = "NABU_COMMANDER_TOKEN"
```

## Cursor

Put the token into the environment variable `NABU_COMMANDER_TOKEN`, then add to `~/.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "nabu-commander": {
      "url": "https://link.nabuxai.com/mcp",
      "headers": { "Authorization": "Bearer ${env:NABU_COMMANDER_TOKEN}" }
    }
  }
}
```

## Any other client

It needs the transport "Streamable HTTP" (some call it `http`), the address above and one header: `Authorization: Bearer nbc_YOUR_TOKEN`. The server speaks MCP 2025-03-26, 2025-06-18 and 2025-11-25. It answers every POST with one JSON body and has no event stream.

## When it does not work

| You see | Reason |
|---|---|
| 401, or "Sign in to Nabu Commander Cloud to continue" | No token arrived, or it is wrong, expired or revoked. Check the header, or create a new token. |
| "does not include the permission" | The token may not do this. Create one with the permission. |
| 400 `unsupported MCP-Protocol-Version` | The client insists on a protocol version this server does not speak. |
| 429 | Too many wrong credentials came from your network. Wait as long as `Retry-After` says. |
| 503 | The Nabu sign-in service does not answer. Personal tokens keep working. |
| The device list is empty | The client signed in with another Nabu account than the one your computers belong to. |

## For whoever runs the server

All variables are optional.

| Variable | Effect |
|---|---|
| `NABU_MCP_OAUTH_CLIENT_IDS` | OAuth clients whose tokens are accepted, separated by commas. Replaces the default `nabu-commander-chatgpt`, so repeat that one. List only clients that are used for Nabu Commander alone. |
| `NABU_MCP_TOKENS=0` | Refuses every personal token at once and switches off the token routes. |
| `NABU_MCP_CONTROL_SCOPE` | Name of an OAuth scope that a signed-in client needs for remote control. Without it every signed-in client may ask for a session. |
| `NABU_MCP_REQUIRE_RESOURCE_AUD=1` | Accepts only OAuth tokens issued for this address. Leave it off until NabuAuth issues such tokens. |
| `NABU_MCP_CHALLENGE_STATUS=200` | Answers a tool call without a credential with HTTP 200 for every client. By default only ChatGPT gets 200, and all others get the 401 they need to start a sign-in. |
| `NABU_MCP_LEGACY_LENIENT=1` | Way back to the checks of version 0.6: a credential counts for tool calls only, the protocol header is not checked, and wrong credentials are not limited. |

The reverse proxy must set `X-Real-IP` to the address of the caller and overwrite what the caller sent. Without that header nobody is limited after wrong credentials.
