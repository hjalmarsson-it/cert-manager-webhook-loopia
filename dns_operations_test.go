package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	loopia "github.com/jonlil/loopia-go"
)

type fakeRPC struct {
	records      []loopia.Record
	calls        []string
	failMethod   string
	statusMethod string
	noRecord     bool
}

func (f *fakeRPC) Call(method string, args []interface{}, reply interface{}) error {
	f.calls = append(f.calls, method)
	if args[0] != "example.com" || args[1] != "_acme-challenge" {
		return errors.New("unexpected test target")
	}
	if method == f.failMethod {
		return errors.New("fake fault with secret-marker")
	}
	if method == f.statusMethod {
		*reply.(*string) = "fake status with secret-marker"
		return nil
	}
	switch method {
	case "getZoneRecords":
		*reply.(*[]loopia.Record) = append([]loopia.Record(nil), f.records...)
	case "addZoneRecord":
		*reply.(*string) = "OK"
		if !f.noRecord {
			r := *args[2].(*loopia.Record)
			r.ID = 100
			for _, existing := range f.records {
				if existing.ID >= r.ID {
					r.ID = existing.ID + 1
				}
			}
			f.records = append(f.records, r)
		}
	case "removeZoneRecord":
		*reply.(*string) = "OK"
		id := args[2].(int64)
		for i, r := range f.records {
			if r.ID == id {
				f.records = append(f.records[:i], f.records[i+1:]...)
				break
			}
		}
	default:
		return errors.New("unexpected mutation")
	}
	return nil
}

func TestPresentAndCleanupPreserveOtherRecords(t *testing.T) {
	original := []loopia.Record{{ID: 1, Type: "TXT", Value: "other-challenge"}, {ID: 2, Type: "CNAME", Value: "other.example.com."}, {ID: 3, Type: "A", Value: "192.0.2.1"}}
	f := &fakeRPC{records: append([]loopia.Record(nil), original...)}
	for i := 0; i < 2; i++ {
		if err := presentTXT(f, "example.com", "_acme-challenge", "our-key"); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.records) != 4 || f.records[3].TTL != LoopiaMinTtl || f.records[3].Value != "our-key" {
		t.Fatalf("unexpected records: %#v", f.records)
	}
	for i := 0; i < 2; i++ {
		if err := cleanupTXT(f, "example.com", "_acme-challenge", "our-key"); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(f.records, original) {
		t.Fatalf("unrelated records changed: %#v", f.records)
	}
	want := []string{"getZoneRecords", "addZoneRecord", "getZoneRecords", "getZoneRecords", "getZoneRecords", "removeZoneRecord", "getZoneRecords"}
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("unexpected calls: %v", f.calls)
	}
}

func TestCleanupNoMatchingRecordNeverWrites(t *testing.T) {
	for _, records := range [][]loopia.Record{nil, {{ID: 1, Type: "TXT", Value: "other"}}, {{ID: 2, Type: "CNAME", Value: "our-key"}}} {
		f := &fakeRPC{records: records}
		if err := cleanupTXT(f, "example.com", "_acme-challenge", "our-key"); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(f.calls, []string{"getZoneRecords"}) {
			t.Fatalf("unexpected write: %v", f.calls)
		}
	}
}

func TestPresentAndCleanupErrors(t *testing.T) {
	for _, tc := range []struct {
		name     string
		cleanup  bool
		fail     string
		status   string
		noRecord bool
		want     []string
	}{
		{"present lookup", false, "getZoneRecords", "", false, []string{"getZoneRecords"}},
		{"present write fault", false, "addZoneRecord", "", false, []string{"getZoneRecords", "addZoneRecord"}},
		{"present non-OK", false, "", "addZoneRecord", false, []string{"getZoneRecords", "addZoneRecord"}},
		{"present missing verification", false, "", "", true, []string{"getZoneRecords", "addZoneRecord", "getZoneRecords"}},
		{"cleanup lookup", true, "getZoneRecords", "", false, []string{"getZoneRecords"}},
		{"cleanup write fault", true, "removeZoneRecord", "", false, []string{"getZoneRecords", "removeZoneRecord"}},
		{"cleanup non-OK", true, "", "removeZoneRecord", false, []string{"getZoneRecords", "removeZoneRecord"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeRPC{failMethod: tc.fail, statusMethod: tc.status, noRecord: tc.noRecord}
			if tc.cleanup {
				f.records = []loopia.Record{{ID: 1, Type: "TXT", Value: "our-key"}}
			}
			op := presentTXT
			if tc.cleanup {
				op = cleanupTXT
			}
			err := op(f, "example.com", "_acme-challenge", "our-key")
			if err == nil || strings.Contains(err.Error(), "secret-marker") {
				t.Fatalf("missing or unsafe error: %v", err)
			}
			if !reflect.DeepEqual(f.calls, tc.want) {
				t.Fatalf("unexpected calls: %v", f.calls)
			}
		})
	}
}

func TestCleanupRemovesAllMatchingDuplicatesOnly(t *testing.T) {
	f := &fakeRPC{records: []loopia.Record{{ID: 1, Type: "TXT", Value: "our-key"}, {ID: 2, Type: "TXT", Value: "other"}, {ID: 3, Type: "TXT", Value: "our-key"}}}
	if err := cleanupTXT(f, "example.com", "_acme-challenge", "our-key"); err != nil {
		t.Fatal(err)
	}
	if len(f.records) != 1 || f.records[0].ID != 2 {
		t.Fatalf("unexpected records: %#v", f.records)
	}
}

func TestChallengeTarget(t *testing.T) {
	for _, tc := range []struct{ zone, fqdn, key, allowed, want string }{
		{"example.com.", "_acme-challenge.example.com.", "key", "example.com", "_acme-challenge"},
		{"example.com.", "_acme-challenge.noc.example.com.", "key", "example.com", "_acme-challenge.noc"},
		{"EXAMPLE.COM.", "_ACME-CHALLENGE.EXAMPLE.COM.", "key", "example.com", "_acme-challenge"},
		{"example.com.", "_acme-challenge.example.com.", "", "example.com", ""},
		{"example.com.", "_acme-challenge.evil-example.com.", "key", "example.com", ""},
		{"example.com.", "example.com.", "key", "example.com", ""},
		{"example.com.", "www.example.com.", "key", "example.com", ""},
		{"example.com.", "_acme-challenge.example.com.", "key", "other.com", ""},
		{"example.com.", "_acme-challenge.example.com.", "key", "", ""},
		{"example.com.", "_acme-challenge..example.com.", "key", "example.com", ""},
		{"example.com", "_acme-challenge.example.com.", "key", "example.com", ""},
	} {
		sub, domain, err := challengeTarget(tc.zone, tc.fqdn, tc.key, tc.allowed)
		if tc.want == "" {
			if err == nil {
				t.Errorf("accepted invalid target %q", tc.fqdn)
			}
		} else if err != nil || sub != tc.want || domain != "example.com" {
			t.Errorf("unexpected target: %q %q %v", sub, domain, err)
		}
	}
}
