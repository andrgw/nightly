package main

import (
	"flag"
	"reflect"
	"testing"
)

func TestParseAllFindsFlagsAnywhere(t *testing.T) {
	fs := flag.NewFlagSet("nightly", flag.ContinueOnError)
	name := fs.String("name", "", "")
	demo := fs.Bool("demo", false, "")
	pos := parseAll(fs, []string{"join", "k7q2xm4p", "--name", "maya", "--demo"})
	if !reflect.DeepEqual(pos, []string{"join", "k7q2xm4p"}) || *name != "maya" || !*demo {
		t.Fatalf("pos=%v name=%q demo=%v", pos, *name, *demo)
	}
}

func TestBuildVersion(t *testing.T) {
	if v := buildVersion(); v == "" {
		t.Fatal("the version should never be empty")
	}
}

func TestFirstOf(t *testing.T) {
	if got := firstOf("", "rooms.example.com", "https://other"); got != "https://rooms.example.com" {
		t.Errorf("firstOf = %q", got)
	}
	if got := firstOf("", ""); got != "" {
		t.Errorf("firstOf of nothing = %q", got)
	}
}
