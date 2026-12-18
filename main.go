package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	cmmeta "github.com/cert-manager/cert-manager/pkg/apis/meta/v1"
	loopia "github.com/jonlil/loopia-go"
	"github.com/kolo/xmlrpc"
	extapi "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/klog/v2"

	"github.com/cert-manager/cert-manager/pkg/acme/webhook"
	"github.com/cert-manager/cert-manager/pkg/acme/webhook/apis/acme/v1alpha1"
	"github.com/cert-manager/cert-manager/pkg/acme/webhook/cmd"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	LoopiaMinTtl = 300 // Loopia requires a TTL of minimum 300 sec.
)

var GroupName = os.Getenv("GROUP_NAME")

func main() {
	if GroupName == "" {
		panic("GROUP_NAME must be specified")
	}

	// This will register our loopia DNS provider with the webhook serving  library, making it available as an API under the provided GroupName.
	// You can register multiple DNS provider implementations with a single webhook, where the Name() method will be used to disambiguate between the different implementations.
	allowedZone := os.Getenv("LOOPIA_ALLOWED_ZONE")
	if allowedZone == "" {
		panic("LOOPIA_ALLOWED_ZONE must be specified")
	}
	cmd.RunWebhookServer(GroupName, &loopiaDNSProviderSolver{allowedZone: allowedZone})
}

// loopiaDNSProviderSolver implements the provider-specific logic needed to 'present' an ACME challenge TXT record for your own DNS provider.
// To do so, it must implement the `github.com/cert-manager/cert-manager/pkg/acme/webhook.Solver` interface.
type loopiaDNSProviderSolver struct {
	client      kubernetes.Interface
	allowedZone string
	dnsMu       sync.Mutex
	openRPC     func(*credential) (closableRPC, error)
}

// Fails to compile if the solver no longer satisfies the cert-manager webhook contract, which is the most common breakage when bumping cert-manager.
var _ webhook.Solver = (*loopiaDNSProviderSolver)(nil)

// Type holding credential.
type credential struct {
	Username string
	Password string
}

// loopiaDNSProviderConfig is a structure that is used to decode into when solving a DNS01 challenge.
// This information is provided by cert-manager, and may be a reference to additional configuration that's needed to solve the challenge for this particular certificate or issuer.
// This typically includes references to Secret resources containing DNS provider credentials, in cases where a 'multi-tenant' DNS solver is being created.
// If you do *not* require per-issuer or per-certificate configuration to be provided to your webhook, you can skip decoding altogether in favour of using CLI flags or similar to provide configuration.
// You should not include sensitive information here. If credentials need to be used by your provider here, you should reference a Kubernetes Secret resource and fetch these credentials using a Kubernetes clientset.
type loopiaDNSProviderConfig struct {
	// These fields will be set by users in the `issuer.spec.acme.dns01.providers.webhook.config` field.
	UsernameSecretKeyRef cmmeta.SecretKeySelector `json:"usernameSecretKeyRef"`
	PasswordSecretKeyRef cmmeta.SecretKeySelector `json:"passwordSecretKeyRef"`
}

// Name is used as the name for this DNS solver when referencing it on the ACME Issuer resource.
// This should be unique **within the group name**, i.e. you can have two solvers configured with the same Name()
// **so long as they do not co-exist within a single webhook deployment**. For example, `cloudflare` may be used as the name of a solver.
func (c *loopiaDNSProviderSolver) Name() string {
	return "loopia"
}

// Present adds only the requested DNS-01 TXT record.
func (c *loopiaDNSProviderSolver) Present(ch *v1alpha1.ChallengeRequest) error {
	return c.runDNS(ch, presentTXT)
}

// CleanUp removes only TXT records matching the challenge key.
func (c *loopiaDNSProviderSolver) CleanUp(ch *v1alpha1.ChallengeRequest) error {
	return c.runDNS(ch, cleanupTXT)
}

type closableRPC interface {
	rpcCaller
	Close() error
}

type authenticatedRPC struct {
	client *xmlrpc.Client
	creds  *credential
}

func (a authenticatedRPC) Call(method string, args []interface{}, reply interface{}) error {
	return a.client.Call(method, append([]interface{}{a.creds.Username, a.creds.Password}, args...), reply)
}

func (a authenticatedRPC) Close() error { return a.client.Close() }

func openLoopiaRPC(creds *credential) (closableRPC, error) {
	client, err := xmlrpc.NewClient(loopia.APIURL, newLoopiaTransport())
	if err != nil {
		return nil, errors.New("unable to initialize Loopia API client")
	}
	return authenticatedRPC{client: client, creds: creds}, nil
}

func (c *loopiaDNSProviderSolver) runDNS(ch *v1alpha1.ChallengeRequest, operation func(rpcCaller, string, string, string) error) error {
	if ch == nil {
		return errors.New("missing challenge request")
	}
	subdomain, domain, err := challengeTarget(ch.ResolvedZone, ch.ResolvedFQDN, ch.Key, c.allowedZone)
	if err != nil {
		return err
	}
	cfg, err := loadConfig(ch.Config)
	if err != nil {
		return errors.New("invalid solver configuration")
	}
	creds, err := c.getCredentials(&cfg, ch.ResourceNamespace)
	if err != nil {
		return err
	}
	// Serialize read/modify operations within the single solver instance.
	c.dnsMu.Lock()
	defer c.dnsMu.Unlock()
	open := c.openRPC
	if open == nil {
		open = openLoopiaRPC
	}
	client, err := open(creds)
	if err != nil {
		return errors.New("unable to initialize Loopia API client")
	}
	defer client.Close()
	return operation(client, domain, subdomain, ch.Key)
}

// Initialize will be called when the webhook first starts.
// This method can be used to instantiate the webhook, i.e. initialising connections or warming up caches.
// Typically, the kubeClientConfig parameter is used to build a Kubernetes client that can be used to fetch resources from the Kubernetes API, e.g.
// * Secret resources containing credentials used to authenticate with DNS
// * provider accounts.
// The stopCh can be used to handle early termination of the webhook, in cases where a SIGTERM or similar signal is sent to the webhook process.
func (c *loopiaDNSProviderSolver) Initialize(kubeClientConfig *rest.Config, _ <-chan struct{}) error {
	klog.V(2).Infof("Call function Initialize")
	cl, err := kubernetes.NewForConfig(kubeClientConfig)
	if err != nil {
		return fmt.Errorf("unable to get k8s client: %v", err)
	}
	c.client = cl
	return nil
}

// loadConfig is a small helper function that decodes JSON configuration into the typed config struct.
func loadConfig(cfgJSON *extapi.JSON) (loopiaDNSProviderConfig, error) {
	cfg := loopiaDNSProviderConfig{}
	// handle the 'base case' where no configuration has been provided
	if cfgJSON == nil {
		return cfg, nil
	}
	if err := json.Unmarshal(cfgJSON.Raw, &cfg); err != nil {
		return cfg, fmt.Errorf("error decoding solver config: %v", err)
	}

	return cfg, nil
}

// Read Secret references without including credential values or remote errors in status.
func (c *loopiaDNSProviderSolver) getCredentials(cfg *loopiaDNSProviderConfig, namespace string) (*credential, error) {
	if cfg == nil || c.client == nil || namespace == "" || cfg.UsernameSecretKeyRef.Name == "" || cfg.UsernameSecretKeyRef.Key == "" || cfg.PasswordSecretKeyRef.Name == "" || cfg.PasswordSecretKeyRef.Key == "" {
		return nil, errors.New("missing Loopia credential reference")
	}
	usernameSecret, err := c.client.CoreV1().Secrets(namespace).Get(context.Background(), cfg.UsernameSecretKeyRef.Name, metav1.GetOptions{})
	if err != nil {
		return nil, errors.New("unable to read Loopia username Secret")
	}
	passwordSecret, err := c.client.CoreV1().Secrets(namespace).Get(context.Background(), cfg.PasswordSecretKeyRef.Name, metav1.GetOptions{})
	if err != nil {
		return nil, errors.New("unable to read Loopia password Secret")
	}
	creds := credential{Username: string(usernameSecret.Data[cfg.UsernameSecretKeyRef.Key]), Password: string(passwordSecret.Data[cfg.PasswordSecretKeyRef.Key])}
	if creds.Username == "" || creds.Password == "" {
		return nil, errors.New("missing or empty Loopia credential key")
	}
	return &creds, nil
}
