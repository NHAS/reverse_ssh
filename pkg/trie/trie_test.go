package trie

import (
	"slices"
	"strings"
	"testing"
)

func TestSimpleAdd(t *testing.T) {
	nt := NewTrie()

	nt.Add("hello world is jordan")
	nt.Add("hello frank")
	nt.Add("Yeet Yeet Yeet")
	nt.Add("Yeet Yoot")
	nt.Add("Yapple")
	nt.Add("apple")

	s := nt.PrefixMatch("hel")

	if len(s) != 2 {
		t.Log("Number of matches for 'hel' != 2")
		t.FailNow()
	}

	found := false
	for _, m := range s {
		found = found || strings.Contains(m, "lo world is jordan")
	}

	if !found {
		t.Log("Did not find the completion required")
		t.FailNow()
	}
}

func TestSimpleRemove(t *testing.T) {
	nt := NewTrie()

	nt.Add("hello world is jordan")
	nt.Add("hello frank")
	nt.Add("Yeet Yeet Yeet")
	nt.Add("Yeet Yoot")
	nt.Add("Yapple")
	nt.Add("apple")

	nt.Remove("ap")

	if len(nt.getAll()) != 6 {
		t.Log("Removing of non-existant item caused length change")
		t.FailNow()
	}

	before := nt.getAll()

	nt.Remove("apple")

	after := nt.getAll()

	for _, n := range before {
		found := slices.Contains(after, n)

		if !found && n != "apple" {
			t.Logf("Removed wrong item...? %q\n", n)
			t.FailNow()
		}

	}
}

func TestRemoveLongerThanStored(t *testing.T) {
	nt := NewTrie()

	nt.Add("apple")
	nt.Add("banana")

	// "applesauce" was never added, removing it must not remove "apple"
	nt.Remove("applesauce")

	got := nt.PrefixMatch("app")
	if len(got) != 1 || got[0] != "apple" {
		t.Fatalf("removing a non-existent longer string changed the trie, PrefixMatch(\"app\") = %q", got)
	}
}
