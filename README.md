# simplelogin-proton-contacts

SimpleLogin reverse aliases, usable from Proton Mail's recipient field.

SimpleLogin has no way to search contacts across aliases: to mail someone
through an alias you must remember which alias holds them, open its contact
list, and copy the reverse alias out. Asked about since 2023
([app#2426](https://github.com/simple-login/app/discussions/2426)), still
absent.

This turns every reverse alias into a Proton contact card, so the recipient
field you already type into does the lookup. For someone you have never
contacted, it mints the reverse alias on the spot.

## How it works

Each SimpleLogin contact becomes one Proton contact whose only address is the
reverse alias:

```
Name    Bob Smith (bob@example.com · via shop@alias.dom)
Email   bob_at_example_com_a8f3k@simplelogin.co
```

Typing `Bob`, or `bob@example`, matches the card. The real address appears only
as text in the name, never as a selectable address, so picking the card cannot
put the real one on the wire. When a person is reachable through several
aliases, each pairing is its own card and the name says which is which.

Proton Mail on Android and the web both read Proton Contacts, so one sync
covers every device.

The display name does not reach the recipient. Proton sends it in the `To`
header, but SimpleLogin's reply handler rebuilds the recipient from its own
contact record before delivery
([`email_handler.py:replace_header_when_reply`](https://github.com/simple-login/app/blob/master/email_handler.py)).

## Components

| Path         | What it is                                                     |
| ------------ | -------------------------------------------------------------- |
| `cmd/slpc`   | CLI and API server: the only piece holding credentials          |
| `internal/`  | SimpleLogin client, Proton card writer, reconciler, SQLite state |
| `android/`   | Text-selection action for Proton's composer (not yet written)   |
| `extension/` | Same, for Proton Mail web (not yet written)                     |

Both front ends call the API and hold nothing but a bearer token.

## Usage

```bash
go build ./cmd/slpc

export SLPC_SL_API_KEY=...     # SimpleLogin API key
export SLPC_SECRET=...         # passphrase encrypting the stored Proton session

slpc login                     # once: Proton password + TOTP
slpc sync                      # reconcile every contact into Proton
slpc new bob@example.com --alias shop@alias.dom
slpc serve --addr 127.0.0.1:8099
```

`slpc login` is the only interactive step. Afterwards the refresh token
authenticates unattended; TOTP is not asked again. The mailbox password is
stored alongside it because Proton contacts are end-to-end encrypted and the
keys must be unlocked on every start. Both live in an AES-256-GCM file keyed by
`SLPC_SECRET` (scrypt). If Proton ever revokes the session, sync stops and says
so — it never silently skips.

Free SimpleLogin accounts cannot create reverse aliases; the API answers `402`
quoting SimpleLogin's own refusal rather than failing quietly.

## API

See [docs/api.md](docs/api.md).

## Status

The Go core builds, tests and refuses to half-work; the paths needing real
credentials are unverified. [docs/contract.md](docs/contract.md) holds the
invariants, the API behaviour clients may rely on, and the definition of done
per milestone. [docs/design.md](docs/design.md) explains why the work splits
this way.

## Building

`go build ./...`. The module repeats go-proton-api's `replace` of
`go-resty/resty/v2` with Proton's fork, since a dependency's replace directive
does not apply to the main module.

## License

MIT
