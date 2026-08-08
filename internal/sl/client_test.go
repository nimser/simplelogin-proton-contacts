package sl

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestContactAddressFallsBackToDisplayForm(t *testing.T) {
	cases := map[string]struct {
		contact Contact
		want    string
	}{
		"explicit field": {
			Contact{ReverseAliasAddress: "abc@sl.co", ReverseAlias: "bob at example.com <abc@sl.co>"},
			"abc@sl.co",
		},
		"parsed from display": {
			Contact{ReverseAlias: "bob at example.com <abc@sl.co>"},
			"abc@sl.co",
		},
		"bare address": {
			Contact{ReverseAlias: "abc@sl.co"},
			"abc@sl.co",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := tc.contact.Address(); got != tc.want {
				t.Fatalf("Address() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAliasesPaginatesUntilEmpty(t *testing.T) {
	pages := map[string]string{
		"0": `{"aliases":[{"id":1,"email":"a@x.io"},{"id":2,"email":"b@x.io"}]}`,
		"1": `{"aliases":[{"id":3,"email":"c@x.io"}]}`,
		"2": `{"aliases":[]}`,
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authentication") != "key" {
			t.Errorf("missing api key header")
		}
		body, ok := pages[r.URL.Query().Get("page_id")]
		if !ok {
			t.Errorf("unexpected page %q", r.URL.Query().Get("page_id"))
		}
		w.Write([]byte(body))
	}))
	defer srv.Close()

	aliases, err := New(srv.URL, "key").Aliases(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(aliases) != 3 {
		t.Fatalf("got %d aliases, want 3", len(aliases))
	}
	if aliases[2].Email != "c@x.io" {
		t.Fatalf("last alias = %q", aliases[2].Email)
	}
}

func TestCreateContactReportsPlanLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"error":"Please upgrade to create a reverse-alias"}`))
	}))
	defer srv.Close()

	_, err := New(srv.URL, "key").CreateContact(context.Background(), 1, "bob@example.com")
	if !errors.Is(err, ErrCannotCreateReverseAlias) {
		t.Fatalf("err = %v, want ErrCannotCreateReverseAlias", err)
	}
}

func TestCreateContactReturnsExisting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"id":7,"contact":"bob@example.com","reverse_alias_address":"abc@sl.co","existed":true}`))
	}))
	defer srv.Close()

	contact, err := New(srv.URL, "key").CreateContact(context.Background(), 1, "bob@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if !contact.Existed || contact.Address() != "abc@sl.co" {
		t.Fatalf("contact = %+v", contact)
	}
}
