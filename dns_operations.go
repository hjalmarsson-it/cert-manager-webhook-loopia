package main

import (
	"errors"
	"fmt"
	"strings"

	loopia "github.com/jonlil/loopia-go"
	"k8s.io/apimachinery/pkg/util/validation"
)

type rpcCaller interface {
	Call(method string, args []interface{}, reply interface{}) error
}

// Do not return remote-controlled faults in cert-manager resource status.
func listRecords(api rpcCaller, domain, subdomain string) ([]loopia.Record, error) {
	var records []loopia.Record
	if err := api.Call("getZoneRecords", []interface{}{domain, subdomain}, &records); err != nil {
		return nil, errors.New("Loopia getZoneRecords failed")
	}
	return records, nil
}

func mutateRecord(api rpcCaller, method string, args []interface{}) error {
	var status string
	if err := api.Call(method, args, &status); err != nil {
		return fmt.Errorf("Loopia %s failed", method)
	}
	if status != "OK" {
		return fmt.Errorf("Loopia %s returned a non-OK status", method)
	}
	return nil
}

func presentTXT(api rpcCaller, domain, subdomain, key string) error {
	records, err := listRecords(api, domain, subdomain)
	if err != nil {
		return err
	}
	for _, record := range records {
		if record.Type == "TXT" && record.Value == key {
			return nil
		}
	}
	record := loopia.Record{TTL: LoopiaMinTtl, Type: "TXT", Value: key}
	if err := mutateRecord(api, "addZoneRecord", []interface{}{domain, subdomain, &record}); err != nil {
		return err
	}
	records, err = listRecords(api, domain, subdomain)
	if err != nil {
		return err
	}
	for _, record := range records {
		if record.Type == "TXT" && record.Value == key && record.ID > 0 {
			return nil
		}
	}
	return errors.New("Loopia addZoneRecord succeeded but the TXT record could not be verified")
}

func cleanupTXT(api rpcCaller, domain, subdomain, key string) error {
	records, err := listRecords(api, domain, subdomain)
	if err != nil {
		return err
	}
	for _, record := range records {
		if record.Type == "TXT" && record.Value == key {
			if record.ID <= 0 {
				return errors.New("Loopia returned an invalid TXT record ID")
			}
			if err := mutateRecord(api, "removeZoneRecord", []interface{}{domain, subdomain, record.ID}); err != nil {
				return err
			}
		}
	}
	// Never remove the subdomain, even when it appeared empty.
	return nil
}

// Restrict writes to ACME TXT owners within the explicitly configured zone.
func challengeTarget(zone, fqdn, key, allowedZone string) (subdomain, domain string, err error) {
	invalid := errors.New("invalid or unauthorized DNS challenge target")
	if key == "" || strings.TrimSpace(key) != key || strings.ContainsAny(key, " \t\r\n") {
		return "", "", invalid
	}
	if !strings.HasSuffix(zone, ".") || !strings.HasSuffix(fqdn, ".") {
		return "", "", invalid
	}
	domain = strings.ToLower(strings.TrimSuffix(zone, "."))
	allowedZone = strings.ToLower(strings.TrimSuffix(allowedZone, "."))
	name := strings.ToLower(strings.TrimSuffix(fqdn, "."))
	if domain != allowedZone || len(validation.IsDNS1123Subdomain(domain)) != 0 || !strings.HasSuffix(name, "."+domain) || len(name) > 253 {
		return "", "", invalid
	}
	subdomain = strings.TrimSuffix(name, "."+domain)
	if subdomain != "_acme-challenge" {
		if !strings.HasPrefix(subdomain, "_acme-challenge.") || len(validation.IsDNS1123Subdomain(strings.TrimPrefix(subdomain, "_acme-challenge."))) != 0 {
			return "", "", invalid
		}
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) > 63 {
			return "", "", invalid
		}
	}
	return subdomain, domain, nil
}
