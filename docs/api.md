# HTTP API

`slpc serve` exposes the contract the Android app and the browser extension
share. Every request except `/healthz` needs `Authorization: Bearer
$SLPC_API_TOKEN`.

Bind it to a private interface. The service holds the SimpleLogin API key and
an unlocked Proton keyring; the clients hold neither.

Shapes are normative here; behaviour, status codes and compatibility rules are
normative in [contract.md](contract.md).

## `POST /reverse-alias`

Create or find the reverse alias for a contact, and write its Proton card.
Idempotent: an existing contact comes back with `existed: true` and no second
reverse alias is minted.

```json
{ "alias": "shop@alias.dom", "contact": "bob@example.com" }
```

```json
{
  "alias": "shop@alias.dom",
  "contact": "bob@example.com",
  "reverse_alias": "bob_at_example_com_a8f3k@simplelogin.co",
  "existed": false
}
```

`402` means the SimpleLogin plan forbids reverse aliases; the body carries
SimpleLogin's wording. `502` covers upstream failures.

## `GET /aliases`

The alias list the pickers filter as you type.

```json
{ "aliases": [{ "id": 1, "email": "shop@alias.dom", "name": "", "note": "", "enabled": true }] }
```

## `POST /aliases`

Create an alias, for when the address you want does not exist yet.

```json
{ "prefix": "sailing", "domain": "nwo.pm", "note": "" }
```

`domain` picks among the suffixes SimpleLogin offers; omit it to take the first.
Returns the new alias.

## `GET /healthz`

`200`, unauthenticated.
