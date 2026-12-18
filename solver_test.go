package main

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/cert-manager/cert-manager/pkg/acme/webhook/apis/acme/v1alpha1"
	loopia "github.com/jonlil/loopia-go"
	corev1 "k8s.io/api/core/v1"
	extapi "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func testRequest(key string) *v1alpha1.ChallengeRequest {
	return &v1alpha1.ChallengeRequest{
		ResolvedZone: "example.com.", ResolvedFQDN: "_acme-challenge.example.com.",
		Key: key, ResourceNamespace: "cert-manager",
		Config: &extapi.JSON{Raw: []byte(`{"usernameSecretKeyRef":{"name":"loopia-credentials","key":"username"},"passwordSecretKeyRef":{"name":"loopia-credentials","key":"password"}}`)},
	}
}

func fakeSecret(data map[string][]byte) *corev1.Secret {
	return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "loopia-credentials", Namespace: "cert-manager"}, Data: data}
}

type testClosableRPC struct {
	*fakeRPC
	closed *int
}

func (r testClosableRPC) Close() error { (*r.closed)++; return nil }

func TestSolverConcurrentChallenges(t *testing.T) {
	f := &fakeRPC{records: []loopia.Record{{ID: 1, Type: "TXT", Value: "foreign"}}}
	closed, opened := 0, 0
	c := &loopiaDNSProviderSolver{allowedZone: "example.com", client: fake.NewSimpleClientset(fakeSecret(map[string][]byte{"username": []byte("fake-user"), "password": []byte("fake-password")}))}
	c.openRPC = func(creds *credential) (closableRPC, error) {
		if creds.Username != "fake-user" || creds.Password != "fake-password" {
			return nil, errors.New("wrong test credentials")
		}
		opened++
		return testClosableRPC{fakeRPC: f, closed: &closed}, nil
	}
	var wg sync.WaitGroup
	for _, key := range []string{"first", "second", "first", "second"} {
		wg.Add(1)
		go func(key string) {
			defer wg.Done()
			if err := c.Present(testRequest(key)); err != nil {
				t.Error(err)
			}
		}(key)
	}
	wg.Wait()
	if len(f.records) != 3 {
		t.Fatalf("unexpected records: %#v", f.records)
	}
	for _, key := range []string{"first", "first"} {
		wg.Add(1)
		go func(key string) {
			defer wg.Done()
			if err := c.CleanUp(testRequest(key)); err != nil {
				t.Error(err)
			}
		}(key)
	}
	wg.Wait()
	if len(f.records) != 2 || f.records[0].Value != "foreign" || f.records[1].Value != "second" {
		t.Fatalf("unrelated records changed: %#v", f.records)
	}
	if opened != 6 || closed != opened {
		t.Fatalf("client lifecycle mismatch: opened %d closed %d", opened, closed)
	}
}

func TestSolverRejectsMissingCredentialsBeforeRPC(t *testing.T) {
	for _, data := range []map[string][]byte{nil, {"username": []byte("fake-user")}, {"username": []byte("fake-user"), "password": []byte("")}} {
		c := &loopiaDNSProviderSolver{allowedZone: "example.com", client: fake.NewSimpleClientset(fakeSecret(data))}
		c.openRPC = func(*credential) (closableRPC, error) { t.Fatal("unexpected RPC client"); return nil, nil }
		if err := c.Present(testRequest("key")); err == nil || strings.Contains(err.Error(), "fake-user") {
			t.Fatalf("missing or unsafe error: %v", err)
		}
	}
	c := &loopiaDNSProviderSolver{allowedZone: "example.com", client: fake.NewSimpleClientset()}
	c.openRPC = func(*credential) (closableRPC, error) { t.Fatal("unexpected RPC client"); return nil, nil }
	if err := c.Present(testRequest("key")); err == nil {
		t.Fatal("accepted missing Secret")
	}
}

func TestSolverRejectsInvalidTargetBeforeCredentials(t *testing.T) {
	c := &loopiaDNSProviderSolver{allowedZone: "example.com"}
	ch := testRequest("key")
	ch.ResolvedFQDN = "_acme-challenge.other.example."
	if err := c.Present(ch); err == nil || err.Error() != "invalid or unauthorized DNS challenge target" {
		t.Fatalf("unexpected error: %v", err)
	}
}
