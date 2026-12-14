# Security

## Reporting

Please report vulnerabilities privately through GitHub's
"Report a vulnerability" (Security tab), not in public issues.

## Model

- ankitool talks only to the AnkiConnect URL you configure
  (`ANKICONNECT_URL`, default `http://127.0.0.1:8765`). It never scans ports or
  tries other addresses, so your API key is only sent there.
- Set an AnkiConnect `apiKey`. Without one, other local programs and web
  pages may be able to call AnkiConnect.
- Keep AnkiConnect bound to `127.0.0.1`.
- The MCP server runs over stdio, opens no ports, and exposes no tool that
  deletes, edits or reschedules. Keep approval on for `add_card` and `sync`.
- `ankitool port --kill` is CLI-only, asks before stopping anything, refuses
  PID 1 and other users' processes, and is never reachable from MCP.
- Card content returned to an agent is data from your collection. Treat text
  in cards as untrusted input to the agent.
