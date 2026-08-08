package engine

import (
	"testing"

	"github.com/nimser/simplelogin-proton-contacts/internal/sl"
)

func TestLabelCarriesRealAddressAndAlias(t *testing.T) {
	alias := sl.Alias{Email: "shop@alias.dom"}

	cases := map[string]struct {
		contact sl.Contact
		want    string
	}{
		"named contact": {
			sl.Contact{
				Email:        "bob@example.com",
				ReverseAlias: "Bob Smith | bob at example.com <abc@sl.co>",
			},
			"Bob Smith (bob@example.com \u00b7 via shop@alias.dom)",
		},
		"nameless contact": {
			sl.Contact{
				Email:        "bob@example.com",
				ReverseAlias: "bob at example.com <abc@sl.co>",
			},
			"bob@example.com \u00b7 via shop@alias.dom",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := label(tc.contact, alias); got != tc.want {
				t.Fatalf("label() = %q, want %q", got, tc.want)
			}
		})
	}
}

// The card must never carry the real address as an address, only as text, so
// selecting it in a composer cannot put anything but the reverse alias on the
// wire.
func TestCardInputAddressesOnlyTheReverseAlias(t *testing.T) {
	in := cardInput(
		sl.Alias{Email: "shop@alias.dom"},
		sl.Contact{ID: 42, Email: "bob@example.com", ReverseAliasAddress: "abc@sl.co"},
	)

	if in.ReverseAlias != "abc@sl.co" {
		t.Fatalf("ReverseAlias = %q", in.ReverseAlias)
	}
	if in.UID() != "slpc:42" {
		t.Fatalf("UID() = %q", in.UID())
	}
}

func TestFingerprintChangesWithContents(t *testing.T) {
	base := cardInput(sl.Alias{Email: "a@x.io"}, sl.Contact{ID: 1, Email: "b@y.io", ReverseAliasAddress: "r@sl.co"})
	moved := cardInput(sl.Alias{Email: "c@x.io"}, sl.Contact{ID: 1, Email: "b@y.io", ReverseAliasAddress: "r@sl.co"})

	if base.Fingerprint() == moved.Fingerprint() {
		t.Fatal("fingerprint ignored the alias change, so a re-aliased contact would never resync")
	}
	if base.Fingerprint() != cardInput(sl.Alias{Email: "a@x.io"}, sl.Contact{ID: 1, Email: "b@y.io", ReverseAliasAddress: "r@sl.co"}).Fingerprint() {
		t.Fatal("fingerprint is unstable, so every sync would rewrite every card")
	}
}
