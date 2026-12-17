package main

import (
	"strings"
	"testing"

	"routevpn/internal/tunnel"
)

func TestReplacementRequiresExplicitNext(t *testing.T) {
	const first = "{\"Profile\":\"one\"}\n"
	const next = "{\"Profile\":\"two\",\"Next\":true}\n"
	const update = "{\"Update\":true}\n"
	for input, want := range map[string]string{
		next: "", first + next + update: "one,two,two", first + first: "one",
		first + "{\"Update\":true,\"Next\":true}\n": "one",
		first + "{\"Next\":true}\n":                 "one",
	} {
		requests := make(chan tunnel.Request, 4)
		readRequests(strings.NewReader(input), requests, make(chan struct{}))
		var got []string
		for req := range requests {
			got = append(got, req.Profile)
		}
		if strings.Join(got, ",") != want {
			t.Fatalf("unexpected replacements: %v", got)
		}
	}
}

func TestUpdateWithoutReadingProfileAgain(t *testing.T) {
	const first = "{\"Profile\":\"example\"}\n"
	const update = "{\"Update\":true,\"Rules\":[\"example.org\"],\"AllowIPv6\":true}\n"
	for _, tc := range []struct {
		input string
		want  int
	}{
		{first + update + "{}\n" + first, 2}, {update, 0}, {first + first, 1},
		{first + "{\"Update\":true,\"Profile\":\"other\"}\n", 1},
	} {
		requests := make(chan tunnel.Request, 4)
		readRequests(strings.NewReader(tc.input), requests, make(chan struct{}))
		if len(requests) != tc.want {
			t.Errorf("unexpected number of messages %d", len(requests))
		}
		for r := range requests {
			if r.Profile != "example" || r.Update && (!r.AllowIPv6 || len(r.Rules) != 1) {
				t.Fatal("invalid request")
			}
		}
	}
}
