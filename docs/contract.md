# Contract

What every component promises, and how anyone can check it holds. A milestone
is done when its checks pass on someone else's machine, not when the code is
written.

## 1. Invariants

These hold in every component and every version. A change that breaks one is a
different product, not a new release.

| #  | Invariant                                                                                             | Enforced by                                                        |
| -- | ----------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------ |
| I1 | A card written here carries exactly one address: the reverse alias.                                     | `protonx.buildCards`; `TestCardInputAddressesOnlyTheReverseAlias`    |
| I2 | The real address appears only as display text, never as a selectable address.                           | `engine.label`; `TestLabelCarriesRealAddressAndAlias`                |
| I3 | Only cards whose `UID` starts `slpc:` are created, updated or deleted. Hand-made contacts are untouched. | `protonx.UIDPrefix`, `protonx.Owned`                                 |
| I4 | A (contact, alias) pair never gets a second reverse alias.                                              | SimpleLogin's idempotent create; `TestCreateContactReturnsExisting`  |
| I5 | Alias choice is explicit. Nothing is inferred from recipient domain, history or note text.              | No such code path exists; see docs/design.md, "Deliberate omissions" |
| I6 | The SimpleLogin key and the Proton session stay in the service. Clients hold a bearer token only.       | `api.Server.authenticated`; clients take `SLPC_API_TOKEN`            |
| I7 | Failure is loud. A revoked session, a plan refusal or an upstream error stops the operation and says so. | `protonx.ErrDeauthenticated`, `sl.ErrCannotCreateReverseAlias`       |

I1 and I2 together are the safety property: selecting one of these cards in any
composer can only put the reverse alias on the wire.

## 2. HTTP surface

`docs/api.md` is normative for shapes. This section is normative for behaviour.

**Compatibility.** Within `0.x`, fields may be added; existing field names,
types and meanings do not change. Anything else is a new path prefix, not a
silent edit — the Android app updates on its own schedule and must keep working
against an older service.

**Status codes.**

| Code  | Meaning                                          | Client behaviour                                  |
| ----- | ------------------------------------------------ | ------------------------------------------------- |
| `200` | Done. `existed` says whether it already existed. | Replace the selection with `reverse_alias`.       |
| `400` | Malformed body.                                  | Bug; report it.                                   |
| `401` | Bad or missing bearer token.                     | Prompt for re-pairing.                            |
| `402` | The SimpleLogin plan forbids reverse aliases.    | Show `error` verbatim. Never retry.               |
| `502` | Upstream (SimpleLogin or Proton) failed.         | Show `error`. Retry is safe: creation is idempotent. |

**Timing.** `POST /reverse-alias` performs two upstream round trips
(SimpleLogin, then Proton). Clients budget 10s and must not fire a second
request while one is in flight for the same pair.

## 3. Definition of done

### M1 — Go core

- [x] `go vet ./... && go test ./...` clean; `gofmt -l .` empty.
- [x] `slpc` refuses to act without a session instead of half-working.
- [ ] `slpc login` completes against the real account, TOTP included.
- [ ] `slpc sync` run twice: the second reports `created=0 updated=0 deleted=0`.
- [ ] A synced contact appears in Proton Mail web *and* Android autocomplete,
      found by typing the real address, and inserts the reverse alias.
- [ ] A contact deleted in SimpleLogin disappears from Proton on the next sync.
- [ ] `slpc serve` answers `GET /healthz` `200` and `GET /aliases` `401`
      without a token.

M1 is not done. The last five need real credentials.

### M2 — Android

- [ ] Selecting a typed address in Proton's composer shows both actions in the
      selection toolbar.
- [ ] The instant action replaces the selection with the reverse alias in under
      3 seconds on a cold app.
- [ ] The picker filters aliases by substring and creates
      `<typed>@nwo.pm` when nothing matches.
- [ ] Clipboard fallback works when the composer offers no toolbar action, and
      is reachable in one tap from the home screen.
- [ ] A `402` surfaces SimpleLogin's own wording; a network failure never
      leaves the field half-edited.
- [ ] The bearer token is stored in `EncryptedSharedPreferences` or the
      Keystore, never in plain preferences, and the app requests no permission
      beyond `INTERNET`.
- [ ] An end-to-end send: pick a stranger's address, mint, send, and the reply
      arrives at the mailbox behind the alias.

### M3 — Extension

- [ ] Both commands work in Proton Mail web's recipient field.
- [ ] Ships unbundled: the reviewed source is the shipped source.
- [ ] Host permissions limited to `mail.proton.me` and the service origin.
- [ ] Same `402` and failure behaviour as Android.

## 4. Out of scope for 0.1.0

Named so nobody has to guess whether they were forgotten:

- Alias suggestion from recipient domain or history (see I5).
- Suffix choice beyond the default domain.
- Google Play (see docs/releases.md), iOS, desktop mail clients.
- Proton → SimpleLogin direction: editing a card here changes nothing upstream.
- More than one SimpleLogin or Proton account per service instance.
- Contact names sourced from Proton; the label comes from SimpleLogin only.

## 5. Acceptance

The whole system is accepted when, on a phone that has never seen the address:

1. Type a stranger's address in Proton's composer, trigger the action, send.
2. The recipient's reply lands in the mailbox behind the chosen alias.
3. Their name, typed into the composer a week later on the web, autocompletes to
   the reverse alias with no further action.

Step 3 is the point of the whole thing: the manual step happens once per person,
ever.
