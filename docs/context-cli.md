# Nabu Commander 0.6.14 • Local context commands

Run from the project directory. These commands are opt-in. Existing remote permissions, desktop sessions, Codex configuration and auto-compaction defaults are unchanged. No background worker is installed.

    nabu-commander context find -bytes 2400 auth login
    nabu-commander context focus -go-file src/main.go -symbols Result
    nabu-commander context run -dry-run -tier auto "find the auth handler" auth
    nabu-commander context run -tier design -go-file src/main.go -symbols maxOutput,limited,Write "Review truncation"
    nabu-commander context compact -bytes 1200 < result.json
    nabu-commander context mcp

Find ranks tracked filenames from Git, prioritizing matching tests. Results can be partial. The local stdio MCP tool nabu_context takes query and optional bytes. It reuses the parsed path list only while the Git output remains identical. Launch it in a trusted project. It lists filenames only. Filtering common secret names is best effort. No MCP method reads file contents or starts Codex.

Focus extracts complete Go declarations within the working directory. Grouped declarations include adjacent specs. Missing or ambiguous names and oversized selections fail closed. Review the selection with focus or dry-run before sending code to a model. Supplying a Go file selects declarations instead of keyword results.

Run uses the installed Codex CLI and its policies. It sends the task and selected data, recommends minimal changes and targeted tests, and preserves native session compaction. Auto uses keyword heuristics. Explicit tiers lookup, build, design select gpt-6-luna/low, gpt-6.2-astra/medium and gpt-6.3-astra/xhigh. Use -model to override for account availability. Choose design explicitly for sensitive changes. No parallel workers. The byte limit applies to injected context, not total usage.

Compact previews a Commander Result JSON object (max 2 MiB), preserving exit status and original truncation flag, prioritizing errors and deduplicating lines. The preview may itself be clipped. Keep raw logs. Binary attachments are omitted.

Manual CLI archives contain a standalone executable. They do not replace a signed desktop app or OTA manifest. Check SHA256SUMS before use. Remove the standalone executable to roll back.

On Windows, local starts the browser and Android QA stdio server. Preserve browser/node_modules next to the executable or pass --browser-entry. Real phones require --allow-phones. On Linux and macOS, local still starts the private gateway.
