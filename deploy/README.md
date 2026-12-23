# Releasing the public gateway

`deploy.sh` is made for the server as it is: one container (`nabu-commander-gateway`, the
`nginx:alpine` image, network `coolify`) that holds nginx on port 8792 and the gateway on
127.0.0.1:8791. Traefik ends TLS in front of it. The files are in `/opt/nabu-commander-gateway`.

**A release needs the owner's yes, every time.** Without `--apply` the script only prints.

```
bash deploy/deploy.sh inspect --host HOST            # look only
bash deploy/deploy.sh plan --host HOST               # print every step
bash deploy/deploy.sh plan --host HOST --apply       # do it; asks for the host name
bash deploy/deploy.sh rollback --host HOST --to STAMP --apply
```

## What a release does

1. Checks the tree (`scripts/verify.sh --quick`) and builds the program.
2. Puts it in its own folder, `releases/STAMP`, beside a copy of `nginx.conf` and `settings.env`.
3. Starts it once without network on a copy of the state. If it does not answer, the release ends
   here and the live container was not touched.
4. Stops the live container, copies `state.json` to `releases/STAMP/state.json.before`, and starts
   the new container under the same name. The site is away for some seconds. Linked devices
   connect again by themselves.
5. Asks the public address as a visitor and as an AI client. If an answer is wrong, the old
   container comes back.
6. Removes `state.json.before` when everything was right: a request that was open at that moment
   holds its text. For a longer way back make your own copy first, and remove it later.

The old container stays, stopped, as `nabu-commander-gateway-before-STAMP`. Remove old ones by
hand when the release has run well for some days.

## Settings

`settings.env` in this folder is not secret and goes out with every release. Change it here, not on
the server. The version that ran before 0.7 did not know `NABU_CLOUD_MCP_MODE`; without
`NABU_CLOUD_MCP_MODE=public` a new gateway serves the private grant interface.

Secrets stay on the server and the script neither reads nor prints them:

| Where | Name | For |
|---|---|---|
| `gateway.env` | `NABULINK_ADMIN_TOKEN` | operator access, needed |
| `gateway.env` | `NABUGATE_API_KEY` | `computer_task` and speech; without it they are not offered |
| `state/nabuauth-client-secret` | | sign-in |
| `state/nabupay-service-token` | | subscriptions |

## Order of the first release

1. The gateway with `NABU_CLOUD_CONTROL` left out. Then test the ChatGPT connector and one other
   client. If ChatGPT cannot sign in, try `NABU_MCP_CHALLENGE_STATUS=200`; if a connector that
   worked before fails with an old token, `NABU_MCP_LEGACY_LENIENT=1`.
2. NabuAuth, when it starts to bind tokens to `https://link.nabuxai.com/mcp`. Not before the
   gateway: the version that ran before refuses such tokens. Then `NABU_MCP_REQUIRE_RESOURCE_AUD=1`.
3. The new agents on the computers.
4. `NABU_CLOUD_CONTROL=1`.

After the first release look at one line of `docker logs`: it must begin with the address of the
visitor. If every line has the same private address, Traefik does not pass the address on. The
limit on failed sign-ins would then count all visitors as one, and the limit on open requests in
`nginx.conf` would not work at all.

## Going back

`rollback` starts the container that ran before. The state stays as it is. A gateway older than 0.7
drops personal access tokens at its first save, so after going back their owners have to make new
ones. When a release fails its own check, `state.json.before` in its folder still has them.

## Not tried yet

The script was rehearsed against a stand-in for Docker: a good release, a program that does not
start, one that stops answering after the switch, and a wrong public answer. It has not run against
the real server, and `nginx.conf` has not been read by a real nginx. Step 3 does that first.
